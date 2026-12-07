package handlers

import (
	"slices"
	"strings"
	"testing"

	"mtg-chaos-draft/db"
)

// proveAll lets every buy signal alert for the rest of the test: most alert
// tests are about the alerts, not about which signals proved themselves.
func proveAll(t *testing.T) {
	t.Helper()
	provenMu.Lock()
	saved := proven
	proven = map[string][]string{"regular": buySignals, "collector": buySignals}
	provenMu.Unlock()
	t.Cleanup(func() {
		provenMu.Lock()
		proven = saved
		provenMu.Unlock()
	})
}

// The signals proven by default are exactly those that proved themselves on
// the real histories in testdata, scored like the server's backtest does.
func TestSignalRecords_RealHistories(t *testing.T) {
	byKind := map[string][]sigProduct{}
	for i, h := range loadRealHistories(t) {
		rel := day(h.Released)
		if isJumpstart(h.Set, h.Type) || rel.Year() < 2019 {
			continue
		}
		kind := ruleKind(h.Type)
		byKind[kind] = append(byKind[kind], sigProduct{id: i, released: rel, points: h.points(), rule: defaultFloorRules[kind]})
	}
	records := map[string]map[string]SignalRecord{}
	for kind, ps := range byKind {
		records[kind] = signalRecords(ps)
	}
	for _, kind := range []string{"regular", "collector"} {
		for _, s := range []string{"floor", "climbing", "rising", "falling", "stable", "new", "dip", "new_low"} {
			r := records[kind][s]
			t.Logf("%-9s %-8s onsets %4d on %3d products: within 5%% %3.0f%% vs typical %3.0f%%, could save %4.1f%% vs %4.1f%% proven=%v",
				kind, s, r.Onsets, r.Products, r.Hit5*100, r.TypicalHit5*100, r.Saved*100, r.TypicalSaved*100, r.Proven)
		}
	}
	saved := provenSignals()
	t.Cleanup(func() { provenMu.Lock(); proven = saved; provenMu.Unlock() })
	setProven(records)
	got := provenSignals()
	for kind, want := range defaultProven {
		if !slices.Equal(got[kind], want) {
			t.Errorf("%s: proven on the real histories %v, defaults %v; update defaultProven", kind, got[kind], want)
		}
	}
	// "New" is a wait signal: buying a fresh release is worse than a typical day.
	if r := records["regular"]["new"]; r.Buy || r.Hit5 >= r.TypicalHit5 {
		t.Errorf("new release: %+v", r)
	}
}

// Only proven buy signals alert: by default a floor, dip or new low doesn't;
// climbing does for both kinds, rising only for Collector products.
func TestAlertsFor_OnlyProvenSignals(t *testing.T) {
	restoreRules(t)
	w := &db.Watch{}
	cases := []struct {
		trend *Trend
		kind  string
		want  string
	}{
		{&Trend{Signal: SignalFloor}, "Play Booster", ""},
		{&Trend{Signal: SignalFloor}, "Collector Booster", ""},
		{&Trend{Signal: SignalClimbing}, "Play Booster", "climbing"},
		{&Trend{Signal: SignalClimbing}, "Collector Booster", "climbing"},
		{&Trend{Signal: SignalRising}, "Play Booster", ""},
		{&Trend{Signal: SignalRising}, "Collector Booster", "rising"},
		{&Trend{Signal: SignalStable, Dip: true, NewLow: true}, "Play Booster", ""},
		{&Trend{Signal: SignalFalling}, "Collector Booster", ""},
	}
	for _, c := range cases {
		if got := strings.Join(alertsFor(c.trend, w, 0, c.kind), ","); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.kind, c.trend.Signal, got, c.want)
		}
	}
	// A backtest that proves floors and dips for regular products turns them
	// on there; Collector keeps what it had.
	setProven(map[string]map[string]SignalRecord{"regular": {"floor": {Proven: true}, "dip": {Proven: true}, "climbing": {}}})
	if got := strings.Join(alertsFor(&Trend{Signal: SignalFloor, Dip: true}, w, 0, "Play Booster"), ","); got != "floor,dip" {
		t.Errorf("proven floor and dip: %q", got)
	}
	if got := alertsFor(&Trend{Signal: SignalClimbing}, w, 0, "Play Booster"); len(got) != 0 {
		t.Errorf("climbing no longer proven for regular: %v", got)
	}
	if got := alertsFor(&Trend{Signal: SignalRising}, w, 0, "Collector Booster"); len(got) != 1 {
		t.Errorf("collector unchanged: %v", got)
	}
}

// Scoring: each switch-on is judged against the lowest price of the next
// sigHorizon days, and against a typical day for products that age.
func TestSignalRecords_Scoring(t *testing.T) {
	rel := day("2024-01-01")
	// Released at $10, then flat: never more than 5% above the coming low.
	flat := sigProduct{id: 1, released: rel, points: series("2024-01-01", repeat(10, 400)...), rule: defaultFloorRules["regular"]}
	recs := signalRecords([]sigProduct{flat})
	r := recs["new"]
	if r.Onsets != 1 || r.Products != 1 || r.Hit5 != 1 || r.TypicalHit5 != 1 || r.Saved != 0 || r.Buy || r.Proven {
		t.Errorf("new on a flat price: %+v", r)
	}
	// Too short to look sigHorizon days ahead: nothing to score.
	short := sigProduct{id: 2, released: rel, points: series("2024-01-01", repeat(10, sigHorizon-1)...), rule: defaultFloorRules["regular"]}
	if recs := signalRecords([]sigProduct{short, {id: 3, released: rel}}); len(recs) != 0 {
		t.Errorf("too short: %+v", recs)
	}
}

// A buy signal is proven only past every limit.
func TestSignalRecords_ProvenLimits(t *testing.T) {
	// Each product: $10 for its first 90 days (a typical day there is at the
	// coming low), then a slide to $5 starting at day 120.
	var ps []sigProduct
	for i := 0; i < sigMinProducts; i++ {
		prices := append(repeat(10, 120), repeat(5, 300)...)
		ps = append(ps, sigProduct{id: i, released: day("2024-01-01"), points: series("2024-01-01", prices...), rule: defaultFloorRules["regular"]})
	}
	recs := signalRecords(ps)
	for s, r := range recs {
		if r.Proven {
			t.Errorf("%s proven on a slide: %+v", s, r)
		}
		if r.Buy != slices.Contains(buySignals, s) {
			t.Errorf("%s buy=%v", s, r.Buy)
		}
	}
}

// Each limit of proven, exactly met and just missed.
func TestSignalRecord_Proven(t *testing.T) {
	ok := SignalRecord{Buy: true, Onsets: sigMinOnsets, Products: sigMinProducts, Hit5: 0.60, TypicalHit5: 0.60 - sigEdge, Saved: 0.05, TypicalSaved: 0.05}
	if !ok.proven() {
		t.Fatalf("every limit met exactly: %+v", ok)
	}
	for name, r := range map[string]SignalRecord{
		"not a buy signal":  func() SignalRecord { r := ok; r.Buy = false; return r }(),
		"too few onsets":    func() SignalRecord { r := ok; r.Onsets--; return r }(),
		"too few products":  func() SignalRecord { r := ok; r.Products--; return r }(),
		"edge too small":    func() SignalRecord { r := ok; r.Hit5 -= 0.001; return r }(),
		"more left to save": func() SignalRecord { r := ok; r.Saved += 0.001; return r }(),
	} {
		if r.proven() {
			t.Errorf("%s: proven %+v", name, r)
		}
	}
}
