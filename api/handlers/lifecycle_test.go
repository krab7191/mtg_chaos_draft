package handlers

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func realLCProducts(t *testing.T) map[string][]lcProduct {
	t.Helper()
	out := map[string][]lcProduct{}
	for _, h := range loadRealHistories(t) {
		rel := day(h.Released)
		if isJumpstart(h.Set, h.Type) || rel.Year() < 2019 {
			continue
		}
		if p, ok := newLCProduct(h.points(), rel); ok {
			out[ruleKind(h.Type)] = append(out[ruleKind(h.Type)], p)
		}
	}
	return out
}

// The usual curves from the real histories, and whether they hold on
// release years they weren't built from: about half of those products
// should sit inside each month's middle half.
func TestLifecycle_RealHistories(t *testing.T) {
	for _, kind := range []string{"regular", "collector"} {
		ps := realLCProducts(t)[kind]
		curves := lifecycleCurves(ps)
		all := curves["all"]
		if all == nil {
			t.Fatalf("%s: no curve from %d products", kind, len(ps))
		}
		var b strings.Builder
		for m := 0; m < len(all.Months); m += 3 {
			pt := all.Months[m]
			fmt.Fprintf(&b, " m%d %.2f(%.2f-%.2f,n%d)", m, pt.Median, pt.Lo, pt.Hi, pt.N)
		}
		t.Logf("%s: %d products %d-%d, bottom months %d/%d/%d;%s", kind, all.Products, all.FromYear, all.ToYear,
			all.BottomFrom, all.BottomMid, all.BottomTo, b.String())
		inside, total := 0, 0
		for _, p := range ps {
			c := curves[strconv.Itoa(p.year)]
			if c == nil {
				continue
			}
			for m := 1; m < len(c.Months); m += 3 {
				if r, ok := p.at(m); ok {
					total++
					if r >= c.Months[m].Lo && r <= c.Months[m].Hi {
						inside++
					}
				}
			}
		}
		// The stage's record, on years the curve wasn't built from: stages
		// must keep their order (later stages rose more).
		held := map[string][]float64{}
		for _, p := range ps {
			c := curves[strconv.Itoa(p.year)]
			if c == nil {
				continue
			}
			for m := 1; m+lcAhead < len(c.Months); m++ {
				a, ok1 := p.at(m)
				b, ok2 := p.at(m + lcAhead)
				if ok1 && ok2 {
					s := stageAt(m, c.BottomFrom, c.BottomTo)
					held[s] = append(held[s], b/a-1)
				}
			}
		}
		med := map[string]float64{}
		for s, v := range held {
			slices.Sort(v)
			med[s] = quantile(v, 0.5)
		}
		t.Logf("%s: next %d months by stage, held out: falling %.1f%% (n%d), bottom %.1f%% (n%d), past %.1f%% (n%d); curve says %+v",
			kind, lcAhead, med[StageFalling]*100, len(held[StageFalling]), med[StageBottom]*100, len(held[StageBottom]),
			med[StagePast]*100, len(held[StagePast]), all.Ahead)
		if med[StageBottom] >= med[StagePast] || (len(held[StageFalling]) >= lcMinN && med[StageFalling] >= med[StageBottom]) {
			t.Errorf("%s: stages out of order on held-out years: %v", kind, med)
		}
		share := float64(inside) / float64(total)
		t.Logf("%s: held-out products inside the middle half: %.0f%% of %d product-months", kind, share*100, total)
		if share < 0.35 || share > 0.65 {
			t.Errorf("%s: the held-out band holds %.0f%%, far from half: the curve doesn't carry across years", kind, share*100)
		}
		if all.BottomFrom > all.BottomMid || all.BottomMid > all.BottomTo || all.Months[0].Median < 0.9 || all.Months[0].Median > 1.1 {
			t.Errorf("%s: odd curve %+v", kind, all)
		}
	}
}

func TestLifecycle_Curve(t *testing.T) {
	rel := day("2024-01-01")
	// Ten products: $10 at release, $8 from day 90 to day 400, then $12.
	var ps []lcProduct
	for i := 0; i < lcMinN; i++ {
		prices := append(append(repeat(10, 90), repeat(8, 310)...), repeat(12, 400)...)
		p, ok := newLCProduct(series("2024-01-01", prices...), rel)
		if !ok {
			t.Fatal("history from release")
		}
		ps = append(ps, p)
	}
	c := buildCurve(ps)
	if c.Products != lcMinN || c.FromYear != 2024 || c.Months[0].Median != 1 || math.Abs(c.Months[6].Median-0.8) > 1e-9 || c.Months[20].Median != 1.2 {
		t.Errorf("curve: %+v", c)
	}
	// The lowest price: the latest day of the $8 stretch (month 13).
	if c.BottomFrom != 13 || c.BottomTo != 13 {
		t.Errorf("bottom: %d-%d", c.BottomFrom, c.BottomTo)
	}
	if len(c.Months) != 27 { // 800 days: months 0-26
		t.Errorf("months until the history runs out: %d", len(c.Months))
	}
	// Next 3 months by stage: falling to month 12 (mostly flat), the bottom
	// month (then +50%), past it (flat at $12).
	if b := c.Ahead[StageBottom]; math.Abs(b.Change-0.5) > 1e-9 || b.Up != 1 || b.N != lcMinN || c.Ahead[StageFalling].Change != 0 ||
		c.Ahead[StagePast].Change != 0 || c.Ahead[StagePast].Up != 0 {
		t.Errorf("ahead: %+v", c.Ahead)
	}
	if buildCurve(ps[:lcMinN-1]) != nil {
		t.Error("too few products")
	}
	// History starting long after release can't give a release price.
	if _, ok := newLCProduct(series("2024-02-01", repeat(10, 100)...), rel); ok {
		t.Error("late history")
	}
	if _, ok := newLCProduct(series("2024-01-01", repeat(0, 10)...), rel); ok {
		t.Error("no price")
	}
	// Each year's curve leaves that year out.
	other, _ := newLCProduct(series("2023-01-01", repeat(5, 100)...), day("2023-01-01"))
	curves := lifecycleCurves(append(ps, other))
	if curves["all"].FromYear != 2023 || curves["2023"].FromYear != 2024 || curves["2024"] != nil {
		t.Errorf("leave one year out: %v", curves)
	}
}

func TestLifecycleFor(t *testing.T) {
	restoreRules(t)
	rel := day("2024-01-01")
	var ps []lcProduct
	for i := 0; i < lcMinN; i++ {
		p, _ := newLCProduct(series("2024-01-01", append(repeat(10, 90), repeat(8, 700)...)...), rel)
		ps = append(ps, p)
	}
	curve := buildCurve(ps)
	curve.BottomFrom, curve.BottomTo = 3, 9
	setLifecycle(map[string]map[string]*LifecycleCurve{"regular": {"all": curve}})
	own := series("2025-01-01", append(repeat(20, 90), repeat(14, 60)...)...)
	r25 := day("2025-01-01")
	at := func(days int) *RowLifecycle {
		return lifecycleFor(own, &r25, r25.AddDate(0, 0, days), "Play Booster")
	}
	if l := at(149); l == nil || l.Month != 4 || l.Stage != StageBottom || l.Typical == nil || l.Typical.Median != 0.8 ||
		l.Ratio == nil || math.Abs(*l.Ratio-0.7) > 1e-9 || l.BottomFrom != 3 || l.BottomTo != 9 || l.FromYear != 2024 {
		t.Errorf("month 4: %+v", at(149))
	}
	curve.Ahead = map[string]StageAhead{StageBottom: {Change: 0.02, Up: 0.6, N: 50}}
	if l := at(149); l.Ahead == nil || l.Ahead.Change != 0.02 {
		t.Errorf("ahead at the bottom: %+v", l.Ahead)
	}
	if l := at(70); l.Stage != StageFalling || l.Ahead != nil {
		t.Errorf("month 2: %+v", l)
	}
	if l := at(400); l.Stage != StagePast || l.Typical == nil {
		t.Errorf("month 13: %+v", l)
	}
	if l := at(2000); l.Typical != nil {
		t.Errorf("past the curve: %+v", l)
	}
	if at(20) != nil || at(-5) != nil || lifecycleFor(own, nil, r25, "Play Booster") != nil {
		t.Error("first month, preorder and undated have no stage")
	}
	if lifecycleFor(own, &r25, r25.AddDate(0, 0, 100), "Collector Booster") != nil {
		t.Error("no collector curve")
	}
	// Its own year's curve wins over "all"; history from later has no ratio.
	setLifecycle(map[string]map[string]*LifecycleCurve{"regular": {"all": curve, "2025": {BottomFrom: 1, BottomTo: 2}}})
	if l := lifecycleFor(own[60:], &r25, r25.AddDate(0, 0, 149), "Play Booster"); l.Stage != StagePast || l.Ratio != nil || l.Typical != nil {
		t.Errorf("own year: %+v", l)
	}
}
