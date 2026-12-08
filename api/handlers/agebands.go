package handlers

import (
	"math"
	"slices"
	"sort"
	"sync"
	"time"

	"mtg-chaos-draft/db"
)

// Age records: how products of one age moved over the next 3 months. The
// signal and lifecycle-stage records are measured on sets released since
// 2019, so from ageBandFrom months a product's outlook comes from these
// instead. Each backtest re-measures them on this server's history, which
// grows every day; defaultAgeBands stand in until the first run.

// ageBand: how products of one age moved over the next 3 months.
type ageBand struct {
	From     int     // months since release
	All      float64 // median 3-month change, any day
	Climbing float64 // median 3-month change while climbing
	Up       float64 // share of days followed by a rise
	Products int
}

// ageBandFrom: from this many months after release, a product's expected
// change comes from ageBands.
const ageBandFrom = 60

// defaultAgeBands by rule kind, until the backtest measures them on this
// server's history: measured on 298 products released before 2022 with real sales
// (testdata/age_histories.json.gz: weekly prices from this server's history,
// 2021-06 to 2026-11), every 2 weeks; TestAgeBands_RealHistories recomputes
// them. Old sets barely move in 3 months, climbing or not: 20+ years, 0%.
// Collector products have no band yet: under lcMinN of them are this old.
var defaultAgeBands = map[string][]ageBand{
	"regular": {
		{From: 60, All: 0.014, Climbing: 0.04, Up: 0.58, Products: 124},
		{From: 120, All: 0.005, Climbing: 0.019, Up: 0.53, Products: 114},
		{From: 240, All: 0, Climbing: 0, Up: 0.49, Products: 79},
	},
}

// ageBandFor: the band for a product kind at month m since release.
func ageBandFor(kind string, m int) (ageBand, bool) {
	var out ageBand
	ok := false
	for _, b := range currentAgeBands(kind) {
		if m >= b.From {
			out, ok = b, true
		}
	}
	return out, ok
}

// ageBandStarts: where the bands measured by the backtest begin (months).
var ageBandStarts = []int{60, 120, 240}

var (
	ageBandsMu sync.RWMutex
	ageBands   = defaultAgeBands
)

// currentAgeBands: the latest measured bands for a kind.
func currentAgeBands(kind string) []ageBand {
	ageBandsMu.RLock()
	defer ageBandsMu.RUnlock()
	return ageBands[kind]
}

// setAgeBands installs measured bands; nil keeps the current ones.
func setAgeBands(bands map[string][]ageBand) {
	if bands == nil {
		return
	}
	ageBandsMu.Lock()
	ageBands = bands
	ageBandsMu.Unlock()
}

// ageBandInfo: the band at month m, with its upper end.
func ageBandInfo(kind string, m int, t *Trend) *AgeBandInfo {
	b, ok := ageBandFor(kind, m)
	if !ok {
		return nil
	}
	info := &AgeBandInfo{FromMonths: b.From, Up: b.Up, Products: b.Products,
		Climbing: t != nil && t.Signal == SignalClimbing && b.Climbing > b.All}
	for _, n := range currentAgeBands(kind) {
		if n.From > b.From {
			info.ToMonths = n.From
			break
		}
	}
	return info
}

// ageProduct: a product's weekly prices (each the median of the 7 days
// ending that day), for measuring age bands.
type ageProduct struct {
	id       int
	kind     string
	released time.Time
	first    time.Time // the first week's day
	weekly   []*float64
}

// newAgeProduct samples daily points weekly from the 7th day; a week with
// under 3 prices is missing.
func newAgeProduct(id int, kind string, released time.Time, points []db.PricePoint) (ageProduct, bool) {
	if len(points) == 0 {
		return ageProduct{}, false
	}
	p := ageProduct{id: id, kind: kind, released: released, first: points[0].Day.AddDate(0, 0, 6)}
	last := points[len(points)-1].Day
	for d := p.first; !d.After(last); d = d.AddDate(0, 0, 7) {
		from := d.AddDate(0, 0, -6)
		lo := sort.Search(len(points), func(i int) bool { return !points[i].Day.Before(from) })
		var v []float64
		for i := lo; i < len(points) && !points[i].Day.After(d); i++ {
			v = append(v, points[i].Price)
		}
		if len(v) < 3 {
			p.weekly = append(p.weekly, nil)
			continue
		}
		slices.Sort(v)
		m := math.Round(quantile(v, 0.5)*100) / 100
		p.weekly = append(p.weekly, &m)
	}
	return p, true
}

// measureAgeBands: for each kind and band start, every 2 weeks from a year
// in, the change over the next 13 weeks, on any day and while climbing (up
// climbMove over 52 weeks, not down trendMove over 4). Bands with under
// lcMinN products are left out.
func measureAgeBands(ps []ageProduct, starts []int) map[string][]ageBand {
	type acc struct {
		all, climbing []float64
		products      map[int]bool
	}
	accs := map[string][]*acc{}
	for _, p := range ps {
		if accs[p.kind] == nil {
			for range starts {
				accs[p.kind] = append(accs[p.kind], &acc{products: map[int]bool{}})
			}
		}
		w := p.weekly
		for i := 52; i+13 < len(w); i += 2 {
			now, ahead, year, month := w[i], w[i+13], w[i-52], w[i-4]
			if now == nil || ahead == nil || year == nil || month == nil {
				continue
			}
			age := int(p.first.AddDate(0, 0, 7*i).Sub(p.released).Hours() / 24 / lcMonth)
			b := -1
			for j, s := range starts {
				if age >= s {
					b = j
				}
			}
			if b < 0 {
				continue
			}
			a := accs[p.kind][b]
			move := *ahead / *now - 1
			a.all = append(a.all, move)
			a.products[p.id] = true
			if *now / *year - 1 >= climbMove && *now / *month - 1 > -trendMove {
				a.climbing = append(a.climbing, move)
			}
		}
	}
	median := func(v []float64) float64 {
		if len(v) == 0 {
			return math.NaN()
		}
		slices.Sort(v)
		return math.Round(quantile(v, 0.5)*1000) / 1000
	}
	out := map[string][]ageBand{}
	for kind, as := range accs {
		for j, a := range as {
			if len(a.products) < lcMinN {
				continue
			}
			up := 0
			for _, x := range a.all {
				if x > 0 {
					up++
				}
			}
			b := ageBand{From: starts[j], All: median(a.all), Climbing: median(a.climbing),
				Up: math.Round(float64(up)/float64(len(a.all))*100) / 100, Products: len(a.products)}
			if math.IsNaN(b.Climbing) {
				b.Climbing = b.All // no climbing days: no climbing record
			}
			out[kind] = append(out[kind], b)
		}
	}
	return out
}
