package handlers

import (
	"compress/gzip"
	"encoding/json"
	"math"
	"os"
	"slices"
	"testing"
	"time"
)

// ageHistory: weekly 7-day median prices of a product released before 2022,
// from this server's history (2021-06 to 2026-11).
type ageHistory struct {
	ID       int        `json:"id"`
	Set      string     `json:"set"`
	Type     string     `json:"type"`
	Released string     `json:"released"`
	First    string     `json:"first"`
	Weekly   []*float64 `json:"weekly"`
}

// measureAgeBands: for each rule kind and band start, every 2 weeks from a
// year in, the change over the next 13 weeks, on any day and while climbing
// (up climbMove over 52 weeks, not down trendMove over 4).
func measureAgeBands(t *testing.T, starts []int) map[string][]ageBand {
	t.Helper()
	f, err := os.Open("testdata/age_histories.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var hs []ageHistory
	if err := json.NewDecoder(zr).Decode(&hs); err != nil {
		t.Fatal(err)
	}
	type acc struct {
		all, climbing []float64
		products      map[int]bool
	}
	accs := map[string][]*acc{}
	for _, h := range hs {
		kind := ruleKind(h.Type)
		if accs[kind] == nil {
			for range starts {
				accs[kind] = append(accs[kind], &acc{products: map[int]bool{}})
			}
		}
		rel, _ := time.Parse(time.DateOnly, h.Released)
		first, _ := time.Parse(time.DateOnly, h.First)
		w := h.Weekly
		for i := 52; i+13 < len(w); i += 2 {
			now, ahead, year, month := w[i], w[i+13], w[i-52], w[i-4]
			if now == nil || ahead == nil || year == nil || month == nil {
				continue
			}
			age := int(first.AddDate(0, 0, 7*i).Sub(rel).Hours() / 24 / lcMonth)
			b := -1
			for j, s := range starts {
				if age >= s {
					b = j
				}
			}
			if b < 0 {
				continue
			}
			a := accs[kind][b]
			move := *ahead / *now - 1
			a.all = append(a.all, move)
			a.products[h.ID] = true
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
			out[kind] = append(out[kind], ageBand{From: starts[j], All: median(a.all), Climbing: median(a.climbing),
				Up: math.Round(float64(up)/float64(len(a.all))*100) / 100, Products: len(a.products)})
		}
	}
	return out
}

// The hardcoded ageBands are what the fixture measures.
func TestAgeBands_RealHistories(t *testing.T) {
	var starts []int
	for _, b := range ageBands["regular"] {
		starts = append(starts, b.From)
	}
	got := measureAgeBands(t, starts)
	for _, kind := range []string{"regular", "collector"} {
		if !slices.Equal(got[kind], ageBands[kind]) {
			t.Errorf("%s: measured %+v, hardcoded %+v", kind, got[kind], ageBands[kind])
		}
	}
	// Younger products move more: the signal and stage records apply there.
	if young := measureAgeBands(t, []int{12, 60})["regular"]; len(young) != 2 || young[0].Climbing < 0.05 {
		t.Errorf("1–5 years climbing: %+v", young)
	}
}

// Past ageBandFrom months the lifecycle uses the age record, not the stage
// record of sets released since 2019: Planeshift (2001) isn't "usually +7%".
func TestLifecycleFor_OldSet(t *testing.T) {
	restoreRules(t)
	setLifecycle(map[string]map[string]*LifecycleCurve{"regular": {"all": {BottomFrom: 3, BottomTo: 9,
		Ahead: map[string]StageAhead{StagePast: {Change: 0.07, Up: 0.7, N: 50}}}}})
	rel := day("2001-02-05")
	l := lifecycleFor(nil, &rel, day("2026-12-07"), "Booster Box")
	if l == nil || l.Ahead == nil || l.Ahead.Change != 0 || l.Ahead.Up != 0.48 || l.AgeBand == nil ||
		l.AgeBand.FromMonths != 240 || l.AgeBand.ToMonths != 0 || l.AgeBand.Products != 96 {
		t.Fatalf("Planeshift: %+v", l)
	}
	rel = day("2019-01-25") // 7 years: the 5–10 year record
	if l := lifecycleFor(nil, &rel, day("2026-12-07"), "Booster Box"); l.Ahead.Change != 0.014 || l.AgeBand.FromMonths != 60 || l.AgeBand.ToMonths != 120 {
		t.Errorf("7 years: %+v %+v", l.Ahead, l.AgeBand)
	}
	// No collector record that old: no outlook rather than the stage's.
	setLifecycle(map[string]map[string]*LifecycleCurve{"collector": {"all": {BottomFrom: 3, BottomTo: 9,
		Ahead: map[string]StageAhead{StagePast: {Change: 0.07}}}}})
	rel = day("2019-10-04")
	if l := lifecycleFor(nil, &rel, day("2026-12-07"), "Collector Booster Box"); l.Ahead != nil || l.AgeBand != nil {
		t.Errorf("old collector: %+v", l)
	}
	// Under 5 years: the stage record, no age band.
	rel = day("2024-01-01")
	if l := lifecycleFor(nil, &rel, day("2026-12-07"), "Collector Booster Box"); l.Ahead == nil || l.Ahead.Change != 0.07 || l.AgeBand != nil {
		t.Errorf("young collector: %+v", l)
	}
}

func TestMonthsSinceAndAgeBandInfo(t *testing.T) {
	today := day("2026-12-07")
	if m := monthsSince("2001-02-05", today); m != 309 {
		t.Errorf("Planeshift: %d months", m)
	}
	if monthsSince("", today) != -1 {
		t.Error("no release date")
	}
	if b := ageBandInfo("regular", 130, &Trend{Signal: SignalClimbing}); b == nil || !b.Climbing || b.FromMonths != 120 || b.ToMonths != 240 {
		t.Errorf("10–20 years climbing: %+v", b)
	}
	if b := ageBandInfo("regular", 300, &Trend{Signal: SignalClimbing}); b == nil || b.Climbing {
		t.Errorf("20+ years: climbing doesn't beat any day: %+v", b)
	}
	if ageBandInfo("collector", 80, nil) != nil {
		t.Error("no collector band")
	}
}
