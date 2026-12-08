package handlers

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"

	"mtg-chaos-draft/db"
	"mtg-chaos-draft/testhelper"
)

// The real world, as of the history's last day: every tracked product's
// price history from this server (testdata/audit_history.json.gz, 565
// products, 2021-06 to 2026-11-19), the real MTGStocks catalog, Card
// Kingdom's real feed, and the records measured from that history by the
// real backtest. What the pages would show is built by the real handlers.
const auditToday = "2026-11-19"

// loadAuditHistory reads testdata/audit_history.json.gz: per product, its
// first day and each day's change in cents from the day before (null: no
// price that day). Changes, not prices, keep the file small.
func loadAuditHistory(t *testing.T) map[int][]db.PricePoint {
	t.Helper()
	f, err := os.Open("testdata/audit_history.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]struct {
		First string `json:"first"`
		D     []*int `json:"d"`
	}
	if err := json.NewDecoder(zr).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	out := map[int][]db.PricePoint{}
	for key, h := range raw {
		id, err := strconv.Atoi(key)
		if err != nil {
			t.Fatal(err)
		}
		first, cents := day(h.First), 0
		for i, d := range h.D {
			if d != nil {
				cents += *d
				out[id] = append(out[id], db.PricePoint{Day: first.AddDate(0, 0, i), Price: float64(cents) / 100})
			}
		}
	}
	return out
}

type auditWorld struct {
	h        *TrendsHandler
	trends   []map[string]any
	deals    []map[string]any
	products map[int]SearchResult
}

func loadAuditWorld(t *testing.T) *auditWorld {
	t.Helper()
	// ~17s to load: the mutation run (TEST_DB_ISOLATE, the whole suite per
	// mutant) skips it. It records what the pages say; the unit tests are
	// what kill mutants.
	if os.Getenv("TEST_DB_ISOLATE") != "" {
		t.Skip("audit: not run per mutant")
	}
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	restoreRules(t)
	testhelper.Truncate(t, pool, "backtest_runs", "collection_packs")

	for id, pts := range loadAuditHistory(t) {
		if err := db.StoreHistory(ctx, pool, id, pts); err != nil {
			t.Fatal(err)
		}
	}

	c, _ := loadRealCatalog(t)
	catalogMu.Lock()
	prevC, prevAt := currentCatalog, lastLiveAttempt
	currentCatalog, lastLiveAttempt = c, time.Now()
	catalogMu.Unlock()
	t.Cleanup(func() {
		catalogMu.Lock()
		currentCatalog, lastLiveAttempt = prevC, prevAt
		catalogMu.Unlock()
		setAgeBands(defaultAgeBands) // the backtest below installs measured ones
	})
	if _, err := RunBacktest(ctx, pool); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile("testdata/cardkingdom_sealed.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	zr2, _ := gzip.NewReader(bytes.NewReader(raw))
	body, _ := io.ReadAll(zr2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(body) }))
	t.Cleanup(srv.Close)
	orig := cardKingdomURL
	cardKingdomURL = srv.URL
	t.Cleanup(func() { cardKingdomURL = orig })
	offers, _, err := fetchCardKingdom(context.Background(), newPackIndex(c.sealed()))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.ReplaceStoreOffers(ctx, pool, cardKingdomName, offers); err != nil {
		t.Fatal(err)
	}

	h := NewTrendsHandler(pool)
	h.now = func() time.Time { return day(auditToday) }
	w := &auditWorld{h: h, products: map[int]SearchResult{}}
	for _, p := range c.sealed() {
		w.products[p.MTGStocksID] = p
	}
	get := func(handler http.HandlerFunc, url, key string) []map[string]any {
		rr := httptest.NewRecorder()
		handler(rr, httptest.NewRequest(http.MethodGet, url, nil))
		if rr.Code != 200 {
			t.Fatalf("%s: %d %s", url, rr.Code, rr.Body.String())
		}
		var resp map[string]json.RawMessage
		if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		var out []map[string]any
		if err := json.Unmarshal(resp[key], &out); err != nil {
			t.Fatalf("%s %s: %v", url, key, err)
		}
		return out
	}
	w.trends = get(h.List, "/api/trends?years=30", "products")
	w.deals = get(h.BestDeals, "/api/best-deals", "candidates")
	return w
}

// AUDIT_DUMP=dir writes what the pages get, for reading.
func TestAudit_Dump(t *testing.T) {
	dir := os.Getenv("AUDIT_DUMP")
	if dir == "" {
		t.Skip("set AUDIT_DUMP")
	}
	w := loadAuditWorld(t)
	for name, v := range map[string]any{"trends.json": w.trends, "deals.json": w.deals} {
		b, _ := json.MarshalIndent(v, "", " ")
		if err := os.WriteFile(dir+"/"+name, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// auditSample: products whose page data is recorded (audit_page.golden.json)
// and worded by the frontend's audit test: the oldest, the newest, a
// preorder, boxes and packs, Collector and regular, rare sellers and the
// Card Kingdom listings under market.
var auditSample = []int{
	937, 922, 495, 189, 580, 508, 896, 349, 235, 541, 2018, 2017, 5064, 7231,
	7196, 7199, 7757, 8894, 8919, 10961, 13047, 13300, 13905,
}

const auditGolden = "testdata/audit_page.golden.json"

// Checks on every product and every candidate, then the recorded sample:
// a change to what the pages say shows up as a diff to review.
func TestAudit_RealWorld(t *testing.T) {
	w := loadAuditWorld(t)
	today := day(auditToday)
	if len(w.trends) < 400 || len(w.deals) < 800 {
		t.Fatalf("%d rows, %d candidates", len(w.trends), len(w.deals))
	}
	num := func(m map[string]any, k string) float64 { f, _ := m[k].(float64); return f }
	for _, r := range w.trends {
		id := int(num(r, "mtgstocksId"))
		p := w.products[id]
		if p.NoSales {
			t.Errorf("trends %d %s %s: priced from asking prices only", id, p.SetName, p.ProductType)
		}
		l, _ := r["lifecycle"].(map[string]any)
		if l == nil {
			continue
		}
		m := int(num(l, "month"))
		_, band := l["ageBand"]
		if m >= ageBandFrom && l["ahead"] != nil && !band || m < ageBandFrom && band {
			t.Errorf("trends %d %s %s, month %d: outlook from a record not measured at this age: %v", id, p.SetName, p.ProductType, m, l)
		}
	}
	for _, c := range w.deals {
		id := int(num(c, "mtgstocksId"))
		p := w.products[id]
		name := p.SetName + " " + p.ProductType
		if p.NoSales || p.MarketPrice == nil || num(c, "market") != *p.MarketPrice {
			t.Errorf("deal %s: market %v, product %+v", name, c["market"], p)
		}
		if p.Box && (p.PacksPerBox == 0 || int(num(c, "packsPerBox")) != verifiedBoxes[id].Packs) {
			t.Errorf("deal %s: box without its verified pack count", name)
		}
		if p.ReleasedAt > auditToday {
			t.Errorf("deal %s: not released", name)
		}
		m := monthsSince(p.ReleasedAt, today)
		from, _ := c["expectedFrom"].(string)
		exp := num(c, "expected")
		switch from {
		case "":
			if exp != 0 {
				t.Errorf("deal %s: expected %v with no record", name, exp)
			}
		case FromAge:
			if m < ageBandFrom || c["ageBand"] == nil {
				t.Errorf("deal %s, month %d: age record", name, m)
			}
		case FromStage, FromSignal:
			// Young-set records: only under ageBandFrom months.
			if m >= ageBandFrom {
				t.Errorf("deal %s, month %d: %s record measured on younger sets", name, m, from)
			}
		}
		// Typical 3-month moves stay modest: a larger one is a bug.
		if exp < -0.15 || exp > 0.15 {
			t.Errorf("deal %s: expected 3-month move %v", name, exp)
		}
	}

	// The recorded sample: each product's trends row and its candidates.
	want := map[int]bool{}
	for _, id := range auditSample {
		want[id] = true
	}
	type entry struct {
		Row   map[string]any   `json:"row"`
		Deals []map[string]any `json:"deals"`
	}
	sample := map[int]*entry{}
	for _, r := range w.trends {
		if id := int(num(r, "mtgstocksId")); want[id] {
			if tr, ok := r["trend"].(map[string]any); ok { // kept from the trend: its signal and sales
				r["signal"], r["priceChanges"] = tr["signal"], tr["priceChanges"]
			}
			delete(r, "trend") // the spark line and raw history: too noisy to review
			for _, k := range []string{"stock", "watch", "alerts"} {
				delete(r, k)
			}
			if d, ok := r["deal"].(map[string]any); ok {
				delete(d, "seenAt") // when the test ran
			}
			sample[id] = &entry{Row: r}
		}
	}
	for _, c := range w.deals {
		if e := sample[int(num(c, "mtgstocksId"))]; e != nil {
			e.Deals = append(e.Deals, c)
		}
	}
	var out []*entry
	for _, id := range auditSample {
		if e := sample[id]; e != nil {
			out = append(out, e)
		} else {
			t.Errorf("sample product %d missing", id)
		}
	}
	got, _ := json.MarshalIndent(out, "", " ")
	got = append(got, '\n')
	if *updateGolden {
		if err := os.WriteFile(auditGolden, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	prev, err := os.ReadFile(auditGolden)
	if err != nil {
		t.Fatalf("%v (run with -update)", err)
	}
	if !bytes.Equal(prev, got) {
		t.Error("what the pages get changed: review with -update and git diff " + auditGolden)
	}
}
