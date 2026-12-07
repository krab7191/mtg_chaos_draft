package handlers

import (
	"math"
	"slices"
	"sync"
	"time"

	"mtg-chaos-draft/db"
)

// Signal track records. A signal is only worth acting on if buying when it
// appears beats buying on a typical day: the backtest replays each product's
// history, notes each time a signal switches on, and asks how close that
// day's price was to the lowest price of the following sigHorizon days. The
// same question for every day of products the same age is the benchmark,
// because age alone moves prices a lot (new sets fall for months; older
// ones drift up). Signals that don't beat it raise no alerts.

const (
	sigHorizon     = 180  // days ahead the low is looked for
	sigStep        = 14   // the history is replayed every this many days
	sigHit         = 0.05 // within this of the low counts as a good buy
	sigEdge        = 0.03 // a buy signal must land that close this much more often than a typical day...
	sigMinOnsets   = 20   // ...over at least this many appearances...
	sigMinProducts = 10   // ...on this many products
	sigAgeBucket   = 91   // days per age group for the benchmark
	sigMaxBucket   = 16   // ages from 4 years on share one group
)

// Alert reasons for buy signals that proved themselves.
const (
	AlertClimbing = "climbing"
	AlertRising   = "rising"
)

// buySignals say "now is a good time to buy": floor, climbing and rising
// signals, dips and new lows. Each raises an alert only once proven.
var buySignals = []string{string(SignalFloor), string(SignalClimbing), string(SignalRising), AlertDip, AlertNewLow}

// SignalRecord is how buying when a signal appeared went, against a typical
// day for products the same age.
type SignalRecord struct {
	Onsets       int     `json:"onsets"`       // times it switched on
	Products     int     `json:"products"`     // on this many products
	Hit5         float64 `json:"hit5"`         // share within sigHit of the next sigHorizon days' low
	TypicalHit5  float64 `json:"typicalHit5"`  // the same on a typical day at those ages
	Saved        float64 `json:"saved"`        // how much cheaper it got within sigHorizon days, on average
	TypicalSaved float64 `json:"typicalSaved"` // the same on a typical day at those ages
	Buy          bool    `json:"buy"`          // a buy signal (the others are descriptive)
	Proven       bool    `json:"proven"`       // a buy signal that beat a typical day
}

// proven: a buy signal seen often enough, on enough products, that landed
// near the coming low clearly more often than a typical day, and didn't
// leave more to save on average.
func (r SignalRecord) proven() bool {
	return r.Buy && r.Onsets >= sigMinOnsets && r.Products >= sigMinProducts &&
		r.Hit5 >= r.TypicalHit5+sigEdge && r.Saved <= r.TypicalSaved
}

// sigProduct is one product's history to replay.
type sigProduct struct {
	id       int
	released time.Time
	points   []db.PricePoint
	rule     FloorRule
}

type sigObs struct {
	product int
	bucket  int
	saved   float64 // price / lowest price within sigHorizon days − 1
	onsets  []string
}

// signalRecords replays products (one kind) and scores every signal.
func signalRecords(products []sigProduct) map[string]SignalRecord {
	var obs []sigObs
	for _, p := range products {
		obs = append(obs, replaySignals(p)...)
	}
	type tally struct{ n, hits, saved float64 }
	typical := map[int]*tally{}
	for _, o := range obs {
		t := typical[o.bucket]
		if t == nil {
			t = &tally{}
			typical[o.bucket] = t
		}
		t.n++
		t.saved += o.saved
		if o.saved <= sigHit {
			t.hits++
		}
	}
	type acc struct {
		n, hits, saved, tHits, tSaved float64
		products                      map[int]bool
	}
	by := map[string]*acc{}
	for _, o := range obs {
		t := typical[o.bucket]
		for _, s := range o.onsets {
			a := by[s]
			if a == nil {
				a = &acc{products: map[int]bool{}}
				by[s] = a
			}
			a.n++
			a.products[o.product] = true
			a.saved += o.saved
			a.tHits += t.hits / t.n
			a.tSaved += t.saved / t.n
			if o.saved <= sigHit {
				a.hits++
			}
		}
	}
	out := map[string]SignalRecord{}
	for s, a := range by {
		r := SignalRecord{Onsets: int(a.n), Products: len(a.products), Hit5: a.hits / a.n, TypicalHit5: a.tHits / a.n,
			Saved: a.saved / a.n, TypicalSaved: a.tSaved / a.n, Buy: slices.Contains(buySignals, s)}
		r.Proven = r.proven()
		out[s] = r
	}
	return out
}

// replaySignals summarizes a product every sigStep days from release, with
// only the history up to that day, for as long as sigHorizon days follow.
// Each observation lists the signals that switched on since the last one.
func replaySignals(p sigProduct) []sigObs {
	pts := p.points
	if len(pts) == 0 {
		return nil
	}
	lastDay := pts[len(pts)-1].Day
	var out []sigObs
	before := map[string]bool{}
	for end := 1; end <= len(pts); end++ {
		d := pts[end-1].Day
		age := int(d.Sub(p.released).Hours() / 24)
		if age < 0 || age%sigStep != 0 {
			continue
		}
		if lastDay.Sub(d) < sigHorizon*24*time.Hour {
			break
		}
		t := summarize(pts[:end], &p.released, d, p.rule)
		now := map[string]bool{string(t.Signal): true, AlertDip: t.Dip, AlertNewLow: t.NewLow}
		o := sigObs{product: p.id, bucket: min(age/sigAgeBucket, sigMaxBucket)}
		low := math.Inf(1)
		for _, q := range pts[end-1:] {
			if q.Day.Sub(d) > sigHorizon*24*time.Hour {
				break
			}
			low = math.Min(low, q.Price)
		}
		o.saved = pts[end-1].Price/low - 1
		for s, on := range now {
			if on && !before[s] {
				o.onsets = append(o.onsets, s)
			}
		}
		before = now
		out = append(out, o)
	}
	return out
}

// ── Which buy signals may alert ────────────────────────────────

// defaultProven: the buy signals that proved themselves on the real
// histories in testdata (TestSignalRecords_RealHistories), used until the
// server's own backtest has run.
var defaultProven = map[string][]string{
	"regular":   {string(SignalClimbing)},
	"collector": {string(SignalClimbing), string(SignalRising)},
}

var (
	provenMu sync.RWMutex
	proven   = cloneProven(defaultProven)
)

func cloneProven(m map[string][]string) map[string][]string {
	out := make(map[string][]string, len(m))
	for k, v := range m {
		out[k] = slices.Clone(v)
	}
	return out
}

// isProven: whether buy signal s proved itself for products of this type.
func isProven(productType, s string) bool {
	provenMu.RLock()
	defer provenMu.RUnlock()
	return slices.Contains(proven[ruleKind(productType)], s)
}

// provenSignals is a copy of the proven buy signals by kind.
func provenSignals() map[string][]string {
	provenMu.RLock()
	defer provenMu.RUnlock()
	return cloneProven(proven)
}

// setProven takes the proven buy signals from a backtest's records; a kind
// without records keeps what it had.
func setProven(records map[string]map[string]SignalRecord) {
	provenMu.Lock()
	defer provenMu.Unlock()
	for kind, recs := range records {
		var list []string
		for _, s := range buySignals {
			if recs[s].Proven {
				list = append(list, s)
			}
		}
		proven[kind] = list
	}
}
