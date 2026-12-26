package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mtg-chaos-draft/db"
	"mtg-chaos-draft/testhelper"
)

type bestResp struct {
	Candidates []Candidate          `json:"candidates"`
	Shipping   map[string]float64   `json:"shipping"`
	ReadAt     map[string]time.Time `json:"readAt"`
}

func getBest(t *testing.T, h *TrendsHandler) (int, bestResp) {
	t.Helper()
	rr := httptest.NewRecorder()
	withMockClient(200, fakeSetsJSON, func() { h.BestDeals(rr, httptest.NewRequest(http.MethodGet, "/api/best-deals", nil)) })
	var b bestResp
	_ = json.Unmarshal(rr.Body.Bytes(), &b)
	return rr.Code, b
}

func TestBestDeals(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	resetContents(t)
	// Contents values: pack 1 (Test Set Draft, market $4.50) $6; pack 4 (Another
	// Set Draft, $3.00) $3; pack 2 (Collector, $8) none: still a candidate.
	contentsMu.Lock()
	contentsValue = map[int]float64{1: 6, 4: 3}
	contentsMu.Unlock()
	_ = db.ReplaceStoreOffers(ctx, pool, "CardTrader", []db.Offer{
		{URL: "ct-1", MTGStocksID: 1, Title: "Test Set Draft Booster · Italian · ships from IT", Price: 3, Available: true, Language: "it"},
		{URL: "ct-1-gone", MTGStocksID: 1, Title: "Test Set Draft Booster · English · ships from US", Price: 1, Available: false},
	})

	code, b := getBest(t, newTestTrendsHandler(t))
	if code != 200 {
		t.Fatalf("status %d", code)
	}
	if len(b.Candidates) != 4 { // TCGplayer for packs 1, 2 and 4, plus the in-stock CardTrader listing
		t.Fatalf("candidates: %+v", b.Candidates)
	}
	top := b.Candidates[0]
	if top.Store != "CardTrader" || top.Price != 3 || top.Language != "it" || top.Contents != 6 || top.Market != 4.5 || top.Expected != 0 || top.ExpectedFrom != "" {
		t.Errorf("best first (a third under market): %+v", top)
	}
	for _, c := range b.Candidates {
		if c.MTGStocksID == 2 && c.Contents != 0 {
			t.Errorf("no pull-rate data: contents 0, %+v", c)
		}
		if c.Store == "TCGplayer" && (c.Price != c.Market || c.Language != "en") {
			t.Errorf("TCGplayer candidate: %+v", c)
		}
	}
	if b.Shipping["CardTrader"] != 5 {
		t.Errorf("defaults: %+v", b.Shipping)
	}
}

// Listings over 2 days old aren't candidates, and readAt says when each store
// still read was last read: its latest listing, in stock or not.
func TestBestDeals_OldListings(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	resetContents(t)
	_ = db.ReplaceStoreOffers(ctx, pool, "CardTrader", []db.Offer{
		{URL: "a", MTGStocksID: 1, Title: "Test Set Draft Booster", Price: 3, Available: true},
		{URL: "b", MTGStocksID: 4, Title: "Another Set Draft Booster", Price: 2, Available: false},
	})
	_ = db.ReplaceStoreOffers(ctx, pool, "Closed Store", []db.Offer{{URL: "c", MTGStocksID: 1, Title: "x", Price: 1, Available: true}})
	last := time.Now().UTC().Add(-96 * time.Hour).Truncate(time.Second)
	for url, at := range map[string]time.Time{"a": last.Add(-time.Hour), "b": last} {
		if _, err := pool.Exec(ctx, `UPDATE store_offers SET seen_at = $2 WHERE url = $1`, url, at); err != nil {
			t.Fatal(err)
		}
	}
	_, b := getBest(t, newTestTrendsHandler(t))
	for _, c := range b.Candidates {
		if c.Store != "TCGplayer" {
			t.Errorf("a 4-day-old listing is a candidate: %+v", c)
		}
	}
	if len(b.ReadAt) != 1 || !b.ReadAt["CardTrader"].Equal(last) {
		t.Errorf("readAt: %v, want CardTrader at %v", b.ReadAt, last)
	}
}

// Ranked by how far under today's market price: the CardTrader listing ($3
// against $4.50) first, then the TCGplayer candidates at market (0%) in
// catalog order. Each carries its expected change as context: the bottom
// stage's -5%, past the bottom +10%, none for the Collector pack.
func TestBestDeals_RankedByDiscount(t *testing.T) {
	restoreRules(t)
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	resetContents(t)
	setLifecycle(map[string]map[string]*LifecycleCurve{"regular": {"all": {BottomFrom: 3, BottomTo: 14, FromYear: 2021, ToYear: 2023,
		Ahead: map[string]StageAhead{StageBottom: {Change: -0.05, Up: 0.4, N: 99}, StagePast: {Change: 0.1, Up: 0.7, N: 99}}}}})
	_ = db.StoreHistory(ctx, pool, 4, series("2023-06-01", repeat(3, 215)...))
	_ = db.ReplaceStoreOffers(ctx, pool, "CardTrader", []db.Offer{
		{URL: "ct-1", MTGStocksID: 1, Title: "Test Set Draft Booster · Italian · ships from IT", Price: 3, Available: true, Language: "it"},
	})
	_, b := getBest(t, newTestTrendsHandler(t))
	var order []string
	for _, c := range b.Candidates {
		order = append(order, fmt.Sprintf("%s %d %+.2f %s", c.Store, c.MTGStocksID, c.Expected, c.ExpectedFrom))
	}
	if strings.Join(order, ", ") != "CardTrader 1 -0.05 stage, TCGplayer 1 -0.05 stage, TCGplayer 2 +0.00 , TCGplayer 4 +0.10 stage" {
		t.Errorf("order: %v", order)
	}
	if c := b.Candidates[3]; c.Lifecycle == nil || c.Lifecycle.Stage != StagePast || c.AboveRecentLow == nil || *c.AboveRecentLow != 0 {
		t.Errorf("pack 4: %+v", c)
	}
	if math.Abs(b.Candidates[0].score()-(1-3/4.5)) > 1e-9 {
		t.Errorf("score: %v", b.Candidates[0].score())
	}
	delivered := 4.0
	if s := (Candidate{Market: 4, Price: 3, Delivered: &delivered}).score(); s != 0 {
		t.Errorf("delivered price counts: %v", s)
	}
}

// Only released, priced packs and verified boxes: released today counts;
// a box without a verified pack count, unpriced and future packs don't.
func TestBestDeals_Candidates(t *testing.T) {
	trendsDB(t)
	resetContents(t)
	contentsMu.Lock()
	contentsValue = map[int]float64{1: 9, 2: 9, 3: 9, 4: 9, 5: 9}
	contentsMu.Unlock()
	const sets = `[
	  {"name": "Today Set", "abbreviation": "TDY", "date": "2024-01-01", "products": [
	    {"id": 1, "name": "Draft Booster Pack", "type": "draft_booster", "latestPrice": {"average": 5, "market": 5}},
	    {"id": 990002, "name": "Booster Display", "type": "boosterbox", "latestPrice": {"average": 90, "market": 90}},
	    {"id": 3, "name": "Collector Booster Pack", "type": "collector_booster", "latestPrice": null}]},
	  {"name": "Next Set", "abbreviation": "NXT", "date": "2024-01-02", "products": [
	    {"id": 4, "name": "Draft Booster Pack", "type": "draft_booster", "latestPrice": {"average": 5, "market": 5}}]}
	]`
	rr := httptest.NewRecorder()
	withMockClient(200, sets, func() {
		newTestTrendsHandler(t).BestDeals(rr, httptest.NewRequest(http.MethodGet, "/api/best-deals", nil))
	})
	var b bestResp
	_ = json.Unmarshal(rr.Body.Bytes(), &b)
	if len(b.Candidates) != 1 || b.Candidates[0].MTGStocksID != 1 {
		t.Errorf("want only today's priced pack: %+v", b.Candidates)
	}
}

// A box with a verified pack count is a candidate: at TCGplayer's market
// price and at Card Kingdom delivered (a box ships on its own), with the
// sellable cards of all its packs.
func TestBestDeals_Boxes(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	resetContents(t)
	verifiedBoxes[990002] = verifiedBox{Packs: 24, Pack: 1}
	t.Cleanup(func() { delete(verifiedBoxes, 990002) })
	contentsMu.Lock()
	contentsValue = map[int]float64{1: 9}
	contentsMu.Unlock()
	_ = db.ReplaceStoreOffers(ctx, pool, cardKingdomName, []db.Offer{
		{URL: "ck-box", MTGStocksID: 990002, Title: "Today Set Draft Booster Box", Price: 80, Available: true},
	})
	const sets = `[
	  {"name": "Today Set", "abbreviation": "TDY", "date": "2024-01-01", "products": [
	    {"id": 1, "name": "Draft Booster Pack", "type": "draft_booster", "latestPrice": {"average": 5, "market": 5}},
	    {"id": 990002, "name": "Draft Booster Display", "type": "boosterbox", "latestPrice": {"average": 90, "market": 90}}]}
	]`
	rr := httptest.NewRecorder()
	withMockClient(200, sets, func() {
		newTestTrendsHandler(t).BestDeals(rr, httptest.NewRequest(http.MethodGet, "/api/best-deals", nil))
	})
	var b bestResp
	_ = json.Unmarshal(rr.Body.Bytes(), &b)
	var boxes []Candidate
	for _, c := range b.Candidates {
		if c.MTGStocksID == 990002 {
			boxes = append(boxes, c)
		}
	}
	if len(boxes) != 2 {
		t.Fatalf("box candidates: %+v", b.Candidates)
	}
	for _, c := range boxes {
		if c.PacksPerBox != 24 || c.Contents != 9*24 || c.Market != 90 {
			t.Errorf("box: %+v", c)
		}
	}
	// ($80 + $13.23 box shipping) × 1.075 tax = $100.22
	ck := boxes[1]
	if boxes[0].Store == cardKingdomName {
		ck = boxes[0]
	}
	if ck.Store != cardKingdomName || ck.Delivered == nil || *ck.Delivered != 100.22 {
		t.Errorf("Card Kingdom box: %+v", ck)
	}
	for _, c := range b.Candidates {
		if c.MTGStocksID == 1 && c.PacksPerBox != 0 {
			t.Errorf("pack: %+v", c)
		}
	}
}

// A proven signal's record first, then the lifecycle stage's, then a new
// set's slide after release; nothing known is 0.
func TestExpectedChange(t *testing.T) {
	restoreRules(t)
	stage := &RowLifecycle{Stage: StagePast, Ahead: &StageAhead{Change: 0.06}}
	cases := []struct {
		kind string
		t    *Trend
		l    *RowLifecycle
		want float64
		from string
		m    int
	}{
		{"Play Booster", &Trend{Signal: SignalClimbing}, stage, 0.082, FromSignal, 0},
		// From 5 years old, the age records: climbing only where it beats any day.
		{"Booster Box", &Trend{Signal: SignalClimbing}, stage, 0.04, FromAge, 60},
		{"Booster Box", &Trend{Signal: SignalStable}, stage, 0.014, FromAge, 119},
		{"Booster Box", &Trend{Signal: SignalClimbing}, stage, 0.019, FromAge, 120},
		{"Booster Box", &Trend{Signal: SignalClimbing}, stage, 0, FromAge, 310}, // Planeshift (309 months): 0%, not +8%
		{"Booster Box", nil, stage, 0, FromAge, 240},
		{"Collector Booster", &Trend{Signal: SignalRising}, stage, 0, "", 61},     // no collector record that old
		{"Play Booster", &Trend{Signal: SignalRising}, stage, 0.06, FromStage, 0}, // not proven for regular
		{"Collector Booster", &Trend{Signal: SignalRising}, stage, 0.077, FromSignal, 0},
		{"Play Booster", &Trend{Signal: SignalFloor}, stage, 0.06, FromStage, 0},
		{"Play Booster", &Trend{Signal: SignalNew}, nil, -0.065, FromSignal, 0},
		{"Play Booster", &Trend{Signal: SignalNew}, &RowLifecycle{Stage: StageFalling}, -0.065, FromSignal, 0}, // no record for the stage
		{"Play Booster", &Trend{Signal: SignalStable}, nil, 0, "", 0},
		{"Play Booster", nil, nil, 0, "", 0},
	}
	for _, c := range cases {
		got, from := expectedChange(c.kind, c.t, c.l, c.m)
		if math.Abs(got-c.want) > 1e-9 || from != c.from {
			t.Errorf("%s %+v: %v %q, want %v %q", c.kind, c.t, got, from, c.want, c.from)
		}
	}
}

func TestBestDeals_NoCatalog(t *testing.T) {
	trendsDB(t)
	rr := httptest.NewRecorder()
	withMockClient(403, "", func() {
		newTestTrendsHandler(t).BestDeals(rr, httptest.NewRequest(http.MethodGet, "/api/best-deals", nil))
	})
	if rr.Code != http.StatusBadGateway {
		t.Errorf("no catalog: %d", rr.Code)
	}
}

func TestBestDealsLive(t *testing.T) {
	ctx := ctDB(t)
	pool := testhelper.Pool(t)
	requests := fakeCardTrader(t, false)
	ctLiveMu.Lock()
	ctLiveSeen = map[int]ctLiveEntry{}
	ctLiveMu.Unlock()
	_ = db.SaveCardTraderExpansion(ctx, pool, 1, []db.CTBlueprint{{BlueprintID: 10, MTGStocksID: 1, Name: "Test Set Draft Booster"}})
	h := newTestTrendsHandler(t)
	get := func(q string) (int, []Deal) {
		rr := httptest.NewRecorder()
		withMockClient(200, fakeSetsJSON, func() { h.BestDealsLive(rr, httptest.NewRequest(http.MethodGet, "/api/best-deals/live"+q, nil)) })
		var resp struct{ Offers []Deal }
		_ = json.Unmarshal(rr.Body.Bytes(), &resp)
		return rr.Code, resp.Offers
	}
	code, offers := get("?ids=1,4,x")
	if code != 200 || len(offers) != 2 {
		t.Fatalf("live: %d %+v", code, offers)
	}
	byLang := map[string]Deal{}
	for _, o := range offers {
		byLang[o.Language] = o
	}
	if byLang["en"].Price != 6.94 || byLang["ja"].Price != 4.95 || byLang["ja"].MarketPrice != 4.5 {
		t.Errorf("fresh prices: %+v", byLang)
	}
	if n := requests.Load(); n != 1 {
		t.Errorf("requests: %d", n)
	}
	// Within 5 minutes: cached, CardTrader isn't asked again.
	get("?ids=1")
	if n := requests.Load(); n != 1 {
		t.Errorf("cached: %d requests", n)
	}
	if code, _ := get("?ids="); code != http.StatusBadRequest {
		t.Errorf("no ids: %d", code)
	}
	// CardTrader down (after the cache expires): 502.
	ctLiveMu.Lock()
	ctLiveSeen = map[int]ctLiveEntry{}
	ctLiveMu.Unlock()
	cardTraderBase = "http://127.0.0.1:1"
	if code, _ := get("?ids=1"); code != http.StatusBadGateway {
		t.Errorf("CardTrader down: %d", code)
	}
	// No token: nothing to check.
	cardTraderToken = ""
	if code, offers := get("?ids=1"); code != 200 || len(offers) != 0 {
		t.Errorf("no token: %d %+v", code, offers)
	}
	// No catalog.
	rr := httptest.NewRecorder()
	resetProductsCache()
	withMockClient(403, "", func() { h.BestDealsLive(rr, httptest.NewRequest(http.MethodGet, "/api/best-deals/live?ids=1", nil)) })
	if rr.Code != http.StatusBadGateway {
		t.Errorf("no catalog: %d", rr.Code)
	}
}

func TestAlertLanguages_DealAlertsFollowThem(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "app_settings")
	if _, err := pool.Exec(ctx, `TRUNCATE app_settings`); err != nil {
		t.Fatal(err)
	}
	ntfy := newFakeNtfy(t)
	h := newTestTrendsHandler(t)
	call := func(method, body string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		h.AlertLanguages(rr, httptest.NewRequest(method, "/api/alert-languages", strings.NewReader(body)))
		return rr
	}
	if rr := call(http.MethodGet, ""); rr.Code != 200 || !strings.Contains(rr.Body.String(), `"languages":null`) {
		t.Fatalf("unset: %d %s", rr.Code, rr.Body)
	}
	// A watched pack whose only deal is a French listing.
	_ = db.SetWatch(ctx, pool, db.Watch{MTGStocksID: 4})
	_ = db.ReplaceStoreOffers(ctx, pool, "CardTrader", []db.Offer{
		{URL: "fr", MTGStocksID: 4, Title: "Another Set Booster · French · ships from FR via Zero", Price: 2, Available: true, Language: "fr"},
	})
	if rr := call(http.MethodPut, `{"languages":["en","ja"]}`); rr.Code != http.StatusNoContent {
		t.Fatalf("put: %d", rr.Code)
	}
	if rr := call(http.MethodGet, ""); !strings.Contains(rr.Body.String(), `["en","ja"]`) {
		t.Errorf("get: %s", rr.Body)
	}
	withMockClient(200, fakeSetsJSON, func() {
		if n, err := NotifyAlerts(ctx, pool); n != 0 || err != nil {
			t.Errorf("French deal while French is off: %d %v (%v)", n, err, ntfy.bodies)
		}
	})
	// Every language again: the deal alerts.
	_ = call(http.MethodPut, `{"languages":null}`)
	withMockClient(200, fakeSetsJSON, func() {
		if n, err := NotifyAlerts(ctx, pool); n != 1 || err != nil {
			t.Errorf("French on: %d %v", n, err)
		}
	})
	if rr := call(http.MethodPut, `nope`); rr.Code != http.StatusBadRequest {
		t.Errorf("bad body: %d", rr.Code)
	}
	many := func(n int) string {
		langs := make([]string, n)
		for i := range langs {
			langs[i] = fmt.Sprintf("%q", fmt.Sprint("l", i))
		}
		return `{"languages":[` + strings.Join(langs, ",") + `]}`
	}
	if rr := call(http.MethodPut, many(20)); rr.Code != http.StatusNoContent {
		t.Errorf("20 languages (the most): %d", rr.Code)
	}
	if rr := call(http.MethodPut, many(21)); rr.Code != http.StatusBadRequest {
		t.Errorf("21 languages: %d", rr.Code)
	}
	if _, err := alertLanguages(ctx, closedPool(t)); err == nil {
		t.Error("db down: want an error")
	}
	rr := httptest.NewRecorder()
	(&TrendsHandler{pool: closedPool(t)}).AlertLanguages(rr, httptest.NewRequest(http.MethodGet, "/api/alert-languages", nil))
	if rr.Code != http.StatusInternalServerError {
		t.Errorf("get, db down: %d", rr.Code)
	}
	rr = httptest.NewRecorder()
	(&TrendsHandler{pool: closedPool(t)}).AlertLanguages(rr, httptest.NewRequest(http.MethodPut, "/api/alert-languages", strings.NewReader(`{"languages":[]}`)))
	if rr.Code != http.StatusInternalServerError {
		t.Errorf("put, db down: %d", rr.Code)
	}
}

func TestLiveCardKingdom(t *testing.T) {
	fakeStoreIDs(t)
	var n int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		_, _ = w.Write([]byte(`{"meta":{"base_url":"https://ck.example/"},"data":[
			{"id":1004,"url":"mtg-sealed/another","name":"Another Set Booster Pack","price_retail":"2.49","qty_retail":3}]}`))
	}))
	defer srv.Close()
	orig := cardKingdomURL
	cardKingdomURL = srv.URL
	t.Cleanup(func() { cardKingdomURL = orig })
	ckLiveMu.Lock()
	ckLiveOffer = nil
	ckLiveMu.Unlock()
	c, _ := parseCatalog([]byte(fakeSetsJSON))
	idx := newPackIndex(c.products)
	got, err := liveCardKingdom(context.Background(), idx, []int{4, 1})
	if err != nil || len(got) != 1 || got[0].Price != 2.49 || got[0].SeenAt.IsZero() {
		t.Fatalf("live CK: %+v %v", got, err)
	}
	if got, _ := liveCardKingdom(context.Background(), idx, []int{1}); len(got) != 0 || n != 1 {
		t.Errorf("cached (one request), other pack: %+v, %d requests", got, n)
	}
	// Re-read once ctLiveCache has passed, not before.
	now := time.Now()
	origClock := ctLiveClock
	t.Cleanup(func() { ctLiveClock = origClock })
	ckLiveMu.Lock()
	ckLiveAt = now
	ckLiveMu.Unlock()
	ctLiveClock = func() time.Time { return now.Add(ctLiveCache - time.Second) }
	_, _ = liveCardKingdom(context.Background(), idx, []int{4})
	ctLiveClock = func() time.Time { return now.Add(ctLiveCache) }
	_, _ = liveCardKingdom(context.Background(), idx, []int{4})
	if n != 2 {
		t.Errorf("want one re-read at exactly ctLiveCache: %d requests", n)
	}
	cardKingdomURL = ""
	if got, err := liveCardKingdom(context.Background(), idx, []int{4}); err != nil || len(got) != 0 {
		t.Errorf("off: %+v %v", got, err)
	}
	cardKingdomURL = "http://127.0.0.1:1"
	ckLiveMu.Lock()
	ckLiveOffer = nil
	ckLiveMu.Unlock()
	if _, err := liveCardKingdom(context.Background(), idx, []int{4}); err == nil {
		t.Error("unreachable: want an error")
	}
}

// Listings and candidates say how many packs of their set and pack type are in
// the collection, for the filter that hides them.
func TestStockOnListings(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	resetContents(t)
	if _, err := db.AddPack(ctx, pool, 999, "x", "Test Set", "TST", "Draft Booster", 5, 1, nil, 15); err != nil {
		t.Fatal(err)
	}
	_ = db.ReplaceStoreOffers(ctx, pool, "CardTrader", []db.Offer{
		{URL: "a", MTGStocksID: 1, Title: "Test Set Draft Booster", Price: 3, Available: true},
		{URL: "b", MTGStocksID: 4, Title: "Another Set Draft Booster", Price: 2, Available: true},
	})
	want := map[int]int{1: 5, 2: 0, 4: 0}
	_, b := getBest(t, newTestTrendsHandler(t))
	if len(b.Candidates) != 5 {
		t.Fatalf("candidates: %+v", b.Candidates)
	}
	for _, c := range b.Candidates {
		if c.Stock != want[c.MTGStocksID] {
			t.Errorf("candidate %d at %s: stock %d, want %d", c.MTGStocksID, c.Store, c.Stock, want[c.MTGStocksID])
		}
	}
	rr := httptest.NewRecorder()
	withMockClient(200, fakeSetsJSON, func() {
		newTestTrendsHandler(t).StoreOffers(rr, httptest.NewRequest(http.MethodGet, "/api/store-offers", nil))
	})
	var resp struct{ Offers []Deal }
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil || len(resp.Offers) != 2 {
		t.Fatalf("offers: %v %+v", err, resp.Offers)
	}
	for _, o := range resp.Offers {
		if o.Stock != want[o.MTGStocksID] {
			t.Errorf("offer %d: stock %d, want %d", o.MTGStocksID, o.Stock, want[o.MTGStocksID])
		}
	}
}
