package handlers

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mtg-chaos-draft/db"
	"mtg-chaos-draft/testhelper"
)

// fakeCardTrader serves expansions, blueprints and listings in the real
// API's shape (TestCTOffers_RealResponse decodes a captured response). refuseFirst answers the first
// request with 429.
// fakeStoreIDs registers the fake catalog's store ids, as storeids.go does
// for real products: Card Kingdom 1001/1002/1004 and CardTrader blueprints
// 10/50/40 are packs 1 (Test Set draft), 2 (Test Set collector) and 4
// (Another Set). Anything else, like CardTrader's "Six Card Booster" or a pack
// filed under the wrong set, is unknown and skipped.
func fakeStoreIDs(t *testing.T) {
	t.Helper()
	ck, ct := verifiedCardKingdom, verifiedCardTrader
	verifiedCardKingdom = map[int]int{1001: 1, 1002: 2, 1004: 4}
	verifiedCardTrader = map[int]int{10: 1, 50: 2, 40: 4}
	t.Cleanup(func() { verifiedCardKingdom, verifiedCardTrader = ck, ct })
}

func fakeCardTrader(t *testing.T, refuseFirst bool) *atomic.Int32 {
	t.Helper()
	fakeStoreIDs(t)
	var n atomic.Int32
	var refused atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		if r.Header.Get("Authorization") != "Bearer test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if refuseFirst && refused.CompareAndSwap(false, true) {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		switch {
		case r.URL.Path == "/expansions":
			// Skipped ones first (another game, a set not in the catalog), then
			// sets found by code and name, by code only, and by name only.
			_, _ = w.Write([]byte(`[{"id":3,"game_id":4,"code":"tst","name":"Test Set"},
				{"id":2,"game_id":1,"code":"zzz","name":"Not In Catalog"},
				{"id":1,"game_id":1,"code":"tst","name":"Test Set"},
				{"id":4,"game_id":1,"code":"ans","name":"Another Set (CardTrader)"},
				{"id":5,"game_id":1,"code":"ts2","name":"Test Set"}]`))
		case r.URL.Path == "/blueprints/export" && r.URL.Query().Get("expansion_id") == "1":
			_, _ = w.Write([]byte(`[{"id":12,"name":"Test Set Booster Box","category_id":4},
				{"id":10,"name":"Test Set Draft Booster","category_id":5},
				{"id":11,"name":"Test Set Six Card Booster","category_id":5},
				{"id":13,"name":"Lightning Bolt","category_id":1}]`))
		case r.URL.Path == "/blueprints/export" && r.URL.Query().Get("expansion_id") == "4":
			_, _ = w.Write([]byte(`[{"id":40,"name":"Another Set Booster Pack","category_id":5}]`))
		case r.URL.Path == "/blueprints/export" && r.URL.Query().Get("expansion_id") == "5":
			// A pack of another set filed here is not this set's.
			_, _ = w.Write([]byte(`[{"id":51,"name":"Another Set Booster Pack","category_id":5},
				{"id":50,"name":"Test Set Collector Booster","category_id":5}]`))
		case r.URL.Path == "/marketplace/products" && r.URL.Query().Get("blueprint_id") == "40":
			_, _ = w.Write([]byte(`{"40":[]}`))
		case r.URL.Path == "/marketplace/products" && r.URL.Query().Get("blueprint_id") == "50":
			_, _ = w.Write([]byte(`{"50":[]}`))
		case r.URL.Path == "/marketplace/products" && r.URL.Query().Get("blueprint_id") == "10":
			_, _ = w.Write([]byte(`{"10":[
				{"price":{"cents":495,"currency":"USD"},"quantity":9,"on_vacation":false,"properties_hash":{"mtg_language":"jp"},"user":{"country_code":"BE","can_sell_sealed_with_ct_zero":true}},
				{"price":{"cents":450,"currency":"USD"},"quantity":2,"on_vacation":false,"properties_hash":{"mtg_language":"jp"},"user":{"country_code":"IT","can_sell_sealed_with_ct_zero":true}},
				{"price":{"cents":523,"currency":"USD"},"quantity":1,"on_vacation":false,"properties_hash":{"mtg_language":"en"},"user":{"country_code":"CA","can_sell_sealed_with_ct_zero":false}},
				{"price":{"cents":631,"currency":"USD"},"quantity":10,"on_vacation":false,"properties_hash":{"mtg_language":"en"},"user":{"country_code":"DE","can_sell_sealed_with_ct_zero":true}},
				{"price":{"cents":1250,"currency":"USD"},"quantity":5,"on_vacation":false,"properties_hash":{"mtg_language":"fr"},"user":{"country_code":"US","can_sell_sealed_with_ct_zero":false}},
				{"price":{"cents":100,"currency":"USD"},"quantity":1,"on_vacation":true,"properties_hash":{"mtg_language":"en"},"user":{"country_code":"US"}},
				{"price":{"cents":200,"currency":"EUR"},"quantity":1,"on_vacation":false,"properties_hash":{"mtg_language":"de"},"user":{"country_code":"DE"}},
				{"price":{"cents":300,"currency":"USD"},"quantity":0,"on_vacation":false,"properties_hash":{"mtg_language":"kr"},"user":{"country_code":"KR"}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	origBase, origToken, origDelay, origRetry := cardTraderBase, cardTraderToken, cardTraderDelay, cardTraderRetry
	cardTraderBase, cardTraderToken, cardTraderDelay, cardTraderRetry = srv.URL, "test-token", 0, 0
	t.Cleanup(func() {
		cardTraderBase, cardTraderToken, cardTraderDelay, cardTraderRetry = origBase, origToken, origDelay, origRetry
	})
	return &n
}

func ctDB(t *testing.T) context.Context {
	t.Helper()
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "cardtrader_expansions", "cardtrader_blueprints")
	if _, err := pool.Exec(ctx, `TRUNCATE cardtrader_expansions, cardtrader_blueprints`); err != nil {
		t.Fatal(err)
	}
	return ctx
}

func TestCardTrader_RefreshKeepsCheapestPerLanguage(t *testing.T) {
	ctx := ctDB(t)
	pool := testhelper.Pool(t)
	requests := fakeCardTrader(t, true) // the first request is refused, then retried
	withMockClient(200, fakeSetsJSON, func() { RefreshMarketplaces(ctx, pool) })

	offers, _ := db.ListStoreOffers(ctx, pool)
	got := map[string]db.Offer{}
	for _, o := range offers {
		got[o.Language] = o
	}
	if len(offers) != 2 {
		t.Fatalf("want English and Japanese Zero listings, got %+v", offers)
	}
	// A direct-ship seller (~$7 shipping a pack) doesn't count, even in the US.
	if fr, ok := got["fr"]; ok {
		t.Errorf("direct-ship listing kept: %+v", fr)
	}
	ja := got["ja"]
	// Prices include CardTrader's ~10% buyer fee: $4.50 listed -> $4.95.
	if ja.Price != 4.95 || ja.MTGStocksID != 1 || ja.Store != "CardTrader" || !strings.Contains(ja.Title, "Japanese · ships from IT via Zero · incl. ~10% fee") ||
		ja.URL != "https://www.cardtrader.com/en/cards/10#ja" {
		t.Errorf("Japanese: %+v", ja)
	}
	// The real Dragon's Maze case: the $5.23 Canadian seller can't ship
	// sealed through CardTrader Zero, so the buyable English pack is $6.31.
	if en := got["en"]; en.Price != 6.94 || !strings.Contains(en.Title, "English · ships from DE") { // $6.31 + 10%
		t.Errorf("English (the $1 one is on vacation, the $5.23 one isn't Zero): %+v", en)
	}
	// Boosters found by set code and name (10), code only (40), name only (50);
	// not a pack of another set filed under "Test Set" (51).
	bps, _ := db.CardTraderBlueprints(ctx, pool)
	found := map[int]int{}
	for _, b := range bps {
		found[b.BlueprintID] = b.MTGStocksID
	}
	if !maps.Equal(found, map[int]int{10: 1, 40: 4, 50: 2}) {
		t.Errorf("blueprints: %v", found)
	}
	// 429 + expansions + three sets' blueprints + three boosters' listings.
	if n := requests.Load(); n != 8 {
		t.Errorf("requests: %d", n)
	}
	// The next day: sets aren't scanned again, only listings are read.
	requests.Store(0)
	withMockClient(200, fakeSetsJSON, func() { RefreshMarketplaces(ctx, pool) })
	if n := requests.Load(); n != 4 { // expansions + listings
		t.Errorf("second day requests: %d", n)
	}
}

func TestCardTrader_Failures(t *testing.T) {
	ctx := ctDB(t)
	pool := testhelper.Pool(t)
	c, _ := parseCatalog([]byte(fakeSetsJSON))
	idx := newPackIndex(c.products)
	fakeCardTrader(t, false)

	cardTraderToken = "wrong"
	if _, _, err := fetchCardTrader(ctx, pool, c, idx); err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("bad token: %v", err)
	}
	cardTraderToken = "test-token"
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := fetchCardTrader(cancelled, pool, c, idx); err == nil {
		t.Error("cancelled: want an error")
	}
	if _, _, err := fetchCardTrader(ctx, closedPool(t), c, idx); err == nil {
		t.Error("db down: want an error")
	}
	// Garbage JSON.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("nope")) }))
	defer srv.Close()
	cardTraderBase = srv.URL
	if _, _, err := fetchCardTrader(ctx, pool, c, idx); err == nil {
		t.Error("bad JSON: want an error")
	}
	cardTraderBase = "::bad"
	if _, _, err := fetchCardTrader(ctx, pool, c, idx); err == nil {
		t.Error("bad URL: want an error")
	}
	cardTraderBase = "http://127.0.0.1:1"
	if _, _, err := fetchCardTrader(ctx, pool, c, idx); err == nil {
		t.Error("unreachable: want an error")
	}
}

func TestLanguages(t *testing.T) {
	cases := map[string]string{
		"Magic the Gathering: Prophecy Booster Pack":            "en",
		"Magic the Gathering: Prophecy Booster Pack (Japanese)": "ja",
		"(1Pack)《Dragon's Maze Booster Pack[JPN]》[DGM]":         "ja",
		"Mirage Booster Pack - German":                          "de",
		"Ice Age Booster Pack (Foreign)":                        "other",
	}
	for title, want := range cases {
		if got := languageOf(title); got != want {
			t.Errorf("%q: %q, want %q", title, got, want)
		}
	}
	for in, want := range map[string]string{"": "en", "jp": "ja", "kr": "ko", "zh-TW": "zh", "it": "it"} {
		if got := ctLanguage(in); got != want {
			t.Errorf("ct %q: %q, want %q", in, got, want)
		}
	}
	ConfigureCardTrader(" tok ")
	if cardTraderToken != "tok" {
		t.Errorf("token: %q", cardTraderToken)
	}
	ConfigureCardTrader("")
}

// A booster saved under the old title matcher is skipped when its blueprint
// isn't a verified id: no listings are read for it.
func TestCardTrader_SavedMatchesAreRechecked(t *testing.T) {
	ctx := ctDB(t)
	pool := testhelper.Pool(t)
	requests := fakeCardTrader(t, false)
	c, _ := parseCatalog([]byte(fakeSetsJSON))
	idx := newPackIndex(c.products)
	_ = db.SaveCardTraderExpansion(ctx, pool, 1, []db.CTBlueprint{{BlueprintID: 99, MTGStocksID: 1, Name: "Test Set Demo Game Booster"}})
	offers, _, err := fetchCardTrader(ctx, pool, c, idx)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range offers {
		if strings.Contains(o.Title, "Demo") {
			t.Errorf("stale match used: %+v", o)
		}
	}
	// Expansions + scanning sets 4 and 5 and reading their two boosters (set 1
	// is already scanned) + no listings request for the demo pack.
	if n := requests.Load(); n != 5 {
		t.Errorf("requests: %d", n)
	}
}

// Each reason a listing doesn't count, alone (every other check passes): the
// cheapest listing that's left wins for its language.
func TestCTOffers_EachFilter(t *testing.T) {
	l := func(cents int, lang string, edit func(*ctListing)) ctListing {
		x := ctListing{Quantity: 1}
		x.Price.Cents, x.Price.Currency = cents, "USD"
		x.PropertiesHash.Language = lang
		x.User.CTZero, x.User.CountryCode = true, "US"
		if edit != nil {
			edit(&x)
		}
		return x
	}
	got := ctOffers(db.CTBlueprint{BlueprintID: 7, MTGStocksID: 1, Name: "Test Set Draft Booster"}, []ctListing{
		l(500, "", nil),
		l(100, "", func(x *ctListing) { x.Quantity = 0 }),
		l(100, "", func(x *ctListing) { x.OnVacation = true }),
		l(0, "", nil),
		l(100, "", func(x *ctListing) { x.Price.Currency = "EUR" }),
		l(100, "", func(x *ctListing) { x.User.CTZero = false }),
		l(400, "", nil),
		l(900, "jp", nil),
	})
	if len(got) != 2 || got[0].Language != "en" || got[0].Price != 4.4 || got[1].Language != "ja" || got[1].Price != 9.9 {
		t.Errorf("want $4.00 English and $9.00 Japanese (+10%%), got %+v", got)
	}
}

// A saved blueprint the verified ids map elsewhere is skipped, not read.
func TestFetchCardTrader_SkipsStaleBlueprint(t *testing.T) {
	ctx := ctDB(t)
	pool := testhelper.Pool(t)
	c, _ := parseCatalog([]byte(fakeSetsJSON))
	idx := newPackIndex(c.products)
	fakeCardTrader(t, false)
	// Saved as pack 4 (Another Set), but the name is Test Set's draft booster.
	if err := db.SaveCardTraderExpansion(ctx, pool, 99, []db.CTBlueprint{{BlueprintID: 1, ExpansionID: 99, MTGStocksID: 4, Name: "Test Set Draft Booster"}}); err != nil {
		t.Fatal(err)
	}
	offers, n, err := fetchCardTrader(ctx, pool, c, idx) // blueprint 1 has no listings route: reading it would fail
	if err != nil || n != 4 || len(offers) != 2 {
		t.Errorf("want the 3 scanned boosters read and the stale one skipped: %d %v %+v", n, err, offers)
	}
}

// Live checks reuse a pack's listings for ctLiveCache, then read them again.
func TestLiveCardTrader_Cache(t *testing.T) {
	ctx := ctDB(t)
	pool := testhelper.Pool(t)
	c, _ := parseCatalog([]byte(fakeSetsJSON))
	idx := newPackIndex(c.products)
	requests := fakeCardTrader(t, false)
	_ = db.SaveCardTraderExpansion(ctx, pool, 1, []db.CTBlueprint{
		{BlueprintID: 1, ExpansionID: 1, MTGStocksID: 4, Name: "Test Set Draft Booster"}, // stale: skipped
		{BlueprintID: 10, ExpansionID: 1, MTGStocksID: 1, Name: "Test Set Draft Booster"},
	})
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	origSeen, origClock := ctLiveSeen, ctLiveClock
	ctLiveSeen, ctLiveClock = map[int]ctLiveEntry{}, func() time.Time { return now }
	t.Cleanup(func() { ctLiveSeen, ctLiveClock = origSeen, origClock })

	read := func() int {
		requests.Store(0)
		offers, err := liveCardTrader(ctx, pool, idx, []int{1, 4})
		if err != nil || len(offers) != 2 {
			t.Fatalf("offers: %v %+v", err, offers)
		}
		return int(requests.Load())
	}
	if n := read(); n != 1 {
		t.Errorf("first check: want 1 request, got %d", n)
	}
	now = now.Add(ctLiveCache - time.Second)
	if n := read(); n != 0 {
		t.Errorf("within the cache: want 0 requests, got %d", n)
	}
	now = now.Add(time.Second)
	if n := read(); n != 1 {
		t.Errorf("cache expired: want 1 request, got %d", n)
	}
}

// A real /marketplace/products response (Strixhaven Set Booster, captured
// 2026-12-13, trimmed to the fields read). The price is nested:
// "price":{"cents":749,"currency":"USD"}. A fixture with flat price_cents
// once hid that every real listing decoded to $0 and was dropped.
func TestCTOffers_RealResponse(t *testing.T) {
	raw, err := os.ReadFile("testdata/cardtrader_marketplace_stx_set_booster.json")
	if err != nil {
		t.Fatal(err)
	}
	var byBlueprint map[string][]ctListing
	if err := json.Unmarshal(raw, &byBlueprint); err != nil {
		t.Fatal(err)
	}
	got := ctOffers(db.CTBlueprint{BlueprintID: 153200, MTGStocksID: 1, Name: "Strixhaven: School of Mages Set Booster"}, byBlueprint["153200"])
	want := map[string]float64{"de": 10.23, "en": 9.58, "ja": 8.24}
	if len(got) != len(want) {
		t.Fatalf("offers: %+v", got)
	}
	for _, o := range got {
		if want[o.Language] != o.Price {
			t.Errorf("%s: $%.2f, want $%.2f", o.Language, o.Price, want[o.Language])
		}
	}
}
