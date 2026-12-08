package handlers

import (
	"math"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"

	"mtg-chaos-draft/db"
)

// Lifecycle: where a product is in the usual life of a set's price. Sets
// open high on release hype, slide for months, bottom out, then mostly climb
// once they're out of print. The backtest builds the usual curve per kind
// (price as a multiple of the release price, month by month) from every
// product whose history starts at release. A product is compared with a
// curve built without its own release year, so it never shapes its own
// benchmark.

const (
	lcMonth      = 30.44 // days per month
	lcStartSlack = 14    // history must start within this many days of release
	lcMinN       = 20    // products needed for a month's figures (fewer: a year or two of sets)
	lcBottomSpan = 24    // the bottom is looked for in the first this many months
	lcAhead      = 3     // months ahead a stage's record looks
)

// LifecyclePoint is the usual price at one month of age, as a multiple of
// the release price: the median and the middle half.
type LifecyclePoint struct {
	Median float64 `json:"median"`
	Lo     float64 `json:"lo"`
	Hi     float64 `json:"hi"`
	N      int     `json:"n"`
}

// LifecycleCurve is the usual life of one kind of product.
type LifecycleCurve struct {
	Months []LifecyclePoint `json:"months"` // by month since release; stops where data runs thin
	// The month products hit their lowest price (in their first two years):
	// the middle half falls between BottomFrom and BottomTo.
	BottomFrom int `json:"bottomFrom"`
	BottomMid  int `json:"bottomMid"`
	BottomTo   int `json:"bottomTo"`
	Products   int `json:"products"`
	FromYear   int `json:"fromYear"` // release years the curve is built from
	ToYear     int `json:"toYear"`
	// Ahead: by stage, how prices moved over the next lcAhead months.
	Ahead map[string]StageAhead `json:"ahead,omitempty"`
}

// StageAhead is how products at one stage moved over the next lcAhead
// months: the median change and the share that rose. On release years
// left out of the curve, the stages kept their order (before the bottom:
// mostly down; past it: mostly up), though the curve's exact shape didn't
// carry over (TestLifecycle_RealHistories).
type StageAhead struct {
	Change float64 `json:"change"`
	Up     float64 `json:"up"`
	N      int     `json:"n"`
}

// stageAt is the stage at month m for a curve's bottom months.
func stageAt(m, bottomFrom, bottomTo int) string {
	switch {
	case m < bottomFrom:
		return StageFalling
	case m <= bottomTo:
		return StageBottom
	default:
		return StagePast
	}
}

// lcProduct is one product's history from release, as multiples of its
// release price (7-day medians), by day since release.
type lcProduct struct {
	year   int
	ratios []float64 // index = day since release; NaN without a price
	bottom int       // month of the lowest price in the first lcBottomSpan months; -1 without that much history
}

func newLCProduct(points []db.PricePoint, released time.Time) (lcProduct, bool) {
	i := sort.Search(len(points), func(i int) bool { return !points[i].Day.Before(released) })
	since := points[i:]
	if len(since) == 0 || since[0].Day.Sub(released) > lcStartSlack*24*time.Hour {
		return lcProduct{}, false
	}
	rel := firstWeekPrice(since)
	if rel <= 0 {
		return lcProduct{}, false
	}
	sm := smooth(since)
	days := int(sm[len(sm)-1].Day.Sub(released).Hours()/24) + 1
	p := lcProduct{year: released.Year(), ratios: make([]float64, days), bottom: -1}
	for d := range p.ratios {
		p.ratios[d] = math.NaN()
	}
	for _, q := range sm {
		p.ratios[int(q.Day.Sub(released).Hours()/24)] = q.Price / rel
	}
	if span := int(math.Round(lcBottomSpan * lcMonth)); days > span {
		low, at := math.Inf(1), 0
		for d, r := range p.ratios[:span] {
			if r <= low { // ties: the latest
				low, at = r, d
			}
		}
		p.bottom = int(float64(at) / lcMonth)
	}
	return p, true
}

// at is the ratio on the first priced day of month m (within its first week).
func (p lcProduct) at(m int) (float64, bool) {
	d := int(math.Round(float64(m) * lcMonth))
	for k := d; k < min(d+7, len(p.ratios)); k++ {
		if !math.IsNaN(p.ratios[k]) {
			return p.ratios[k], true
		}
	}
	return 0, false
}

func quantile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	pos := q * float64(len(sorted)-1)
	lo := int(pos)
	if lo+1 >= len(sorted) {
		return sorted[lo]
	}
	return sorted[lo] + (pos-float64(lo))*(sorted[lo+1]-sorted[lo])
}

// buildCurve: the usual curve over products; nil with too few.
func buildCurve(ps []lcProduct) *LifecycleCurve {
	if len(ps) < lcMinN {
		return nil
	}
	c := &LifecycleCurve{Products: len(ps), FromYear: ps[0].year, ToYear: ps[0].year}
	var bottoms []float64
	for _, p := range ps {
		c.FromYear, c.ToYear = min(c.FromYear, p.year), max(c.ToYear, p.year)
		if p.bottom >= 0 {
			bottoms = append(bottoms, float64(p.bottom))
		}
	}
	for m := 0; ; m++ {
		var rs []float64
		for _, p := range ps {
			if r, ok := p.at(m); ok {
				rs = append(rs, r)
			}
		}
		if len(rs) < lcMinN {
			break
		}
		slices.Sort(rs)
		c.Months = append(c.Months, LifecyclePoint{Median: quantile(rs, 0.5), Lo: quantile(rs, 0.25), Hi: quantile(rs, 0.75), N: len(rs)})
	}
	if len(bottoms) >= lcMinN {
		slices.Sort(bottoms)
		c.BottomFrom = int(math.Round(quantile(bottoms, 0.25)))
		c.BottomMid = int(math.Round(quantile(bottoms, 0.5)))
		c.BottomTo = int(math.Round(quantile(bottoms, 0.75)))
		moves := map[string][]float64{}
		for _, p := range ps {
			for m := 1; ; m++ {
				a, ok := p.at(m)
				b, ok2 := p.at(m + lcAhead)
				if !ok || !ok2 {
					if int(float64(m+lcAhead)*lcMonth) >= len(p.ratios) {
						break
					}
					continue
				}
				s := stageAt(m, c.BottomFrom, c.BottomTo)
				moves[s] = append(moves[s], b/a-1)
			}
		}
		c.Ahead = map[string]StageAhead{}
		for s, v := range moves {
			if len(v) < lcMinN {
				continue
			}
			slices.Sort(v)
			up := 0
			for _, x := range v {
				if x > 0 {
					up++
				}
			}
			c.Ahead[s] = StageAhead{Change: quantile(v, 0.5), Up: float64(up) / float64(len(v)), N: len(v)}
		}
	}
	return c
}

// lifecycleCurves builds, for one kind, the curve over all products ("all")
// and one without each release year (keyed by that year).
func lifecycleCurves(ps []lcProduct) map[string]*LifecycleCurve {
	out := map[string]*LifecycleCurve{}
	if c := buildCurve(ps); c != nil {
		out["all"] = c
	}
	years := map[int]bool{}
	for _, p := range ps {
		years[p.year] = true
	}
	for y := range years {
		var rest []lcProduct
		for _, p := range ps {
			if p.year != y {
				rest = append(rest, p)
			}
		}
		if c := buildCurve(rest); c != nil {
			out[strconv.Itoa(y)] = c
		}
	}
	return out
}

// ── The curves in use ──────────────────────────────────────────

var (
	lifecycleMu sync.RWMutex
	lifecycle   = map[string]map[string]*LifecycleCurve{} // kind → "all" or excluded year → curve
)

// setLifecycle takes the curves from a backtest; a kind without curves keeps its own.
func setLifecycle(curves map[string]map[string]*LifecycleCurve) {
	lifecycleMu.Lock()
	defer lifecycleMu.Unlock()
	for kind, c := range curves {
		lifecycle[kind] = c
	}
}

// Lifecycle stages.
const (
	StageFalling = "falling" // before the usual bottom
	StageBottom  = "bottom"  // in the months products usually bottom out
	StagePast    = "past"    // after them
)

// RowLifecycle is a product's place in the usual curve.
type RowLifecycle struct {
	Month int    `json:"month"`
	Stage string `json:"stage"`
	// The usual price at this age, as a multiple of the release price
	// (nil past the curve's data).
	Typical *LifecyclePoint `json:"typical,omitempty"`
	// Ratio is this product's price (7-day median) over its release price;
	// nil when its history doesn't start at release.
	Ratio      *float64 `json:"ratio,omitempty"`
	BottomFrom int      `json:"bottomFrom"`
	BottomTo   int      `json:"bottomTo"`
	FromYear   int      `json:"fromYear"`
	ToYear     int      `json:"toYear"`
	// Ahead: how products at this stage moved over the next lcAhead months;
	// from ageBandFrom months, how products that old moved (AgeBand set).
	Ahead   *StageAhead  `json:"ahead,omitempty"`
	AgeBand *AgeBandInfo `json:"ageBand,omitempty"`
}

// lifecycleFor places a released product on the usual curve of its kind,
// built without its release year. Nil before release, without a curve, or
// in its first month (the release-hype weeks the "new" signal covers).
func lifecycleFor(points []db.PricePoint, released *time.Time, today time.Time, productType string) *RowLifecycle {
	if released == nil || today.Before(*released) {
		return nil
	}
	lifecycleMu.RLock()
	curves := lifecycle[ruleKind(productType)]
	c := curves[strconv.Itoa(released.Year())]
	if c == nil {
		c = curves["all"]
	}
	lifecycleMu.RUnlock()
	month := int(today.Sub(*released).Hours() / 24 / lcMonth)
	if c == nil || month < 1 {
		return nil
	}
	l := &RowLifecycle{Month: month, BottomFrom: c.BottomFrom, BottomTo: c.BottomTo, FromYear: c.FromYear, ToYear: c.ToYear}
	l.Stage = stageAt(month, c.BottomFrom, c.BottomTo)
	// The stage records come from sets released since 2019: past
	// ageBandFrom months they don't hold, and the age record is used.
	if month >= ageBandFrom {
		if b, ok := ageBandFor(ruleKind(productType), month); ok {
			l.Ahead = &StageAhead{Change: b.All, Up: b.Up, N: b.Products}
			l.AgeBand = ageBandInfo(ruleKind(productType), month, nil)
		}
	} else if a, ok := c.Ahead[l.Stage]; ok {
		l.Ahead = &a
	}
	if month < len(c.Months) {
		pt := c.Months[month]
		l.Typical = &pt
	}
	if p, ok := newLCProduct(points, *released); ok {
		r := p.ratios[len(p.ratios)-1] // the latest 7-day median
		l.Ratio = &r
	}
	return l
}
