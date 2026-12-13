package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"mtg-chaos-draft/db"
	"mtg-chaos-draft/testhelper"
)

// withTestCatalog serves a catalog with these prices for one test, without
// going to MTGStocks.
func withTestCatalog(t *testing.T, prices map[int]float64) {
	t.Helper()
	catalogMu.Lock()
	currentCatalog = &catalog{prices: prices, listingOnly: map[int]bool{}}
	lastLiveAttempt = time.Now()
	catalogMu.Unlock()
	t.Cleanup(resetProductsCache)
}

type funcTransport func(*http.Request) (int, string)

func (f funcTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	code, body := f(r)
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
}

// withMockClientFunc answers MTGStocks requests with f.
func withMockClientFunc(f func(*http.Request) (int, string), run func()) {
	orig := mtgstocksClient
	mtgstocksClient = &http.Client{Transport: funcTransport(f)}
	resetMTGStocksBackoff()
	defer func() { mtgstocksClient = orig; resetMTGStocksBackoff() }()
	run()
}

func TestPriceSource(t *testing.T) {
	cases := []struct {
		name     string
		id       int
		product  string
		language string
		want     int
	}{
		{"english pack", 8890, "Play Booster Pack", "en", 8890},
		{"verified japanese version", 8893, "Collector Booster Pack", "ja", 9376},
		{"no japanese version", 8890, "Play Booster Pack", "ja", 0},
		{"verified product, other language", 8893, "Collector Booster Pack", "de", 0},
		{"foreign product in its language", 478, "German Booster Pack", "de", 478},
		{"foreign product marked english", 478, "German Booster Pack", "en", 0},
		{"foreign product, third language", 11586, "Basic Booster Pack (Japanese)", "fr", 0},
	}
	for _, c := range cases {
		if got := priceSource(c.id, c.product, c.language); got != c.want {
			t.Errorf("%s: priceSource = %d, want %d", c.name, got, c.want)
		}
	}
}

// The verified foreign products exist in the real catalog, as the language
// they're listed for, in the same set as the English product.
func TestForeignPacks_MatchRealCatalog(t *testing.T) {
	_, sets := loadRealCatalog(t)
	type product struct{ name, set string }
	byID := map[int]product{}
	for _, s := range sets {
		for _, p := range s.Products {
			byID[p.ID] = product{p.Name, s.Abbreviation}
		}
	}
	for en, langs := range foreignPacks {
		english, ok := byID[en]
		if !ok || productLanguage(english.name) != "en" {
			t.Errorf("%d: not an English product in the catalog: %+v", en, english)
		}
		for lang, id := range langs {
			p, ok := byID[id]
			if !ok || productLanguage(p.name) != lang || p.set != english.set {
				t.Errorf("%d (%s): want a %s product of set %s, got %+v", id, lang, lang, english.set, p)
			}
		}
	}
}

func TestProductLanguage(t *testing.T) {
	cases := map[string]string{
		"Collector Booster Pack (Japanese)":                                                "ja",
		"Secret Lair Drop: Secret Lair x Star Trek: New Worlds - Traditional Foil Edition": "en",
		"German Booster Pack":                "de",
		"Hatsune Miku: Digital Sensation JP": "ja",
		"Play Booster Pack":                  "en",
	}
	for name, want := range cases {
		if got := productLanguage(name); got != want {
			t.Errorf("%q: %s, want %s", name, got, want)
		}
	}
}

func TestValidLanguage(t *testing.T) {
	for _, l := range []string{"en", "ja", "de", "zh"} {
		if !validLanguage(l) {
			t.Errorf("%s should be valid", l)
		}
	}
	for _, l := range []string{"", "other", "xx"} {
		if validLanguage(l) {
			t.Errorf("%q should not be valid", l)
		}
	}
}

func TestCatalogPrice(t *testing.T) {
	withTestCatalog(t, map[int]float64{9376: 85.65})
	if p := catalogPrice(9376); p == nil || *p != 85.65 {
		t.Errorf("catalogPrice(9376) = %v", p)
	}
	if p := catalogPrice(1); p != nil {
		t.Errorf("unpriced product: %v", *p)
	}
	if p := catalogPrice(0); p != nil {
		t.Errorf("product 0: %v", *p)
	}
}

func TestCatalogPrice_NoCatalog(t *testing.T) {
	resetProductsCache()
	t.Cleanup(resetProductsCache)
	withMockClient(500, "", func() {
		if p := catalogPrice(9376); p != nil {
			t.Errorf("no catalog: %v", *p)
		}
	})
}

func addLangPack(t *testing.T, id int, name, lang string, qty int, price *float64) *db.CollectionPack {
	t.Helper()
	p, err := db.InsertPack(context.Background(), testhelper.Pool(t), db.NewPack{
		MTGStocksID: id, Name: name, SetName: "Final Fantasy", SetCode: "FIN", ProductType: "Collector Booster",
		Language: lang, Quantity: qty, Weight: 1, MarketPrice: price, CardsPerPack: 15,
	})
	if err != nil {
		t.Fatalf("InsertPack: %v", err)
	}
	return p
}

func packByID(t *testing.T, id int) db.CollectionPack {
	t.Helper()
	packs, err := db.GetPacksByIDs(context.Background(), testhelper.Pool(t), []int{id})
	if err != nil || len(packs) != 1 {
		t.Fatalf("pack %d: %v %v", id, packs, err)
	}
	return packs[0]
}

func TestApplyCatalogPrices_ByLanguage(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	old := 160.0
	en := addLangPack(t, 8893, "Collector Booster Pack", "en", 2, &old)
	ja := addLangPack(t, 8893, "Collector Booster Pack", "ja", 1, nil)
	play := addLangPack(t, 8890, "Play Booster Pack", "ja", 1, &old) // wrongly priced before
	de := addLangPack(t, 8890, "Play Booster Pack", "de", 1, &old)   // no estimate for German
	gone := addLangPack(t, 1234, "Old Pack", "en", 1, &old)          // not in the catalog
	asking := addLangPack(t, 488, "Italian Booster Pack", "it", 1, &old)

	// Renaissance's Italian pack: a $95 average asking price, no sales.
	err := applyCatalogPrices(context.Background(), pool, map[int]float64{8893: 165.08, 9376: 85.65, 8890: 9.8, 488: 95}, map[int]bool{488: true})
	if err != nil {
		t.Fatal(err)
	}
	if p := packByID(t, en.ID); p.MarketPrice == nil || *p.MarketPrice != 165.08 || p.PriceEstimated {
		t.Errorf("English: %+v", p)
	}
	if p := packByID(t, ja.ID); p.MarketPrice == nil || *p.MarketPrice != 85.65 || p.PriceEstimated {
		t.Errorf("Japanese collector, from its own product: %+v", p)
	}
	// No Japanese play booster product: 80% of the English $9.80.
	if p := packByID(t, play.ID); p.MarketPrice == nil || *p.MarketPrice != 7.84 || !p.PriceEstimated {
		t.Errorf("Japanese play booster estimate: %+v", p)
	}
	if p := packByID(t, de.ID); p.MarketPrice != nil || p.PriceEstimated {
		t.Errorf("German has no estimate: %+v", p)
	}
	if p := packByID(t, asking.ID).MarketPrice; p != nil {
		t.Errorf("an asking price isn't a market price, got %v", *p)
	}
	if p := packByID(t, gone.ID).MarketPrice; p == nil || *p != old {
		t.Errorf("product missing from the catalog keeps its price: %v", p)
	}
}

func TestCollectionPrices_SkipsUnlinked(t *testing.T) {
	got := collectionPrices([]db.CollectionPack{{ID: 1, Name: "x", Language: "en"}}, map[int]float64{1: 2}, nil)
	if len(got) != 0 {
		t.Errorf("pack without an MTGStocks id: %v", got)
	}
}

func postCollection(t *testing.T, body any) (*httptest.ResponseRecorder, db.CollectionPack) {
	t.Helper()
	b, _ := json.Marshal(body)
	rr := httptest.NewRecorder()
	NewCollectionHandler(testhelper.Pool(t)).Add(rr, httptest.NewRequest(http.MethodPost, "/api/collection", bytes.NewReader(b)))
	var p db.CollectionPack
	_ = json.Unmarshal(rr.Body.Bytes(), &p)
	return rr, p
}

func TestCollectionAdd_Language(t *testing.T) {
	testhelper.Truncate(t, testhelper.Pool(t), "collection_packs")
	withTestCatalog(t, map[int]float64{8893: 165.08, 9376: 85.65, 478: 39.49})
	base := map[string]any{"mtgstocksId": 8893, "name": "Collector Booster Pack", "setName": "Final Fantasy",
		"setCode": "FIN", "productType": "Collector Booster", "quantity": 1, "marketPrice": 165.08}

	rr, en := postCollection(t, base)
	if rr.Code != http.StatusCreated || en.Language != "en" || en.MarketPrice == nil || *en.MarketPrice != 165.08 {
		t.Fatalf("English: %d %+v", rr.Code, en)
	}

	ja := map[string]any{"language": "ja"}
	for k, v := range base {
		ja[k] = v
	}
	rr, jp := postCollection(t, ja)
	if rr.Code != http.StatusCreated || jp.Language != "ja" || jp.ID == en.ID {
		t.Fatalf("Japanese should be its own row: %d %+v", rr.Code, jp)
	}
	if jp.MarketPrice == nil || *jp.MarketPrice != 85.65 {
		t.Errorf("Japanese price comes from the Japanese product, got %v", jp.MarketPrice)
	}

	// No Japanese Play Booster product: unpriced, not the English price.
	rr, play := postCollection(t, map[string]any{"mtgstocksId": 8890, "name": "Play Booster Pack", "setName": "Final Fantasy",
		"setCode": "FIN", "productType": "Play Booster", "marketPrice": 9.8, "language": "ja"})
	if rr.Code != http.StatusCreated || play.MarketPrice != nil {
		t.Errorf("Japanese play booster: %d %+v", rr.Code, play)
	}

	// A foreign product is in its own language without being told.
	rr, de := postCollection(t, map[string]any{"mtgstocksId": 478, "name": "German Booster Pack", "setName": "Renaissance",
		"productType": "German Booster Pack", "marketPrice": 39.49})
	if rr.Code != http.StatusCreated || de.Language != "de" || de.MarketPrice == nil || *de.MarketPrice != 39.49 {
		t.Errorf("German product: %d %+v", rr.Code, de)
	}

	bad := map[string]any{"language": "xx"}
	for k, v := range base {
		bad[k] = v
	}
	if rr, _ := postCollection(t, bad); rr.Code != http.StatusBadRequest {
		t.Errorf("unknown language: %d", rr.Code)
	}
}

func TestCollectionAdd_Gift(t *testing.T) {
	testhelper.Truncate(t, testhelper.Pool(t), "collection_packs")
	withTestCatalog(t, map[int]float64{}) // nothing priced: a pack sent without a price has none
	rr, _ := postCollection(t, map[string]any{"mtgstocksId": 8890, "name": "Play Booster Pack", "setName": "Final Fantasy",
		"productType": "Play Booster", "quantity": 3, "marketPrice": 9.8, "gift": true, "purchasedOn": "2026-12-01"})
	if rr.Code != http.StatusCreated {
		t.Fatalf("gift: %d %s", rr.Code, rr.Body)
	}
	list, _ := db.ListPurchases(context.Background(), testhelper.Pool(t))
	if len(list) != 1 || list[0].Kind != db.KindGift || list[0].TotalPrice < 29.39 || list[0].TotalPrice > 29.41 || list[0].Fees != 0 {
		t.Errorf("gift valued at market × 3: %+v", list)
	}

	// A typed value wins over the market.
	rr, _ = postCollection(t, map[string]any{"mtgstocksId": 8891, "name": "Play Booster Display", "setName": "Final Fantasy",
		"productType": "Play Booster", "quantity": 1, "gift": true, "paidTotal": 200})
	if rr.Code != http.StatusCreated {
		t.Fatalf("gift with value: %d %s", rr.Code, rr.Body)
	}

	cases := map[string]map[string]any{
		"no market, no value": {"mtgstocksId": 8892, "name": "X", "setName": "S", "productType": "Play Booster", "gift": true},
		"gift with fees":      {"mtgstocksId": 8892, "name": "X", "setName": "S", "productType": "Play Booster", "gift": true, "paidTotal": 5, "fees": 1},
		"bad date":            {"mtgstocksId": 8892, "name": "X", "setName": "S", "productType": "Play Booster", "purchasedOn": "nope"},
	}
	for name, body := range cases {
		if rr, _ := postCollection(t, body); rr.Code != http.StatusBadRequest {
			t.Errorf("%s: want 400, got %d", name, rr.Code)
		}
	}
}

func setLanguage(t *testing.T, id string, body any) (*httptest.ResponseRecorder, db.CollectionPack) {
	t.Helper()
	var b []byte
	if s, ok := body.(string); ok {
		b = []byte(s)
	} else {
		b, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/collection/"+id+"/language", bytes.NewReader(b))
	req.SetPathValue("id", id)
	rr := httptest.NewRecorder()
	NewCollectionHandler(testhelper.Pool(t)).SetLanguage(rr, req)
	var p db.CollectionPack
	_ = json.Unmarshal(rr.Body.Bytes(), &p)
	return rr, p
}

func TestSetLanguage_MovesPartOfTheStock(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	withTestCatalog(t, map[int]float64{8893: 165.08, 9376: 85.65})
	price := 165.08
	en := addLangPack(t, 8893, "Collector Booster Pack", "en", 6, &price)
	ctx := context.Background()
	if _, err := db.LogPurchase(ctx, pool, en.ID, db.NewPurchase{Quantity: 6, TotalPrice: 900, PurchasedOn: "2026-11-01"}, false); err != nil {
		t.Fatal(err)
	}

	rr, ja := setLanguage(t, strconv.Itoa(en.ID), map[string]any{"language": "ja", "quantity": 2})
	if rr.Code != http.StatusOK || ja.ID == en.ID || ja.Language != "ja" || ja.Quantity != 2 {
		t.Fatalf("move 2: %d %+v", rr.Code, ja)
	}
	if ja.MarketPrice == nil || *ja.MarketPrice != 85.65 {
		t.Errorf("Japanese row priced from the Japanese product: %v", ja.MarketPrice)
	}
	if got := packByID(t, en.ID); got.Quantity != 4 || got.Language != "en" {
		t.Errorf("English row: %+v", got)
	}
	// Purchases stay with the English row when only part of the stock moves.
	if list, _ := db.ListPurchases(ctx, pool); len(list) != 1 || list[0].PackID != en.ID {
		t.Errorf("purchases: %+v", list)
	}

	// Moving more joins the Japanese row.
	rr, again := setLanguage(t, strconv.Itoa(en.ID), map[string]any{"language": "ja", "quantity": 1})
	if rr.Code != http.StatusOK || again.ID != ja.ID || again.Quantity != 3 {
		t.Errorf("merge into the Japanese row: %d %+v", rr.Code, again)
	}

	if rr, _ := setLanguage(t, strconv.Itoa(en.ID), map[string]any{"language": "ja", "quantity": 9}); rr.Code != http.StatusConflict {
		t.Errorf("more than in stock: %d", rr.Code)
	}
}

func TestSetLanguage_WholeRowTakesItsHistory(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	withTestCatalog(t, map[int]float64{8890: 9.8})
	price := 9.8
	ctx := context.Background()

	// A row with no other row in the language is relabelled in place.
	en := addLangPack(t, 8890, "Play Booster Pack", "en", 3, &price)
	if _, err := db.LogPurchase(ctx, pool, en.ID, db.NewPurchase{Quantity: 3, TotalPrice: 30}, false); err != nil {
		t.Fatal(err)
	}
	rr, ja := setLanguage(t, strconv.Itoa(en.ID), map[string]any{"language": "ja"})
	if rr.Code != http.StatusOK || ja.ID != en.ID || ja.Language != "ja" || ja.Quantity != 3 ||
		ja.MarketPrice == nil || *ja.MarketPrice != 7.84 || !ja.PriceEstimated {
		t.Fatalf("relabel, estimated at 80%% of $9.80: %d %+v", rr.Code, ja)
	}

	// A row joining one already in that language brings its purchases and sales.
	other := addLangPack(t, 8890, "Play Booster Pack", "en", 2, &price)
	if _, err := db.LogPurchase(ctx, pool, other.ID, db.NewPurchase{Quantity: 2, TotalPrice: 18}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := db.RecordSale(ctx, pool, other.ID, db.Sale{Quantity: 1, Proceeds: 12}); err != nil {
		t.Fatal(err)
	}
	rr, merged := setLanguage(t, strconv.Itoa(other.ID), map[string]any{"language": "ja"})
	if rr.Code != http.StatusOK || merged.ID != ja.ID || merged.Quantity != 4 {
		t.Fatalf("merge: %d %+v", rr.Code, merged)
	}
	if packs, _ := db.GetPacksByIDs(ctx, pool, []int{other.ID}); len(packs) != 0 {
		t.Errorf("merged row should be gone: %+v", packs)
	}
	list, _ := db.ListPurchases(ctx, pool)
	sales, _ := db.ListDisposals(ctx, pool)
	if len(list) != 2 || list[0].PackID != ja.ID || list[1].PackID != ja.ID || len(sales) != 1 || sales[0].PackID != ja.ID {
		t.Errorf("history should follow: %+v %+v", list, sales)
	}

	// Same language: nothing changes.
	if rr, same := setLanguage(t, strconv.Itoa(ja.ID), map[string]any{"language": "ja"}); rr.Code != http.StatusOK || same.Quantity != 4 {
		t.Errorf("same language: %d %+v", rr.Code, same)
	}
}

func TestSetLanguage_BadRequests(t *testing.T) {
	testhelper.Truncate(t, testhelper.Pool(t), "collection_packs")
	cases := map[string]struct {
		id   string
		body any
		want int
	}{
		"bad id":        {"x", map[string]any{"language": "ja"}, http.StatusBadRequest},
		"bad json":      {"1", "{", http.StatusBadRequest},
		"bad language":  {"1", map[string]any{"language": "klingon"}, http.StatusBadRequest},
		"zero quantity": {"1", map[string]any{"language": "ja", "quantity": 0}, http.StatusBadRequest},
		"not found":     {"999999", map[string]any{"language": "ja"}, http.StatusNotFound},
	}
	for name, c := range cases {
		if rr, _ := setLanguage(t, c.id, c.body); rr.Code != c.want {
			t.Errorf("%s: want %d, got %d", name, c.want, rr.Code)
		}
	}
}

func TestRefreshPrice_ForeignPackWithoutVerifiedPrice(t *testing.T) {
	testhelper.Truncate(t, testhelper.Pool(t), "collection_packs")
	old := 9.8
	ja := addLangPack(t, 8890, "Play Booster Pack", "ja", 1, &old)
	de := addLangPack(t, 8890, "Play Booster Pack", "de", 1, &old)
	var asked []string
	withMockClientFunc(func(r *http.Request) (int, string) {
		asked = append(asked, r.URL.Path)
		return 200, `{"latestPrice":{"market":9.8}}`
	}, func() {
		// Japanese: an estimate from the English product's price.
		rr, pack := callRefreshPrice(t, strconv.Itoa(ja.ID))
		if rr.Code != http.StatusOK || pack.MarketPrice == nil || *pack.MarketPrice != 7.84 || !pack.PriceEstimated {
			t.Errorf("Japanese estimate: %d %+v", rr.Code, pack)
		}
		if p := packByID(t, ja.ID); p.MarketPrice == nil || *p.MarketPrice != 7.84 || !p.PriceEstimated {
			t.Errorf("stored estimate: %+v", p)
		}
		// German: no estimate, so the English price is cleared, unasked.
		rr, pack = callRefreshPrice(t, strconv.Itoa(de.ID))
		if rr.Code != http.StatusOK || pack.MarketPrice != nil || pack.PriceEstimated {
			t.Errorf("German loses the English price: %d %+v", rr.Code, pack)
		}
	})
	if len(asked) != 1 || asked[0] != "/sealed/8890" {
		t.Errorf("only the Japanese estimate asks MTGStocks: %v", asked)
	}
}

func TestRefreshPrice_ForeignPackUsesItsProduct(t *testing.T) {
	testhelper.Truncate(t, testhelper.Pool(t), "collection_packs")
	ja := addLangPack(t, 8893, "Collector Booster Pack", "ja", 1, nil)
	var asked string
	withMockClientFunc(func(r *http.Request) (int, string) {
		asked = r.URL.Path
		return 200, `{"latestPrice":{"market":85.65}}`
	}, func() {
		rr, pack := callRefreshPrice(t, strconv.Itoa(ja.ID))
		if rr.Code != http.StatusOK || pack.MarketPrice == nil || *pack.MarketPrice != 85.65 {
			t.Errorf("Japanese collector pack: %d %+v", rr.Code, pack)
		}
	})
	if asked != "/sealed/9376" {
		t.Errorf("should price the Japanese product, asked %q", asked)
	}
}

func TestLinkPrice_ForeignPackEstimatedOrUnpriced(t *testing.T) {
	testhelper.Truncate(t, testhelper.Pool(t), "collection_packs")
	ja := addLangPack(t, 8890, "Play Booster Pack", "ja", 1, nil)
	de := addLangPack(t, 8890, "Play Booster Pack", "de", 1, nil)
	link := func(id int) db.CollectionPack {
		rr := callLinkPrice(t, strconv.Itoa(id), `{"mtgstocksId": 8890}`)
		var p db.CollectionPack
		_ = json.Unmarshal(rr.Body.Bytes(), &p)
		if rr.Code != http.StatusOK {
			t.Errorf("link %d: %d", id, rr.Code)
		}
		return p
	}
	withMockClient(200, `{"latestPrice":{"market":9.8}}`, func() {
		if p := link(ja.ID); p.MarketPrice == nil || *p.MarketPrice != 7.84 || !p.PriceEstimated {
			t.Errorf("Japanese estimate: %+v", p)
		}
		if p := link(de.ID); p.MarketPrice != nil || p.PriceEstimated {
			t.Errorf("German stays unpriced: %+v", p)
		}
	})
	// MTGStocks can't tell: a re-link to the same product keeps its estimate.
	withMockClient(500, `oops`, func() {
		if p := link(ja.ID); p.MarketPrice == nil || *p.MarketPrice != 7.84 || !p.PriceEstimated {
			t.Errorf("kept estimate: %+v", p)
		}
	})
	if rr := callLinkPrice(t, "999999", `{"mtgstocksId": 8890}`); rr.Code != http.StatusNotFound {
		t.Errorf("unknown pack: %d", rr.Code)
	}
}

func TestStockIndex_SkipsOtherLanguages(t *testing.T) {
	idx := newStockIndex([]db.CollectionPack{
		{Name: "Collector Booster Pack", SetCode: "FIN", SetName: "Final Fantasy", ProductType: "Collector Booster", Quantity: 2, Language: "en"},
		{Name: "Collector Booster Pack", SetCode: "FIN", SetName: "Final Fantasy", ProductType: "Collector Booster", Quantity: 5, Language: "ja"},
	})
	if n := idx.of(SearchResult{SetCode: "FIN", SetName: "Final Fantasy", ProductType: "Collector Booster"}); n != 2 {
		t.Errorf("stock of the English product: want 2, got %d", n)
	}
}

func TestPackLanguages(t *testing.T) {
	if got := packLanguages("Collector Booster Pack"); got != nil {
		t.Errorf("an English product's packs can be in any language: %v", got)
	}
	if got := packLanguages("German Booster Pack"); len(got) != 1 || got[0] != "de" {
		t.Errorf("a German product's packs are German: %v", got)
	}
	if !languageAllowed("Collector Booster Pack", "ja") || languageAllowed("German Booster Pack", "fr") || !languageAllowed("German Booster Pack", "de") {
		t.Error("languageAllowed")
	}
}

// Renaissance had no English printing: its German, French and Italian packs
// are products of their own, so a German row can't be marked French.
func TestForeignProduct_OnlyItsOwnLanguage(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	withTestCatalog(t, map[int]float64{478: 39.49, 8893: 165.08})
	ren := map[string]any{"mtgstocksId": 478, "name": "German Booster Pack", "setName": "Renaissance", "productType": "German Booster Pack"}
	withLang := func(lang string) map[string]any {
		m := map[string]any{"language": lang}
		for k, v := range ren {
			m[k] = v
		}
		return m
	}
	if rr, _ := postCollection(t, withLang("fr")); rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "only in German") {
		t.Errorf("French Renaissance from the German product: %d %s", rr.Code, rr.Body)
	}
	rr, de := postCollection(t, withLang("de"))
	if rr.Code != http.StatusCreated || de.Language != "de" {
		t.Fatalf("German: %d %+v", rr.Code, de)
	}
	// No price sent: the catalog's.
	if de.MarketPrice == nil || *de.MarketPrice != 39.49 {
		t.Errorf("price from the catalog: %v", de.MarketPrice)
	}
	if rr, _ := setLanguage(t, strconv.Itoa(de.ID), map[string]any{"language": "en"}); rr.Code != http.StatusBadRequest {
		t.Errorf("move German Renaissance to English: %d", rr.Code)
	}
	price := 165.08
	addLangPack(t, 8893, "Collector Booster Pack", "en", 1, &price)

	rr = httptest.NewRecorder()
	NewCollectionHandler(pool).List(rr, httptest.NewRequest(http.MethodGet, "/api/collection", nil))
	var listed []listedPack
	if err := json.Unmarshal(rr.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	langs := map[int][]string{}
	for _, p := range listed {
		langs[*p.MTGStocksID] = p.Languages
	}
	if len(langs[478]) != 1 || langs[478][0] != "de" || langs[8893] != nil {
		t.Errorf("listed languages: %v", langs)
	}
}

func TestCollectionAdd_ReturnsAllowedLanguages(t *testing.T) {
	testhelper.Truncate(t, testhelper.Pool(t), "collection_packs")
	withTestCatalog(t, map[int]float64{478: 39.49})
	rr := httptest.NewRecorder()
	b, _ := json.Marshal(map[string]any{"mtgstocksId": 478, "name": "German Booster Pack", "setName": "Renaissance", "productType": "German Booster Pack"})
	NewCollectionHandler(testhelper.Pool(t)).Add(rr, httptest.NewRequest(http.MethodPost, "/api/collection", bytes.NewReader(b)))
	var got struct {
		Languages []string `json:"languages"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || fmt.Sprint(got.Languages) != "[de]" {
		t.Errorf("languages: %v %s", err, rr.Body)
	}
}

func TestPackPrice(t *testing.T) {
	prices := map[int]*float64{8890: fp(9.8), 8893: fp(165.08), 9376: fp(85.65)}
	lookup := func(id int) (*float64, bool) { p, ok := prices[id]; return p, ok }
	cases := []struct {
		name, product, lang string
		id                  int
		want                *float64
		estimated, known    bool
	}{
		{"English", "Play Booster Pack", "en", 8890, fp(9.8), false, true},
		{"own Japanese product", "Collector Booster Pack", "ja", 8893, fp(85.65), false, true},
		{"Japanese estimate", "Play Booster Pack", "ja", 8890, fp(7.84), true, true},
		{"Spanish estimate", "Play Booster Pack", "es", 8890, fp(9.8), true, true},
		{"French estimate", "Play Booster Pack", "fr", 8890, fp(9.8), true, true},
		{"no German estimate", "Play Booster Pack", "de", 8890, nil, false, true},
		// A foreign product's packs are only in its language: no estimate
		// from a price that isn't English.
		{"foreign product", "German Booster Pack", "ja", 478, nil, false, true},
		{"English price unknown", "Play Booster Pack", "ja", 1, nil, false, false},
	}
	for _, c := range cases {
		got, known := packPrice(c.id, c.product, c.lang, lookup)
		if known != c.known || got.Estimated != c.estimated || (got.Price == nil) != (c.want == nil) ||
			(c.want != nil && *got.Price != *c.want) {
			t.Errorf("%s: %+v known=%v", c.name, got, known)
		}
	}
}

func TestCollectionAdd_EstimatesForeignPack(t *testing.T) {
	testhelper.Truncate(t, testhelper.Pool(t), "collection_packs")
	withTestCatalog(t, map[int]float64{8890: 9.8})
	rr, p := postCollection(t, map[string]any{"mtgstocksId": 8890, "name": "Play Booster Pack", "setName": "Final Fantasy",
		"setCode": "FIN", "productType": "Play Booster", "language": "es", "marketPrice": 50})
	if rr.Code != http.StatusCreated || p.MarketPrice == nil || *p.MarketPrice != 9.8 || !p.PriceEstimated {
		t.Errorf("Spanish pack, estimated from the English price (not the one sent): %d %+v", rr.Code, p)
	}
	rr, p = postCollection(t, map[string]any{"mtgstocksId": 8890, "name": "Play Booster Pack", "setName": "Final Fantasy",
		"setCode": "FIN", "productType": "Play Booster", "marketPrice": 9.5})
	if rr.Code != http.StatusCreated || p.MarketPrice == nil || *p.MarketPrice != 9.5 || p.PriceEstimated {
		t.Errorf("English pack keeps the price sent: %d %+v", rr.Code, p)
	}
}

func fp(v float64) *float64 { return &v }
