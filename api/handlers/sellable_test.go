package handlers

import (
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"mtg-chaos-draft/testhelper"
)

// A pack's value counts only cards that sell as singles: from $0.50. Seven
// $0.12 commons and a $0.49 foil add nothing; a $1.00 uncommon does.
func TestPackEV_BulkCountsNothing(t *testing.T) {
	b := mjBooster{
		BoostersTotalWeight: 1,
		Boosters: []struct {
			Contents map[string]int `json:"contents"`
			Weight   float64        `json:"weight"`
		}{{Weight: 1, Contents: map[string]int{"common": 7, "uncommon": 1, "foil": 1, "rare": 1}}},
		Sheets: map[string]mjSheet{
			"common":   {TotalWeight: 1, Cards: map[string]float64{"c": 1}},
			"uncommon": {TotalWeight: 1, Cards: map[string]float64{"u": 1}},
			"foil":     {Foil: true, TotalWeight: 1, Cards: map[string]float64{"f": 1}},
			"rare":     {TotalWeight: 2, Cards: map[string]float64{"r1": 1, "r2": 1}},
		},
	}
	prices := map[string]cardPrice{"c": {normal: 0.12}, "u": {normal: 1}, "f": {foil: 0.49}, "r1": {normal: 6}, "r2": {normal: 0.3}}
	setContents([]evPack{{id: 7, booster: b}}, prices, map[string]string{"c": "Common", "u": "Uncommon", "f": "Foil", "r1": "Good Rare", "r2": "Bulk Rare"})
	t.Cleanup(func() { setContents(nil, nil, nil) })
	// $1 uncommon + half a $6 rare = $4.
	if v := packValue(7); math.Abs(v-4) > 1e-9 {
		t.Errorf("pack value: %v, want $4", v)
	}
	value, cards, slots, top := breakdown(b, 5)
	if math.Abs(value-4) > 1e-9 || cards != 10 {
		t.Errorf("breakdown: %v over %v cards", value, cards)
	}
	byName := map[string]Slot{}
	for _, s := range slots {
		byName[s.Name] = s
	}
	if byName["common"].Value != 0 || byName["common"].Count != 7 || byName["foil"].Value != 0 || byName["uncommon"].Value != 1 || byName["rare"].Value != 3 {
		t.Errorf("slots: %+v", slots)
	}
	if len(top) != 2 || top[0].Name != "Good Rare" || top[1].Name != "Uncommon" {
		t.Errorf("top pulls (only singles that sell): %+v", top)
	}
	if sellable(0.499) != 0 || sellable(0.5) != 0.5 || sellable(0.85) != 0.85 {
		t.Error("sellable is $0.50 and up")
	}
}

// Basic lands are never priced, so they count $0 even when a printing lists
// well over the cutoff; other lands are priced as usual.
func TestWantedCards_SkipsBasicLands(t *testing.T) {
	b := mjBooster{Sheets: map[string]mjSheet{
		"land": {TotalWeight: 4, Cards: map[string]float64{"pl": 1, "sn": 1, "wa": 1, "shock": 1}},
		"rare": {TotalWeight: 1, Cards: map[string]float64{"r": 1, "nameless": 1}},
	}}
	names := map[string]string{"pl": "Plains", "sn": "Snow-Covered Forest", "wa": "Wastes", "shock": "Steam Vents", "r": "Good Rare"}
	got := wantedCards([]evPack{{id: 1, booster: b}}, names)
	want := map[string]bool{"shock": true, "r": true, "nameless": true}
	if len(got) != len(want) {
		t.Fatalf("wanted %v, want %v", got, want)
	}
	for u := range want {
		if !got[u] {
			t.Errorf("missing %s in %v", u, got)
		}
	}
}

// A bonus sheet's card printed in another set gets its name from that set's
// file (the booster lists it in sourceSetCodes); a stored set saved without
// those names is fetched again once.
func TestRefreshBoosters_NamesFromSourceSets(t *testing.T) {
	ctx := evDB(t)
	pool := testhelper.Pool(t)
	const src = `{"data":{"cards":[{"uuid":"own","name":"Own Card"}],"booster":{"play":{"boostersTotalWeight":1,
		"boosters":[{"weight":1,"contents":{"main":1,"guest":1}}],"sourceSetCodes":["SRC","spg","SRC"],
		"sheets":{"main":{"totalWeight":1,"cards":{"own":1}},"guest":{"totalWeight":2,"cards":{"guest-1":1,"guest-2":1}}}}}}}`
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/SRC.json.gz":
			_, _ = w.Write(gz(src))
		case "/SPG.json.gz":
			_, _ = w.Write(gz(`{"data":{"cards":[{"uuid":"guest-1","name":"Guest Star"},{"uuid":"x","name":"Unrelated"}],"booster":{}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	origBase, origDelay := mtgjsonBase, evFetchDelay
	mtgjsonBase, evFetchDelay = srv.URL, 0
	t.Cleanup(func() { mtgjsonBase, evFetchDelay = origBase, origDelay })

	targets := map[string]map[string]SearchResult{"src": {"play": {MTGStocksID: 1, ReleasedAt: "2001-01-01"}}}
	_, names, err := refreshBoosters(ctx, pool, targets, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if names["own"] != "Own Card" || names["guest-1"] != "Guest Star" || names["guest-2"] != "" || names["x"] != "" {
		t.Errorf("names: %v", names)
	}
	if len(got) != 2 || got[0] != "/SRC.json.gz" || got[1] != "/SPG.json.gz" {
		t.Errorf("requests: %v", got)
	}

	// Stored after the fix: an old set isn't asked again, even with a card still unnamed.
	got = nil
	if _, names, _ := refreshBoosters(ctx, pool, targets, time.Now().UTC()); names["guest-1"] != "Guest Star" || len(got) != 0 {
		t.Errorf("stored names %v, requests %v", names, got)
	}
	// Stored before it: fetched again once.
	_, _ = pool.Exec(ctx, `UPDATE mtgjson_boosters SET fetched_at = $1`, sourceNamesSince.Add(-time.Hour))
	if _, _, err := refreshBoosters(ctx, pool, targets, time.Now().UTC()); err != nil || len(got) != 2 {
		t.Errorf("refetch: %v %v", got, err)
	}

	// A failing source set: nothing saved for today, stored data kept.
	got = nil
	_, _ = pool.Exec(ctx, `UPDATE mtgjson_boosters SET fetched_at = $1`, sourceNamesSince.Add(-time.Hour))
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/SRC.json.gz" {
			_, _ = w.Write(gz(src))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	})
	b, names, err := refreshBoosters(ctx, pool, targets, time.Now().UTC())
	if err != nil || len(b["src"]) != 1 || names["guest-1"] != "Guest Star" {
		t.Errorf("after a failed source: %v %v %v", b, names, err)
	}
}

func TestOtherSources(t *testing.T) {
	bs := map[string]mjBooster{"a": {SourceSetCodes: []string{"tst", "SPG", "plst"}}, "b": {SourceSetCodes: []string{"spg"}}}
	if got := otherSources("tst", bs); len(got) != 2 || got[0] != "PLST" || got[1] != "SPG" {
		t.Errorf("%v", got)
	}
}

// Source sets are read only while names are missing, and not past a failure;
// a set saved before the fix with every card named isn't fetched again.
func TestRefreshBoosters_SourceSetsOnlyWhileNeeded(t *testing.T) {
	ctx := evDB(t)
	pool := testhelper.Pool(t)
	const set = `{"data":{"cards":[{"uuid":"own","name":"Own"}],"booster":{"play":{"boostersTotalWeight":1,
		"boosters":[{"weight":1,"contents":{"guest":1}}],"sourceSetCodes":["AAA","BBB","CCC"],
		"sheets":{"guest":{"totalWeight":2,"cards":{"g1":1,"own":1}}}}}}}`
	failAAA := false
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.Path)
		switch {
		case r.URL.Path == "/SET.json.gz":
			_, _ = w.Write(gz(set))
		case r.URL.Path == "/AAA.json.gz" && failAAA:
			w.WriteHeader(http.StatusInternalServerError)
		case r.URL.Path == "/AAA.json.gz":
			_, _ = w.Write(gz(`{"data":{"cards":[{"uuid":"g1","name":"Guest"}],"booster":{}}}`))
		default:
			_, _ = w.Write(gz(`{"data":{"cards":[],"booster":{}}}`))
		}
	}))
	t.Cleanup(srv.Close)
	origBase, origDelay := mtgjsonBase, evFetchDelay
	mtgjsonBase, evFetchDelay = srv.URL, 0
	t.Cleanup(func() { mtgjsonBase, evFetchDelay = origBase, origDelay })
	targets := map[string]map[string]SearchResult{"set": {"play": {MTGStocksID: 1, ReleasedAt: "2001-01-01"}}}

	// AAA names the last card: BBB and CCC aren't asked.
	if _, names, err := refreshBoosters(ctx, pool, targets, time.Now().UTC()); err != nil || names["g1"] != "Guest" {
		t.Fatalf("%v %v", names, err)
	}
	if len(got) != 2 || got[1] != "/AAA.json.gz" {
		t.Errorf("requests: %v", got)
	}
	// Saved before the fix but fully named: not fetched again.
	got = nil
	_, _ = pool.Exec(ctx, `UPDATE mtgjson_boosters SET fetched_at = $1`, sourceNamesSince.Add(-time.Hour))
	if _, _, err := refreshBoosters(ctx, pool, targets, time.Now().UTC()); err != nil || len(got) != 0 {
		t.Errorf("fully named set refetched: %v %v", got, err)
	}
	// A failing source stops there: BBB and CCC aren't tried.
	got = nil
	failAAA = true
	_, _ = pool.Exec(ctx, `TRUNCATE mtgjson_boosters`)
	if _, _, err := refreshBoosters(ctx, pool, targets, time.Now().UTC()); err != nil || len(got) != 2 || got[1] != "/AAA.json.gz" {
		t.Errorf("after a failed source: %v %v", got, err)
	}
}
