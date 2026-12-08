package handlers

import (
	"compress/gzip"
	"encoding/json"
	"math"
	"mtg-chaos-draft/db"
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

// fixtureAgeBands measures the fixture with the server's code.
func fixtureAgeBands(t *testing.T, starts []int) map[string][]ageBand {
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
	var ps []ageProduct
	for _, h := range hs {
		rel, _ := time.Parse(time.DateOnly, h.Released)
		first, _ := time.Parse(time.DateOnly, h.First)
		ps = append(ps, ageProduct{id: h.ID, kind: ruleKind(h.Type), released: rel, first: first, weekly: h.Weekly})
	}
	return measureAgeBands(ps, starts)
}

// The default bands are what the fixture measures.
func TestAgeBands_RealHistories(t *testing.T) {
	got := fixtureAgeBands(t, ageBandStarts)
	for _, kind := range []string{"regular", "collector"} {
		if !slices.Equal(got[kind], defaultAgeBands[kind]) {
			t.Errorf("%s: measured %+v, default %+v", kind, got[kind], defaultAgeBands[kind])
		}
	}
	// Younger products move more: the signal and stage records apply there.
	if young := fixtureAgeBands(t, []int{12, 60})["regular"]; len(young) != 2 || young[0].Climbing < 0.05 {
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
	if l == nil || l.Ahead == nil || l.Ahead.Change != 0 || l.Ahead.Up != 0.49 || l.AgeBand == nil ||
		l.AgeBand.FromMonths != 240 || l.AgeBand.ToMonths != 0 || l.AgeBand.Products != 79 {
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

// The server's path, from daily prices: the real history (audit fixture)
// sampled weekly by newAgeProduct measures the same bands as the weekly
// fixture, give or take rounding.
func TestNewAgeProduct_RealDaily(t *testing.T) {
	c, _ := loadRealCatalog(t)
	byID := map[int]SearchResult{}
	for _, p := range c.sealed() {
		byID[p.MTGStocksID] = p
	}
	var ps []ageProduct
	for id, pts := range loadAuditHistory(t) {
		p, ok := byID[id]
		if !ok || p.ReleasedAt >= "2022-01-01" {
			continue
		}
		if ap, ok := newAgeProduct(id, ruleKind(p.ProductType), day(p.ReleasedAt), pts); ok {
			ps = append(ps, ap)
		}
	}
	got := measureAgeBands(ps, ageBandStarts)["regular"]
	want := defaultAgeBands["regular"]
	if len(got) != len(want) {
		t.Fatalf("bands: %+v", got)
	}
	for i := range got {
		if got[i].From != want[i].From || math.Abs(got[i].All-want[i].All) > 0.002 || math.Abs(got[i].Climbing-want[i].Climbing) > 0.003 ||
			got[i].Products < want[i].Products-5 {
			t.Errorf("band %d: %+v, want about %+v", i, got[i], want[i])
		}
	}
	if _, ok := newAgeProduct(1, "regular", day("2001-01-01"), nil); ok {
		t.Error("no points")
	}
	// A sparse week is missing, not a guess.
	ap, _ := newAgeProduct(1, "regular", day("2001-01-01"), series("2026-01-01", 5, 5, 5, 5, 5, 5, 5))
	sparse, _ := newAgeProduct(1, "regular", day("2001-01-01"), []db.PricePoint{{Day: day("2026-01-01"), Price: 5}, {Day: day("2026-01-07"), Price: 6}})
	if len(ap.weekly) != 1 || *ap.weekly[0] != 5 || len(sparse.weekly) != 1 || sparse.weekly[0] != nil {
		t.Errorf("weekly: %v %v", ap.weekly, sparse.weekly)
	}
}

// setAgeBands replaces the bands; nil keeps them.
func TestSetAgeBands(t *testing.T) {
	t.Cleanup(func() { setAgeBands(defaultAgeBands) })
	setAgeBands(nil)
	if len(currentAgeBands("regular")) != 3 {
		t.Fatal("nil replaced the bands")
	}
	setAgeBands(map[string][]ageBand{"collector": {{From: 60, All: 0.05, Climbing: 0.05, Up: 0.6, Products: 30}}})
	if currentAgeBands("regular") != nil || currentAgeBands("collector")[0].All != 0.05 {
		t.Error("measured bands not used")
	}
}
