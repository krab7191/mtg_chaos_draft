package handlers

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"mtg-chaos-draft/db"
	"mtg-chaos-draft/testhelper"
)

func TestPackIndex_MatchesRealTitles(t *testing.T) {
	c, _ := loadRealCatalog(t)
	idx := newPackIndex(c.products)
	want := map[string]string{ // title -> "Set | Type"
		"Magic the Gathering: Prophecy Booster Pack":            "Prophecy | Booster Pack",
		"Magic the Gathering: Judgment Booster Pack":            "Judgment | Booster Pack",
		"Magic the Gathering: Shards of Alara Booster Pack":     "Shards of Alara | Booster Pack",
		"MTG Alara Reborn Booster Pack":                         "Alara Reborn | Booster Pack",
		"Magic: The Gathering - 4th Edition Booster Pack":       "Fourth Edition | Booster Pack",
		"Revised Booster Pack":                                  "Revised Edition | Booster Pack",
		"Magic the Gathering: Duskmourn Play Booster Pack":      "Duskmourn: House of Horror | Play Booster",
		"Duskmourn: House of Horror Collector Booster":          "Duskmourn: House of Horror | Collector Booster",
		"Kaldheim Set Booster Pack":                             "Kaldheim | Set Booster",
		"Kaldheim Draft Booster Pack":                           "Kaldheim | Draft Booster",
		"Magic the Gathering: Mirage Booster Pack":              "Mirage | Booster Pack",
		"Magic the Gathering: Theros Beyond Death Booster":      "Theros: Beyond Death | Booster Pack",
		"Theros Booster Pack":                                   "Theros | Booster Pack",
		"Zendikar Rising Booster Pack":                          "",                        // draft or set booster? can't tell
		"Magic the Gathering: Scourge Booster Box":              "",                        // a box
		"Magic the Gathering: Prophecy Booster Pack (Japanese)": "Prophecy | Booster Pack", // foreign packs are kept (labelled)
		"Magic the Gathering: Onslaught Booster Pack Lot (3)":   "",
		"Magic the Gathering: Mirage Booster Pack x2":           "",
		"Eighth Edition: Demo Game Booster":                     "", // a promo, not the set's booster (CardTrader)
		"Portal Second Age Demo Game Booster Pack":              "",
		"Core Set 2020 Welcome Booster":                         "",
		"Ninth Edition Sampler Booster":                         "",
		"Portal Second Age: Demo Game Booster":                  "",
		"Portal Second Age Two Player Booster Pack":             "",
		"Guilds of Ravnica Guild Kit Booster":                   "",
		"Ravnica Allegiance Promo Pack":                         "",
		`Secrets of Strixhaven: "Quandrix" Seeded Booster`:      "",
		"Magic the Gathering: Tempest Theme Deck":               "",
		"Magic the Gathering: Kaldheim Jumpstart Booster Pack":  "",
		"Pokemon Scarlet & Violet Booster Pack":                 "",
	}
	for title, exp := range want {
		p, ok := idx.match(title)
		got := ""
		if ok {
			got = p.SetName + " | " + p.ProductType
		}
		if got != exp {
			t.Errorf("%q: got %q, want %q", title, got, exp)
		}
	}
}

// Tests never reach real stores: individual tests point a store at a fake.
func init() {
	shopifyStores, cardKingdomURL, evEnabled = nil, "", false
	// The stores tests list offers under count as read.
	activeStoresOverride = []string{"S", "Fake Store", "Card Kingdom", "CardTrader", "Collector Store"}
}

// fakeShopify serves a collection: page 1 is full (250 products) so a second
// page is fetched. status, if set, answers every request instead.
func fakeShopify(t *testing.T, status int) (*httptest.Server, *int) {
	t.Helper()
	requests := 0
	page1 := make([]map[string]any, 0, 250)
	page1 = append(page1,
		shopifyJSON("Magic the Gathering: Test Set Draft Booster Pack", "test-draft", "3.50", true),    // 22% under $4.50: a deal
		shopifyJSON("Magic the Gathering: Test Set Collector Booster", "test-collector", "9.00", true), // above market
		shopifyJSON("Magic the Gathering: Another Set Booster Pack", "another", "2.00", false),         // cheap but sold out
		shopifyJSON("Magic the Gathering: Test Set Booster Box", "test-box", "99.00", true),            // not a pack
	)
	for len(page1) < 250 {
		page1 = append(page1, shopifyJSON("Pokemon Card Sleeves", fmt.Sprintf("sleeves-%d", len(page1)), "5.00", true))
	}
	page2 := []map[string]any{{
		"title": "Magic the Gathering: Another Set Draft Booster Pack", "handle": "another-variants",
		"variants": []map[string]any{
			{"id": 11, "title": "Single Pack", "price": "2.40", "available": true},
			{"id": 12, "title": "Booster Box (36)", "price": "80.00", "available": true},
		},
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		if r.URL.Path != "/collections/mtg/products.json" {
			http.NotFound(w, r)
			return
		}
		products := page1
		if r.URL.Query().Get("page") == "2" {
			products = page2
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"products": products})
	}))
	t.Cleanup(srv.Close)
	origStores, origBase, origDelay, origRetry := shopifyStores, storeBaseURL, storePageDelay, storeRetryDelay
	shopifyStores = []shopifyStore{{Name: "Fake Store", Domain: "fake.example", Collection: "mtg"}}
	storeBaseURL = func(string) string { return srv.URL }
	storePageDelay, storeRetryDelay = 0, 0
	t.Cleanup(func() {
		shopifyStores, storeBaseURL, storePageDelay, storeRetryDelay = origStores, origBase, origDelay, origRetry
	})
	return srv, &requests
}

func shopifyJSON(title, handle, price string, available bool) map[string]any {
	return map[string]any{"title": title, "handle": handle,
		"variants": []map[string]any{{"id": 1, "title": "Default Title", "price": price, "available": available}}}
}

func TestRefreshStoreOffers(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	_, requests := fakeShopify(t, 0)
	withMockClient(200, fakeSetsJSON, func() { RefreshStoreOffers(ctx, pool) })
	if *requests != 2 {
		t.Errorf("want 2 page requests, got %d", *requests)
	}
	offers, _ := db.ListStoreOffers(ctx, pool)
	got := map[string]db.Offer{}
	for _, o := range offers {
		got[o.Title] = o
	}
	if len(offers) != 4 {
		t.Fatalf("want 4 pack listings (box and sleeves skipped), got %+v", offers)
	}
	single := got["Magic the Gathering: Another Set Draft Booster Pack - Single Pack"]
	if single.MTGStocksID != 4 || single.Price != 2.40 || !strings.HasSuffix(single.URL, "/products/another-variants?variant=11") {
		t.Errorf("variant listing: %+v", single)
	}
	if d := got["Magic the Gathering: Test Set Draft Booster Pack"]; d.MTGStocksID != 1 || !d.Available || d.Store != "Fake Store" {
		t.Errorf("draft listing: %+v", d)
	}

	// The API: discounts against market, deals flagged, best first.
	h := newTestTrendsHandler(t)
	rr := httptest.NewRecorder()
	withMockClient(200, fakeSetsJSON, func() { h.StoreOffers(rr, httptest.NewRequest(http.MethodGet, "/api/store-offers", nil)) })
	var resp struct {
		Offers []Deal `json:"offers"`
		Stores []string
	}
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Offers) != 4 || resp.Offers[0].SetName != "Another Set" || resp.Offers[0].IsDeal {
		t.Fatalf("offers: %+v", resp.Offers) // sold-out $2 pack: biggest discount, not a deal
	}
	var deals []string
	for _, o := range resp.Offers {
		if o.IsDeal {
			deals = append(deals, fmt.Sprintf("%s %.0f%%", o.Title, o.Discount*100))
		}
	}
	if len(deals) != 2 { // $3.50 vs $4.50 (22%) and $2.40 vs $3.00 (20%)
		t.Errorf("deals: %v", deals)
	}
}

func TestRefreshStoreOffers_FailureKeepsLastListing(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	_ = db.ReplaceStoreOffers(ctx, pool, "Fake Store", []db.Offer{{URL: "https://x/1", MTGStocksID: 1, Title: "kept", Price: 4, Available: true}})
	_, requests := fakeShopify(t, http.StatusTooManyRequests)
	withMockClient(200, fakeSetsJSON, func() { RefreshStoreOffers(ctx, pool) })
	if *requests != 2 {
		t.Errorf("a 429 should be retried once, then stop the store's run: got %d requests", *requests)
	}
	if offers, _ := db.ListStoreOffers(ctx, pool); len(offers) != 1 || offers[0].Title != "kept" {
		t.Errorf("last listing should be kept: %+v", offers)
	}
}

func TestNotifyAlerts_Deal(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	ntfy := newFakeNtfy(t)
	_ = db.SetWatch(ctx, pool, db.Watch{MTGStocksID: 4}) // Another Set Draft Booster, market $3.00
	_ = db.ReplaceStoreOffers(ctx, pool, "Fake Store", []db.Offer{
		{URL: "https://fake.example/products/a", MTGStocksID: 4, Title: "Another Set Booster Pack", Price: 2.40, Available: true},
	})
	withMockClient(200, fakeSetsJSON, func() {
		if n, err := NotifyAlerts(ctx, pool); n != 1 || err != nil {
			t.Fatalf("%d %v", n, err)
		}
	})
	if ntfy.got[0].Get("Title") != "Deal: Another Set Draft Booster" ||
		ntfy.bodies[0] != "$2.40 + shipping & tax at Fake Store, 20% under TCG market ($3.00). https://fake.example/products/a" {
		t.Errorf("deal message: %q / %q", ntfy.got[0].Get("Title"), ntfy.bodies[0])
	}
	line := alertLine(watchedAlert{product: SearchResult{SetName: "S", ProductType: "Booster Pack"}, trend: &Trend{},
		deal: &Deal{Offer: db.Offer{Store: "X", Price: 2}, Discount: 0.2}}, AlertDeal)
	if line != "$ S Booster Pack: $2.00 + shipping & tax at X, 20% under market" {
		t.Errorf("deal line: %q", line)
	}
	// Plenty of stock mutes it.
	if got := withDealAlert(nil, &db.Watch{}, &Deal{}, muteAtStock); len(got) != 0 {
		t.Errorf("muted: %v", got)
	}
}

const ckGolden = "testdata/cardkingdom_matches.golden.txt"

// Card Kingdom's real sealed list (the whole feed, 2026-12-07) matched by
// verified product id: every match is recorded, so changes show up as a diff.
// Regenerate with: go test ./handlers -run TestCardKingdom_RealList -update
func TestCardKingdom_RealList(t *testing.T) {
	raw, err := os.ReadFile("testdata/cardkingdom_sealed.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	zr, _ := gzip.NewReader(bytes.NewReader(raw))
	body, _ := io.ReadAll(zr)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(body) }))
	t.Cleanup(srv.Close)
	orig := cardKingdomURL
	cardKingdomURL = srv.URL
	t.Cleanup(func() { cardKingdomURL = orig })

	c, _ := loadRealCatalog(t)
	offers, n, err := fetchCardKingdom(context.Background(), newPackIndex(c.sealed()))
	if err != nil || n < 400 {
		t.Fatalf("%d items, %v", n, err)
	}
	byID := map[int]SearchResult{}
	for _, p := range c.sealed() {
		byID[p.MTGStocksID] = p
	}
	lines := make([]string, 0, len(offers))
	for _, o := range offers {
		p := byID[o.MTGStocksID]
		lines = append(lines, fmt.Sprintf("%s -> %s | %s", o.Title, p.SetName, p.ProductType))
	}
	sort.Strings(lines)
	got := strings.Join(lines, "\n") + "\n"
	if *updateGolden {
		if err := os.WriteFile(ckGolden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(ckGolden)
	if err != nil {
		t.Fatalf("%v (run with -update)", err)
	}
	if got != string(want) {
		t.Errorf("Card Kingdom matches changed; review, then run with -update")
	}
	// Spot check the user confirmed on the site (URL; the price is the feed's
	// on 2026-12-07).
	for _, o := range offers {
		if o.Title == "Dragon's Maze Booster Pack" && (o.Price != 4.99 || !o.Available || o.URL != "https://www.cardkingdom.com/mtg-sealed/dragons-maze-booster-pack") {
			t.Errorf("Dragon's Maze: %+v", o)
		}
	}
	// A variant listing only ever matches that same variant, never the
	// regular product.
	for _, l := range lines {
		listing, product, _ := strings.Cut(l, " -> ")
		for _, v := range []string{"Premium Foil", "VIP", "Special Edition", "Faction", "JAPANESE", "Vol. 2"} {
			if strings.Contains(listing, v) != strings.Contains(product, v) {
				t.Errorf("variant matched to another product: %s", l)
			}
		}
	}
}

func TestCardKingdom_Failures(t *testing.T) {
	idx := newPackIndex(nil)
	for _, tc := range []struct {
		status int
		body   string
	}{{http.StatusTooManyRequests, ""}, {200, "not json"}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		}))
		orig := cardKingdomURL
		cardKingdomURL = srv.URL
		if _, _, err := fetchCardKingdom(context.Background(), idx); err == nil {
			t.Errorf("status %d body %q: want an error", tc.status, tc.body)
		}
		cardKingdomURL = orig
		srv.Close()
	}
	cardKingdomURL = "http://127.0.0.1:1" // nothing listening
	defer func() { cardKingdomURL = "" }()
	if _, _, err := fetchCardKingdom(context.Background(), idx); err == nil {
		t.Error("unreachable: want an error")
	}
	cardKingdomURL = "::bad"
	if _, _, err := fetchCardKingdom(context.Background(), idx); err == nil {
		t.Error("bad URL: want an error")
	}
}

func TestRefreshStoreOffers_CardKingdom(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	fakeStoreIDs(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"meta":{"base_url":"https://ck.example/"},"data":[
			{"id":1009,"url":"mtg-sealed/test-box","name":"Test Set Booster Box","price_retail":"99.99","qty_retail":1},
			{"id":1001,"url":"mtg-sealed/test-free","name":"Test Set Draft Booster Pack","price_retail":"0","qty_retail":1},
			{"id":1001,"url":"mtg-sealed/test-garbled","name":"Test Set Draft Booster Pack","price_retail":"n/a","qty_retail":1},
			{"id":1004,"url":"mtg-sealed/another","name":"Another Set Booster Pack","price_retail":"2.49","qty_retail":12},
			{"id":1002,"url":"mtg-sealed/test-sold-out","name":"Test Set Collector Booster Pack","price_retail":"9.99","qty_retail":0}]}`))
	}))
	t.Cleanup(srv.Close)
	orig := cardKingdomURL
	cardKingdomURL = srv.URL
	t.Cleanup(func() { cardKingdomURL = orig })

	withMockClient(200, fakeSetsJSON, func() { RefreshMarketplaces(ctx, pool) })
	offers, _ := db.ListStoreOffers(ctx, pool)
	// The box and the $0 and unpriced listings are skipped; a sold-out pack is
	// listed as unavailable.
	byURL := map[string]db.Offer{}
	for _, o := range offers {
		byURL[strings.TrimPrefix(o.URL, "https://ck.example/mtg-sealed/")] = o
	}
	if len(offers) != 2 || byURL["another"].Store != "Card Kingdom" || !byURL["another"].Available {
		t.Fatalf("offers: %+v", offers)
	}
	if o, ok := byURL["test-sold-out"]; !ok || o.Available {
		t.Errorf("sold-out pack: want listed, unavailable: %+v", o)
	}
	rr := httptest.NewRecorder()
	withMockClient(200, fakeSetsJSON, func() {
		newTestTrendsHandler(t).StoreOffers(rr, httptest.NewRequest(http.MethodGet, "/api/store-offers", nil))
	})
	if !strings.Contains(rr.Body.String(), `"stores":["Card Kingdom"]`) {
		t.Errorf("stores: %s", rr.Body.String())
	}
}

func TestDeals_PreordersAndLanguages(t *testing.T) {
	future := time.Now().UTC().AddDate(0, 2, 0).Format(time.DateOnly)
	price := 50.0
	products := []SearchResult{
		{MTGStocksID: 1, SetName: "Nauctis", ProductType: "Collector Booster", ReleasedAt: future, MarketPrice: &price},
		{MTGStocksID: 2, SetName: "Old", ProductType: "Booster Pack", ReleasedAt: "2010-01-01", MarketPrice: &price},
	}
	offers := []db.Offer{
		{Store: "CardTrader", URL: "a", MTGStocksID: 1, Title: "Nauctis Collector Booster · English · ships from US", Price: 30, Available: true},
		{Store: "CardTrader", URL: "b", MTGStocksID: 2, Title: "Old Booster · Japanese · ships from JP", Price: 30, Available: true, Language: "ja"},
	}
	deals := offersWithMarket(offers, products)
	byID := map[int]Deal{}
	for _, d := range deals {
		byID[d.MTGStocksID] = d
	}
	if _, shown := byID[1]; shown {
		t.Errorf("a preorder's listings aren't shown: %+v", byID[1])
	}
	if !byID[2].IsDeal {
		t.Errorf("released pack 40%% under: %+v", byID[2])
	}
	if best := bestDeals(offers, products); best[1] != nil || best[2] == nil {
		t.Errorf("best deals: %+v", best)
	}
	d := byID[2]
	title, body := alertMessage(watchedAlert{product: products[1], trend: &Trend{}, deal: &d}, AlertDeal)
	if title != "Deal: Old Booster Pack" || !strings.HasPrefix(body, "$30.00 + shipping & tax at CardTrader (Japanese), 40% under TCG market") {
		t.Errorf("message: %q / %q", title, body)
	}
	if got := languageNote("xx"); got != " (xx)" {
		t.Errorf("unknown language: %q", got)
	}
}

// Store requests can go through the home proxy (MTGSTOCKS_PROXY), as
// MTGStocks requests do.
func TestStoreClient_ThroughProxy(t *testing.T) {
	var seen string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.URL.String() // a forward proxy is asked for the full URL
		_, _ = w.Write([]byte(`{"products":[]}`))
	}))
	defer proxy.Close()
	c := newProxiedClient(proxy.URL, 5*time.Second)
	resp, err := c.Get("http://store.example/collections/mtg/products.json")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if seen != "http://store.example/collections/mtg/products.json" {
		t.Errorf("proxy saw %q", seen)
	}
	if newProxiedClient("::bad", time.Second).Transport != nil || newProxiedClient("", time.Second).Transport != nil {
		t.Error("no valid proxy means direct")
	}
}

// Ravnica Allegiance Collector Booster: MTGStocks has no market price (no
// sales), only a $1,875 average asking price. A $160 listing elsewhere isn't
// "91% under market".
func TestDeals_NoSalesIsNeverADeal(t *testing.T) {
	c, _ := loadRealCatalog(t)
	var rna *SearchResult
	for i, p := range c.products {
		if p.SetName == "Ravnica Allegiance" && p.ProductType == "Collector Booster" {
			rna = &c.products[i]
		}
	}
	if rna == nil || !rna.NoSales || rna.MarketPrice == nil || *rna.MarketPrice != 1875 {
		t.Fatalf("RNA Collector Booster: %+v", rna)
	}
	// Its store listings aren't shown at all, and it isn't tracked.
	deals := offersWithMarket([]db.Offer{{Store: "CardTrader", URL: "x", MTGStocksID: rna.MTGStocksID, Price: 160, Available: true, Language: "ja"}}, c.products)
	if len(deals) != 0 {
		t.Errorf("listings against asking prices: %+v", deals)
	}
	for _, p := range trackedProducts(c) {
		if p.NoSales {
			t.Errorf("tracked without sales: %s %s", p.SetName, p.ProductType)
		}
	}
	// Ordinary packs have real market prices.
	for _, p := range c.products {
		if p.SetName == "Dragon's Maze" && p.ProductType == "Booster Pack" && p.NoSales {
			t.Error("Dragon's Maze has sales")
		}
	}
}

// Listings of title-matched stores saved under an older matcher are
// re-checked when shown: the demo and sampler boosters the user saw disappear
// without waiting for a refresh. Card Kingdom and CardTrader listings were
// matched by verified id when read, so a title the matcher can't parse
// (Jumpstart, Mystery Booster) still shows.
func TestOffersWithMarket_RechecksStoredMatches(t *testing.T) {
	c, _ := loadRealCatalog(t)
	var eighth, ninth int
	for _, p := range c.products {
		if p.ProductType == "Booster Pack" && p.SetName == "8th Edition" {
			eighth = p.MTGStocksID
		}
		if p.ProductType == "Booster Pack" && p.SetName == "9th Edition" {
			ninth = p.MTGStocksID
		}
	}
	if eighth == 0 || ninth == 0 {
		t.Fatal("8th/9th Edition packs not in the catalog")
	}
	offers := []db.Offer{
		{Store: "Fake Store", URL: "a", MTGStocksID: eighth, Title: "Eighth Edition: Demo Game Booster", Price: 20, Available: true},
		{Store: "Fake Store", URL: "b", MTGStocksID: ninth, Title: "Ninth Edition Sampler Booster", Price: 20, Available: true},
		{Store: "Fake Store", URL: "c", MTGStocksID: eighth, Title: "Eighth Edition Booster Pack", Price: 25, Available: true},
		{Store: "Card Kingdom", URL: "d", MTGStocksID: ninth, Title: "9th Edition Booster Pack (by id)", Price: 25, Available: true},
	}
	got := offersWithMarket(offers, c.products)
	if len(got) != 2 || got[0].URL != "c" || got[1].URL != "d" {
		t.Errorf("want the real 8th Edition booster and the id-matched listing, got %+v", got)
	}
}

// Listings far above market (wrong matches, joke prices) aren't shown.
func TestOffersWithMarket_DropsAbsurdPrices(t *testing.T) {
	price := 10.0
	products := []SearchResult{{MTGStocksID: 1, SetName: "Old", ProductType: "Booster Pack", ReleasedAt: "2010-01-01", MarketPrice: &price}}
	offers := []db.Offer{
		{Store: "S", URL: "a", MTGStocksID: 1, Title: "Old Booster Pack", Price: 12941.5, Available: true},
		{Store: "S", URL: "b", MTGStocksID: 1, Title: "Old Booster Pack", Price: 19.99, Available: true},
		{Store: "S", URL: "c", MTGStocksID: 1, Title: "Old Booster Pack", Price: 20.01, Available: true},
	}
	got := offersWithMarket(offers, products)
	if len(got) != 1 || got[0].URL != "b" {
		t.Errorf("want only the listing under 2x market, got %+v", got)
	}
}

// Box and pack prices that don't add up are flagged (real catalog): MTGStocks'
// Tempest box ($62,498) is 16.5× its 36 packs. LotR's tracked Collector box is
// the regular one (not the Special Edition display, ~3× the price), so its
// prices agree.
func TestPriceDoubts_RealCatalog(t *testing.T) {
	c, _ := loadRealCatalog(t)
	find := func(list []SearchResult, set, typ string) SearchResult {
		for _, p := range list {
			if p.SetName == set && p.ProductType == typ {
				return p
			}
		}
		t.Fatalf("no %s %s", set, typ)
		return SearchResult{}
	}
	lotr := "The Lord of the Rings: Tales of Middle-earth"
	if box := find(c.boxes, lotr, "Collector Booster Box"); box.MTGStocksID != 5064 || box.PacksPerBox != 12 || box.PriceDoubt != "" {
		t.Errorf("LotR collector box: %+v", box)
	}
	if box := find(c.boxes, lotr, "Jumpstart Booster Box"); box.MTGStocksID != 5076 {
		t.Errorf("LotR Jumpstart box: the original, not Vol. 2: %+v", box)
	}
	box := find(c.boxes, "Tempest", "Booster Box")
	if !strings.Contains(box.PriceDoubt, "may be priced as a case") || find(c.products, "Tempest", "Booster Pack").PriceDoubt == "" {
		t.Errorf("Tempest: box %q", box.PriceDoubt)
	}
	if d := find(c.boxes, "Bloomburrow", "Play Booster Box").PriceDoubt; d != "" {
		t.Errorf("an ordinary box flagged: %q", d)
	}
	n := 0
	for _, b := range c.boxes {
		if b.PriceDoubt != "" {
			n++
		}
	}
	if n == 0 || n > 10 {
		t.Errorf("%d boxes flagged; expected a handful", n)
	}
	// Doubtful products show no store listings.
	pack := find(c.products, "Tempest", "Booster Pack")
	if got := offersWithMarket([]db.Offer{{Store: "S", URL: "u", MTGStocksID: pack.MTGStocksID, Title: "Tempest Booster Pack", Price: 50, Available: true}}, c.products); len(got) != 0 {
		t.Errorf("listings against a doubtful price: %+v", got)
	}
}

// An English listing 60%+ under market is flagged for checking, not a deal;
// a foreign one that cheap is plausible.
func TestOffersWithMarket_SuspiciouslyCheap(t *testing.T) {
	price := 10.0
	products := []SearchResult{{MTGStocksID: 1, SetName: "Old", ProductType: "Booster Pack", ReleasedAt: "2010-01-01", MarketPrice: &price}}
	got := offersWithMarket([]db.Offer{
		{Store: "S", URL: "en", MTGStocksID: 1, Title: "Old Booster Pack", Price: 3, Available: true},
		{Store: "S", URL: "it", MTGStocksID: 1, Title: "Old Booster Pack", Price: 3, Available: true, Language: "it"},
	}, products)
	byURL := map[string]Deal{}
	for _, d := range got {
		byURL[d.URL] = d
	}
	if !byURL["en"].Suspicious || byURL["en"].IsDeal {
		t.Errorf("English 70%% under: %+v", byURL["en"])
	}
	if byURL["it"].Suspicious || !byURL["it"].IsDeal {
		t.Errorf("Italian 70%% under: %+v", byURL["it"])
	}
}

// A store no longer read (e.g. removed after it blocked the server) leaves no
// listings: hidden at once, deleted on the next refresh. Old listings from any
// store are hidden too. (Two stale Galactic Toys listings topped Best Deals.)
func TestStaleAndRemovedStoresAreHidden(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	price := 10.0
	products := []SearchResult{{MTGStocksID: 1, SetName: "Old", ProductType: "Booster Pack", ReleasedAt: "2010-01-01", MarketPrice: &price}}
	offers := []db.Offer{
		{Store: "Galactic Toys", URL: "gt", MTGStocksID: 1, Title: "Old Booster Pack", Price: 4.5, Available: true},
		{Store: "S", URL: "old", MTGStocksID: 1, Title: "Old Booster Pack", Price: 5, Available: true, SeenAt: time.Now().Add(-72 * time.Hour)},
		{Store: "S", URL: "fresh", MTGStocksID: 1, Title: "Old Booster Pack", Price: 6, Available: true, SeenAt: time.Now()},
	}
	got := offersWithMarket(offers, products)
	if len(got) != 1 || got[0].URL != "fresh" {
		t.Errorf("want only the fresh listing from a store still read, got %+v", got)
	}
	_ = db.ReplaceStoreOffers(ctx, pool, "Galactic Toys", offers[:1])
	_ = db.ReplaceStoreOffers(ctx, pool, "S", offers[2:])
	withMockClient(200, fakeSetsJSON, func() { RefreshStoreOffers(ctx, pool) })
	left, _ := db.ListStoreOffers(ctx, pool)
	for _, o := range left {
		if o.Store == "Galactic Toys" {
			t.Errorf("a removed store's listing survived the refresh: %+v", o)
		}
	}
	if len(left) != 1 {
		t.Errorf("left: %+v", left)
	}
	if err := db.DeleteOffersExcept(ctx, closedPool(t), nil); err == nil {
		t.Error("db down: want an error")
	}
}

func TestActiveStores(t *testing.T) {
	orig := activeStoresOverride
	activeStoresOverride = nil
	t.Cleanup(func() { activeStoresOverride = orig })
	origCK, origCT, origShop := cardKingdomURL, cardTraderToken, shopifyStores
	t.Cleanup(func() { cardKingdomURL, cardTraderToken, shopifyStores = origCK, origCT, origShop })
	cardKingdomURL, cardTraderToken, shopifyStores = "x", "tok", []shopifyStore{{Name: "Shop"}}
	if got := strings.Join(activeStores(), ","); got != "Shop,Card Kingdom,CardTrader" {
		t.Errorf("active: %s", got)
	}
	cardKingdomURL, cardTraderToken, shopifyStores = "", "", nil
	if got := activeStores(); len(got) != 0 {
		t.Errorf("none: %v", got)
	}
}

// Each reason a listing is left out, on its own, and the limits that still
// show: released today, exactly 2× market. Listings carry the contents value.
func TestOffersWithMarket_Filters(t *testing.T) {
	resetContents(t)
	contentsMu.Lock()
	contentsValue = map[int]float64{1: 2}
	contentsMu.Unlock()
	today := time.Now().UTC().Format(time.DateOnly)
	ten, zero := 10.0, 0.0
	products := []SearchResult{
		{MTGStocksID: 1, SetName: "Alpha", ProductType: "Booster Pack", ReleasedAt: "2010-01-01", MarketPrice: &ten},
		{MTGStocksID: 2, SetName: "Bravo", ProductType: "Booster Pack", ReleasedAt: "2010-01-01"},
		{MTGStocksID: 3, SetName: "Charlie", ProductType: "Booster Pack", ReleasedAt: "2010-01-01", MarketPrice: &zero},
		{MTGStocksID: 4, SetName: "Delta", ProductType: "Booster Pack", ReleasedAt: "2010-01-01", MarketPrice: &ten, NoSales: true},
		{MTGStocksID: 5, SetName: "Echo", ProductType: "Booster Pack", ReleasedAt: "2010-01-01", MarketPrice: &ten, PriceDoubt: "box"},
		{MTGStocksID: 6, SetName: "Foxtrot", ProductType: "Booster Pack", ReleasedAt: today, MarketPrice: &ten},
	}
	offer := func(url string, id int, title string, price float64) db.Offer {
		return db.Offer{Store: "S", URL: url, MTGStocksID: id, Title: title, Price: price, Available: true}
	}
	got := offersWithMarket([]db.Offer{
		offer("unknown product", 99, "Alpha Booster Pack", 5),
		offer("no market price", 2, "Bravo Booster Pack", 5),
		offer("zero market price", 3, "Charlie Booster Pack", 5),
		offer("no recent sales", 4, "Delta Booster Pack", 5),
		offer("doubtful price", 5, "Echo Booster Pack", 5),
		offer("title is another pack", 1, "Foxtrot Booster Pack", 5),
		offer("released today", 6, "Foxtrot Booster Pack", 9),
		offer("twice market", 1, "Alpha Booster Pack", 20),
		offer("over twice market", 1, "Alpha Booster Pack", 20.01),
		offer("with contents", 1, "Alpha Booster Pack", 6),
	}, products)
	shown := map[string]Deal{}
	for _, d := range got {
		shown[d.URL] = d
	}
	for _, url := range []string{"released today", "twice market", "with contents"} {
		if _, ok := shown[url]; !ok {
			t.Errorf("%s: should be shown", url)
		}
	}
	if len(shown) != 3 {
		t.Errorf("only those 3 should show, got %v", slices.Collect(maps.Keys(shown)))
	}
	if shown["with contents"].Contents != 2 || shown["released today"].Contents != 0 {
		t.Errorf("contents: %+v / %+v", shown["with contents"], shown["released today"])
	}
}

// A product with several deals keeps its cheapest.
func TestBestDeals_CheapestPerProduct(t *testing.T) {
	ten := 10.0
	products := []SearchResult{{MTGStocksID: 1, SetName: "Alpha", ProductType: "Booster Pack", ReleasedAt: "2010-01-01", MarketPrice: &ten}}
	var offers []db.Offer
	for _, p := range []float64{8, 6, 7, 6.5} {
		offers = append(offers, db.Offer{Store: "S", URL: fmt.Sprint(p), MTGStocksID: 1, Title: "Alpha Booster Pack", Price: p, Available: true})
	}
	if best := bestDeals(offers, products); best[1] == nil || best[1].Price != 6 {
		t.Errorf("want the $6 listing, got %+v", best[1])
	}
}

// Shopify variants: unmatched products, unpriced and $0 variants are skipped;
// a product with several variants links each one.
func TestShopifyOffers(t *testing.T) {
	c, _ := parseCatalog([]byte(fakeSetsJSON))
	idx := newPackIndex(c.products)
	var products []shopifyProduct
	if err := json.Unmarshal([]byte(`[
		{"title":"Playmat","handle":"mat","variants":[{"id":1,"price":"20","available":true}]},
		{"title":"Test Set Draft Booster Pack","handle":"free","variants":[{"id":2,"price":"0","available":true}]},
		{"title":"Test Set Draft Booster Pack","handle":"garbled","variants":[{"id":3,"price":"call us","available":true}]},
		{"title":"Another Set Booster Pack","handle":"ans","variants":[
			{"id":4,"title":"English","price":"2.50","available":true},
			{"id":5,"title":"Japanese","price":"3.50","available":false}]},
		{"title":"Test Set","handle":"tst","variants":[
			{"id":6,"title":"Booster Box","price":"90","available":true},
			{"id":7,"title":"Draft Booster Pack","price":"sold out","available":true},
			{"id":8,"title":"Draft Booster Pack","price":"4.25","available":true}]}
	]`), &products); err != nil {
		t.Fatal(err)
	}
	got := shopifyOffers(shopifyStore{Name: "S", Domain: "s.example"}, products, idx)
	// A variant that isn't a pack or has no price doesn't hide the product's
	// later variants.
	if len(got) != 3 || got[0].Price != 2.5 || !strings.HasSuffix(got[0].URL, "/products/ans?variant=4") ||
		got[1].Language != "ja" || got[1].Available || !strings.HasSuffix(got[2].URL, "/products/tst?variant=8") {
		t.Errorf("offers: %+v", got)
	}
}

// Pack index edges: Jumpstart is never a pack; a whitespace-only alternate
// name doesn't match everything; a short name two sets share is ambiguous;
// a title naming two sets is rejected.
func TestPackIndex_Edges(t *testing.T) {
	idx := newPackIndex([]SearchResult{
		{MTGStocksID: 1, SetName: "Jumpstart 2022", ProductType: "Booster Pack"},
		{MTGStocksID: 2, SetName: "Edition", ProductType: "Booster Pack"},
		{MTGStocksID: 3, SetName: "Foo: Bar", ProductType: "Booster Pack"},
		{MTGStocksID: 4, SetName: "Foo: Baz", ProductType: "Booster Pack"},
		{MTGStocksID: 5, SetName: "Bravo", ProductType: "Booster Pack"},
		{MTGStocksID: 6, SetName: "Alpha", ProductType: "Booster Pack"},
		{MTGStocksID: 7, SetName: "Solo: Subtitle", ProductType: "Booster Pack"},
	})
	for title, want := range map[string]int{
		"Jumpstart 2022 Booster Pack": 0,
		"Mystery Thing Booster Pack":  0,
		"Foo Booster Pack":            0, // two sets are "Foo: ..."
		"Foo: Baz Booster Pack":       4,
		"Solo Booster Pack":           7, // unique short name
		"Alpha Bravo Booster Pack":    0,
		"Edition Booster Pack":        2,
	} {
		p, ok := idx.match(title)
		if got := map[bool]int{true: p.MTGStocksID}[ok]; got != want {
			t.Errorf("%q: want %d, got %d", title, want, got)
		}
	}
}
