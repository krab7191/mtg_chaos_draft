package handlers

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"mtg-chaos-draft/db"
	"mtg-chaos-draft/testhelper"
)

func day(s string) time.Time {
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return d
}

// series builds daily points from a start day and one price per day.
func series(start string, prices ...float64) []db.PricePoint {
	d := day(start)
	out := make([]db.PricePoint, len(prices))
	for i, p := range prices {
		out[i] = db.PricePoint{Day: d.AddDate(0, 0, i), Price: p}
	}
	return out
}

// repeat returns n copies of p.
func repeat(p float64, n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = p
	}
	return out
}

// loadRealHistory reads a real MTGStocks /prices response from testdata.
func loadRealHistory(t *testing.T, file string) []db.PricePoint {
	t.Helper()
	f, err := os.Open("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(zr)
	var points []db.PricePoint
	withMockClient(200, string(raw), func() {
		points, err = fetchHistory(1)
	})
	if err != nil {
		t.Fatal(err)
	}
	return points
}

// ── summarize / signals ──────────────────────────────────────

func TestSummarize_RealWildsOfEldraineSetBooster(t *testing.T) {
	points := loadRealHistory(t, "history_5382_woe_set_booster.json.gz")
	released := day("2023-09-08")
	tr := summarize(points, &released, day("2026-11-17"), defaultFloorRules["regular"])

	// Real history: bottomed around $4.60 a couple of weeks after release
	// (one day at $4.58 on 2023-09-22; the week's median low is $4.65 on
	// 2023-09-25), now ~$16.70.
	if tr.Low != 4.65 || !tr.LowDay.Equal(day("2023-09-25")) {
		t.Errorf("low: %v on %v", tr.Low, tr.LowDay)
	}
	if tr.Current != 16.7 || tr.AboveLow < 2.5 {
		t.Errorf("current %v, above low %v", tr.Current, tr.AboveLow)
	}
	if tr.Signal == SignalFloor || tr.Signal == SignalFalling {
		t.Errorf("a set far above its low isn't a floor: %s", tr.Signal)
	}
	if len(tr.Spark) < 100 || tr.Spark[len(tr.Spark)-1] != 16.7 {
		t.Errorf("spark: %d points, last %v", len(tr.Spark), tr.Spark[len(tr.Spark)-1])
	}
	// Preorder prices (from May 2023) don't count toward the low.
	if tr.SparkStart.Before(released) {
		t.Errorf("spark starts before release: %v", tr.SparkStart)
	}
}

func TestSummarize_RealRealityFracturePlayBooster(t *testing.T) {
	points := loadRealHistory(t, "history_12545_rfa_play_booster.json.gz")
	released := day("2026-10-02")
	tr := summarize(points, &released, day("2026-11-17"), defaultFloorRules["regular"])
	if tr.Signal != SignalNew && tr.Signal != SignalFalling && tr.Signal != SignalFloor {
		t.Errorf("a six-week-old set at its low: got %s", tr.Signal)
	}
	if tr.AboveLow != 0 {
		t.Errorf("at its low today, got %v above", tr.AboveLow)
	}
}

func TestSignals(t *testing.T) {
	rel := day("2025-01-01")
	today := day("2026-01-01")
	hype := repeat(10, 20)
	slide := []float64{9.5, 9, 8.5, 8, 7.5, 7, 6.8, 6.6, 6.4, 6.2, 6.1, 6.0}
	wiggle := []float64{6.0, 6.1, 5.95, 6.05, 6.1, 5.98, 6.02, 6.08, 5.97, 6.03}

	cases := []struct {
		name   string
		prices []float64
		rel    *time.Time
		today  time.Time
		want   Signal
	}{
		{"preorder", repeat(10, 30), ptrTime(day("2026-02-01")), today, SignalPreorder},
		{"new set", repeat(10, 30), ptrTime(day("2025-12-15")), today, SignalNew},
		{"fell, then flat near the low", append(append(append(hype, slide...), repeat(6.0, 300)...), wiggle...), &rel, today, SignalFloor},
		{"still falling", append(append(hype, repeat(8, 300)...), slide...), &rel, today, SignalFalling},
		// Same shape as a floor, but only ~100 days after release: too early
		// (the backtest found lows a median ~6 months after release).
		{"too young for a floor", append(append(hype, slide...), repeat(6.0, 70)...), ptrTime(today.AddDate(0, 0, -100)), today, SignalStable},
		{"rising after a low", append(append(hype, repeat(6, 300)...), 6.5, 7, 7.5, 8), &rel, today, SignalRising},
		{"flat but never dropped much", append(hype, repeat(9.5, 320)...), &rel, today, SignalStable},
		{"no release date", repeat(5, 40), nil, today, SignalStable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			start := tc.today.AddDate(0, 0, -len(tc.prices)).Format("2006-01-02")
			tr := summarize(series(start, tc.prices...), tc.rel, tc.today, defaultFloorRules["regular"])
			if tr.Signal != tc.want {
				t.Errorf("want %s, got %s (drop %.2f, band %v, above low %.2f, change30 %v)",
					tc.want, tr.Signal, tr.DropFromRelease, deref(tr.Band), tr.AboveLow, deref(tr.Change30))
			}
		})
	}
}

func ptrTime(t time.Time) *time.Time { return &t }

func deref(f *float64) float64 {
	if f == nil {
		return -1
	}
	return *f
}

func TestSummarize_Edges(t *testing.T) {
	if summarize(nil, nil, day("2026-01-01"), defaultFloorRules["regular"]) != nil {
		t.Error("no history should give no trend")
	}
	// Short history: no 30-day change or band yet.
	tr := summarize(series("2025-12-25", 5, 5.1), nil, day("2026-01-01"), defaultFloorRules["regular"])
	if tr.Change30 != nil || tr.Band != nil {
		t.Errorf("short history: change %v band %v", tr.Change30, tr.Band)
	}
	// History that starts after release still finds a low and release price
	// (7-day medians: 7, 6.5, 7; the first week's median is 7).
	rel := day("2020-01-01")
	tr = summarize(series("2025-06-01", 7, 6, 8), &rel, day("2026-01-01"), defaultFloorRules["regular"])
	if !tr.LastDay.Equal(day("2025-06-03")) {
		t.Errorf("last price day: %v", tr.LastDay)
	}
	if tr.Low != 6.5 || tr.ReleasePrice != 7 || !tr.ReleasePriceDay.Equal(day("2025-06-01")) {
		t.Errorf("late history: low %v release %v from %v", tr.Low, tr.ReleasePrice, tr.ReleasePriceDay)
	}
	// Preorder prices before release don't count: the release price starts on release day.
	rel = day("2025-06-02")
	if tr = summarize(series("2025-06-01", 9, 7, 8), &rel, day("2026-01-01"), defaultFloorRules["regular"]); !tr.ReleasePriceDay.Equal(rel) {
		t.Errorf("from release: %v", tr.ReleasePriceDay)
	}
}

// The usual price is the median of exactly [last-194d, last-14d), and needs
// dipMinPoints prices there. With price = day number the medians say which
// days were counted.
func TestUsualPrice_Window(t *testing.T) {
	days := make([]float64, 200)
	for i := range days {
		days[i] = float64(i)
	}
	usual, week, ok := usualPrice(series("2025-01-01", days...))
	if !ok || usual != 94.5 || week != 196 { // days 5..184; days 193..199
		t.Errorf("usual %v week %v ok %v", usual, week, ok)
	}
	if _, _, ok := usualPrice(nil); ok {
		t.Error("no history: not ok")
	}
	// Exactly dipMinPoints prices in the span is enough; one fewer isn't.
	span := func(n int) []db.PricePoint {
		pts := series("2025-01-01", repeat(10, n)...)
		return append(pts, db.PricePoint{Day: pts[len(pts)-1].Day.AddDate(0, 0, dipUsualGap+1), Price: 9})
	}
	if _, _, ok := usualPrice(span(dipMinPoints)); !ok {
		t.Error("exactly dipMinPoints prices: want ok")
	}
	if _, _, ok := usualPrice(span(dipMinPoints - 1)); ok {
		t.Error("one short of dipMinPoints: want not ok")
	}
}

// Dips are judged from dipMinAge days after release, not before.
func TestSummarize_DipAge(t *testing.T) {
	today := day("2026-01-01")
	pts := series("2025-06-01", append(repeat(10, 200), repeat(8, 15)...)...)
	for _, tc := range []struct {
		age  int
		want bool
	}{{dipMinAge, true}, {dipMinAge - 1, false}} {
		rel := today.AddDate(0, 0, -tc.age)
		tr := summarize(pts, &rel, today, defaultFloorRules["regular"])
		if (tr.Usual != nil) != tc.want {
			t.Errorf("%d days old: usual %v, want judged %v", tc.age, tr.Usual, tc.want)
		}
	}
	rel := today.AddDate(0, 0, -dipMinAge)
	if tr := summarize(pts, &rel, today, defaultFloorRules["regular"]); tr.Usual == nil || *tr.Usual != 10 || !tr.Dip {
		t.Errorf("$8 against a usual $10 is a dip: %+v", tr)
	}
}

// Sparkline: weekly prices rounded to cents, ending with the last price; a
// zero price never yields an infinite change.
func TestSummarize_SparkAndChanges(t *testing.T) {
	tr := summarize(series("2025-12-01", 4.567, 1, 1, 1, 1, 1, 1, 5.555, 1, 7), nil, day("2026-01-01"), defaultFloorRules["regular"])
	if !slices.Equal(tr.Spark, []float64{4.57, 5.56, 7}) {
		t.Errorf("spark: %v", tr.Spark)
	}
	tr = summarize(series("2025-12-01", 3, 3, 3, 3, 3, 3, 3, 3), nil, day("2026-01-01"), defaultFloorRules["regular"])
	if !slices.Equal(tr.Spark, []float64{3, 3}) {
		t.Errorf("spark ending on a weekly step: %v", tr.Spark)
	}
	// One odd day doesn't move the changes: they compare 7-day medians.
	pts := series("2024-12-01", repeat(5, 401)...) // through 2026-01-05
	pts[len(pts)-31].Price = 0                     // 30 days before the last
	pts[len(pts)-366].Price = 0                    // a year before the last
	tr = summarize(pts, nil, day("2026-01-05"), defaultFloorRules["regular"])
	if tr.Change30 == nil || *tr.Change30 != 0 || tr.Change365 == nil || *tr.Change365 != 0 {
		t.Errorf("one $0 day moved the changes: %v %v", deref(tr.Change30), deref(tr.Change365))
	}
	// A whole week at $0 can't be compared with.
	for i := 1; i <= 7; i++ {
		pts[len(pts)-30-i].Price = 0
		pts[len(pts)-365-i].Price = 0
	}
	tr = summarize(pts, nil, day("2026-01-05"), defaultFloorRules["regular"])
	if tr.Change30 != nil || tr.Change365 != nil {
		t.Errorf("a $0 week can't be compared with: %v %v", deref(tr.Change30), deref(tr.Change365))
	}
}

// newLow needs 21 prices across newLowMinDays; weekly prices are enough.
// (Lows are 7-price medians, so the last four prices drop.)
func TestNewLow_MinimumHistory(t *testing.T) {
	weekly := func(n int) []db.PricePoint {
		var pts []db.PricePoint
		for i := range n {
			price := 10.0
			if i >= n-4 {
				price = 5
			}
			pts = append(pts, db.PricePoint{Day: day("2025-01-01").AddDate(0, 0, 7*i), Price: price})
		}
		return pts
	}
	if low, prev := newLow(weekly(21)); !low || prev != 10 {
		t.Errorf("21 weekly prices, last one halved: %v %v", low, prev)
	}
	if low, _ := newLow(weekly(20)); low {
		t.Error("20 prices: too few")
	}
}

// A price alert fires at its price and under it, not a cent over.
func TestAlertsFor_PriceAlert(t *testing.T) {
	at := 99.5
	for current, want := range map[float64]bool{99.49: true, 99.5: true, 99.51: false} {
		alerts := alertsFor(&Trend{Current: current}, &db.Watch{PriceAlert: &at}, 0, "Play Booster")
		if slices.Contains(alerts, AlertDrop) != want {
			t.Errorf("$%.2f with an alert at $99.50: %v", current, alerts)
		}
	}
}

// Alerts set as a drop from the release price become that price in dollars.
func TestAlertPrice(t *testing.T) {
	drop, at := 0.3, 50.0
	tr := &Trend{ReleasePrice: 145.63}
	if p := alertPrice(&db.Watch{DropAlert: &drop}, tr); p == nil || *p != 101.94 {
		t.Errorf("30%% under $145.63: %v", p)
	}
	if p := alertPrice(&db.Watch{PriceAlert: &at, DropAlert: &drop}, tr); p == nil || *p != 50 {
		t.Errorf("a dollar price wins: %v", p)
	}
	if p := alertPrice(&db.Watch{}, tr); p != nil {
		t.Errorf("no alert set: %v", *p)
	}
	if p := alertPrice(&db.Watch{DropAlert: &drop}, nil); p != nil {
		t.Errorf("no history to convert with: %v", *p)
	}
}

// A price that touched its low a few weeks ago and came back up isn't a
// floor now: Lorwyn Eclipsed's Play box read "possible floor" at $108 with
// its low of $101.82 two months back (2026-12-26).
func TestFloor_MustBeAtTheLowNow(t *testing.T) {
	rel := day("2026-01-23")
	at := func(now float64) Signal {
		prices := append(append(append(repeat(145, 60), repeat(120, 160)...), repeat(102, 20)...), repeat(now, 40)...)
		pts := series("2026-01-23", prices...)
		return summarize(pts, &rel, pts[len(pts)-1].Day, defaultFloorRules["regular"]).Signal
	}
	if s := at(107); s == SignalFloor {
		t.Error("5% over the low read as a floor")
	}
	if s := at(103); s != SignalFloor {
		t.Errorf("1%% over the low: %s", s)
	}
	for kind, r := range defaultFloorRules {
		if r.Near > floorMaxNear {
			t.Errorf("%s default allows %v over the low", kind, r.Near)
		}
	}
	for _, r := range btGrid {
		if r.Near > floorMaxNear {
			t.Fatalf("the backtest could propose %v over the low", r.Near)
		}
	}
}

// years must be 1–30; anything else is the default 2.
func TestTrendsList_YearsRange(t *testing.T) {
	trendsDB(t)
	const sets = `[
	  {"name": "Recent", "abbreviation": "REC", "date": "2023-06-01", "products": [{"id": 1, "name": "Draft Booster Pack", "type": "draft_booster", "latestPrice": {"average": 4, "market": 4}}]},
	  {"name": "Old", "abbreviation": "OLD", "date": "2000-01-01", "products": [{"id": 2, "name": "Draft Booster Pack", "type": "draft_booster", "latestPrice": {"average": 4, "market": 4}}]}
	]`
	count := func(q string) int {
		rr := httptest.NewRecorder()
		withMockClient(200, sets, func() {
			newTestTrendsHandler(t).List(rr, httptest.NewRequest(http.MethodGet, "/api/trends?years="+q, nil))
		})
		var resp trendsResponse
		_ = json.NewDecoder(rr.Body).Decode(&resp)
		return len(resp.Products)
	}
	if n := count("30"); n != 2 {
		t.Errorf("30 years: %d", n)
	}
	for _, q := range []string{"0", "31", "-1"} {
		if n := count(q); n != 1 {
			t.Errorf("years=%s should be the default 2 (1 product), got %d", q, n)
		}
	}
}

func TestAlertsFor(t *testing.T) {
	proveAll(t)
	at := 70.0
	floor := &Trend{Signal: SignalFloor, Current: 65}
	if got := alertsFor(floor, &db.Watch{PriceAlert: &at}, 0, "Play Booster"); strings.Join(got, ",") != "floor,drop" {
		t.Errorf("both: %v", got)
	}
	if got := alertsFor(&Trend{Signal: SignalFalling, Current: 90}, &db.Watch{PriceAlert: &at}, 0, "Play Booster"); len(got) != 0 {
		t.Errorf("none: %v", got)
	}
	if got := alertsFor(floor, nil, 0, "Play Booster"); len(got) != 0 {
		t.Errorf("unwatched: %v", got)
	}
	if got := alertsFor(nil, &db.Watch{}, 0, "Play Booster"); len(got) != 0 {
		t.Errorf("no trend: %v", got)
	}
	// 20+ packs in the collection mute the alerts; 19 don't.
	if got := alertsFor(floor, &db.Watch{PriceAlert: &at}, 19, "Play Booster"); len(got) != 2 {
		t.Errorf("19 in stock: %v", got)
	}
	if got := alertsFor(floor, &db.Watch{PriceAlert: &at}, 20, "Play Booster"); len(got) != 0 {
		t.Errorf("20 in stock should mute: %v", got)
	}
}

// ── fetching and backfill ────────────────────────────────────

func TestFetchHistory(t *testing.T) {
	withMockClient(200, `{"market":[[1767225600000,5.5],[1767312000000,0]],"average":[[1767225600000,9]]}`, func() {
		p, err := fetchHistory(1)
		if err != nil || len(p) != 1 || p[0].Price != 5.5 || !p[0].Day.Equal(day("2026-01-01")) {
			t.Errorf("market series: %+v %v", p, err)
		}
	})
	withMockClient(200, `{"market":[],"average":[[1767225600000,9]]}`, func() {
		p, _ := fetchHistory(1)
		if len(p) != 1 || p[0].Price != 9 {
			t.Errorf("falls back to average: %+v", p)
		}
	})
	withMockClient(404, ``, func() {
		if p, err := fetchHistory(1); err != nil || p != nil {
			t.Errorf("404 means no history: %v %v", p, err)
		}
	})
	withMockClient(500, ``, func() {
		if _, err := fetchHistory(1); err == nil {
			t.Error("500 should fail")
		}
	})
	withMockClient(200, `nope`, func() {
		if _, err := fetchHistory(1); err == nil {
			t.Error("bad JSON should fail")
		}
	})
	withErrClient(func() {
		if _, err := fetchHistory(1); err == nil {
			t.Error("network error should fail")
		}
	})
}

// fakeMTGStocks serves the catalog and a history for every product.
// fakeMTGStocks serves the catalog, price histories and product pages
// (TCGplayer links); noLinks makes the product pages fail.
type fakeMTGStocks struct {
	history string
	noLinks bool
}

func (f fakeMTGStocks) RoundTrip(r *http.Request) (*http.Response, error) {
	body, status := fakeSetsJSON, 200
	switch {
	case strings.HasSuffix(r.URL.Path, "/prices"):
		body = f.history
	case strings.HasPrefix(r.URL.Path, "/sealed/"): // one product (its TCGplayer link)
		body = `{"id":1,"tcgUrl":"https://www.tcgplayer.com/product/5/pack"}`
		if f.noLinks {
			status = http.StatusInternalServerError
		}
	}
	return (&stubTransport{statusCode: status, body: body}).RoundTrip(r)
}

func trendsDB(t *testing.T) context.Context {
	t.Helper()
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "price_history", "price_history_backfill", "price_watches", "store_offers", "store_offer_history", "product_links")
	resetTCGLinks(t)
	resetProductsCache()
	t.Cleanup(resetProductsCache)
	return context.Background()
}

func TestBackfillPriceHistory(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	orig := backfillDelay
	backfillDelay = time.Millisecond
	t.Cleanup(func() { backfillDelay = orig })

	// Pack 1 is already done: skipped, and the rest still fetched.
	_ = db.StoreHistory(ctx, pool, 1, series("2025-01-01", 4))
	withTransport(fakeMTGStocks{history: `{"market":[[1767225600000,5.5]]}`}, func() {
		n, err := BackfillPriceHistory(ctx, pool)
		if err != nil || n != 2 {
			t.Fatalf("first run: %d %v", n, err)
		}
		// Everything is done now: a second run fetches nothing.
		if n, err := BackfillPriceHistory(ctx, pool); err != nil || n != 0 {
			t.Errorf("second run: %d %v", n, err)
		}
	})
	hist, _ := db.PriceHistory(ctx, pool, []int{1, 2, 4}, time.Time{})
	if len(hist) != 3 {
		t.Errorf("want history for 3 products, got %v", hist)
	}
}

// Histories done but TCGplayer links failing: the run reports the failure.
func TestBackfillPriceHistory_LinkFailureIsReported(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	orig := backfillDelay
	backfillDelay = 0
	t.Cleanup(func() { backfillDelay = orig })
	withTransport(fakeMTGStocks{history: `{"market":[[1767225600000,5.5]]}`, noLinks: true}, func() {
		if n, err := BackfillPriceHistory(ctx, pool); n != 3 || err == nil {
			t.Errorf("want 3 histories and the link error, got %d %v", n, err)
		}
	})
}

func TestBackfillPriceHistory_StopsWhenMTGStocksFails(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	withMockClient(200, fakeSetsJSON, func() {
		if _, err := getCatalog(); err != nil {
			t.Fatal(err)
		}
	})
	withMockClient(403, "", func() {
		n, err := BackfillPriceHistory(ctx, pool)
		if err == nil || n != 0 {
			t.Errorf("want an error and nothing done, got %d %v", n, err)
		}
	})
	if done, _ := db.BackfilledIDs(ctx, pool); len(done) != 0 {
		t.Errorf("nothing should be marked done: %v", done)
	}
}

func TestBackfillPriceHistory_Cancelled(t *testing.T) {
	trendsDB(t)
	pool := testhelper.Pool(t)
	orig := backfillDelay
	backfillDelay = time.Hour
	t.Cleanup(func() { backfillDelay = orig })
	ctx, cancel := context.WithCancel(context.Background())
	withTransport(fakeMTGStocks{history: `{"market":[[1767225600000,5.5]]}`}, func() {
		go func() { time.Sleep(50 * time.Millisecond); cancel() }()
		n, err := BackfillPriceHistory(ctx, pool)
		if err == nil || n != 1 {
			t.Errorf("want 1 done then cancelled, got %d %v", n, err)
		}
	})
}

func TestBackfillPriceHistory_NoCatalog(t *testing.T) {
	trendsDB(t)
	withMockClient(403, "", func() {
		if _, err := BackfillPriceHistory(context.Background(), testhelper.Pool(t)); err == nil {
			t.Error("want an error without a catalog")
		}
	})
}

func TestRecordDailyPrices(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	c, _ := parseCatalog([]byte(fakeSetsJSON))
	c.fetchedAt, c.source = day("2026-11-18").Add(15*time.Hour), "upload"
	recordDailyPrices(ctx, pool, c) // uploaded snapshots aren't today's prices
	if hist, _ := db.PriceHistory(ctx, pool, []int{1, 2, 4}, time.Time{}); len(hist) != 0 {
		t.Errorf("an uploaded catalog recorded prices: %+v", hist)
	}
	c.source = "live"
	recordDailyPrices(ctx, pool, c)
	recordDailyPrices(ctx, closedPool(t), c) // a failure is only logged

	hist, _ := db.PriceHistory(ctx, pool, []int{1, 2, 4}, time.Time{})
	if len(hist) != 3 || !hist[1][0].Day.Equal(day("2026-11-18")) {
		t.Errorf("recorded: %+v", hist)
	}
}

// ── API ──────────────────────────────────────────────────────

func newTestTrendsHandler(t *testing.T) *TrendsHandler {
	h := NewTrendsHandler(testhelper.Pool(t))
	h.now = func() time.Time { return day("2024-01-01") }
	return h
}

func TestTrendsList(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	// fakeSetsJSON: Test Set (2023-01-01) ids 1, 2; Another Set (2022-06-01) id 4.
	_ = db.StoreHistory(ctx, pool, 1, series("2023-01-01", append(repeat(10, 20), repeat(6, 300)...)...))
	at := 7.0
	_ = db.SetWatch(ctx, pool, db.Watch{MTGStocksID: 1})
	// Set before alerts were dollar prices: 30% under the $10 release price.
	if _, err := pool.Exec(ctx, `UPDATE price_watches SET drop_alert = 0.3 WHERE mtgstocks_id = 1`); err != nil {
		t.Fatal(err)
	}
	testhelper.Truncate(t, pool, "collection_packs")
	if _, err := db.AddPack(ctx, pool, 999, "x", "Test Set", "TST", "Draft Booster", 3, 1, nil, 15); err != nil {
		t.Fatal(err)
	}

	h := newTestTrendsHandler(t)
	get := func(url string) trendsResponse {
		rr := httptest.NewRecorder()
		withMockClient(200, fakeSetsJSON, func() { h.List(rr, httptest.NewRequest(http.MethodGet, url, nil)) })
		if rr.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", url, rr.Code, rr.Body)
		}
		var resp trendsResponse
		if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
			t.Fatal(err)
		}
		return resp
	}

	resp := get("/api/trends?years=1") // only Test Set is within a year
	if len(resp.Products) != 2 || resp.Tracked != 3 || resp.Backfilled != 1 {
		t.Fatalf("products %d tracked %d backfilled %d", len(resp.Products), resp.Tracked, resp.Backfilled)
	}
	var watched *trendRow
	for i := range resp.Products {
		if resp.Products[i].MTGStocksID == 1 {
			watched = &resp.Products[i]
		}
	}
	if watched == nil || watched.Trend == nil || watched.Watch == nil || !slices.Contains(watched.Alerts, AlertDrop) ||
		watched.Watch.PriceAlert == nil || *watched.Watch.PriceAlert != at {
		t.Fatalf("watched row: %+v", watched)
	}
	if resp.Thresholds.FloorRules["collector"] != ruleFor("Collector Booster") || resp.Thresholds.FloorRules["regular"] != ruleFor("Play Booster") {
		t.Error("both floor rules should be reported")
	}

	if watched.Stock != 3 {
		t.Errorf("stock of the watched pack: want 3, got %d", watched.Stock)
	}
	all := get("/api/trends?years=junk")
	if len(all.Products) != 3 {
		t.Errorf("default 2 years should include both sets, got %d", len(all.Products))
	} else if all.Products[0].ReleasedAt != "2023-01-01" || all.Products[2].ReleasedAt != "2022-06-01" {
		t.Errorf("newest first: %s … %s", all.Products[0].ReleasedAt, all.Products[2].ReleasedAt)
	}
	// 30 years is the most allowed; more falls back to the default 2.
	if n := len(get("/api/trends?years=30").Products); n != 3 {
		t.Errorf("30 years: %d products", n)
	}
	if n := len(get("/api/trends?years=31").Products); n != 3 {
		t.Errorf("31 years (default): %d products", n)
	}

	// A watched product older than the window still shows (it alerts the
	// phone too), with its full history: release price from release day.
	_ = db.StoreHistory(ctx, pool, 4, series("2022-06-01", append(repeat(10, 20), repeat(6, 500)...)...))
	_ = db.SetWatch(ctx, pool, db.Watch{MTGStocksID: 4, PriceAlert: &at})
	resp = get("/api/trends?years=1")
	var old *trendRow
	for i := range resp.Products {
		if resp.Products[i].MTGStocksID == 4 {
			old = &resp.Products[i]
		}
	}
	if len(resp.Products) != 3 || old == nil || old.Trend == nil || old.Trend.ReleasePrice != 10 || len(old.Alerts) == 0 {
		t.Fatalf("old watched row: %d products, %+v", len(resp.Products), old)
	}
}

// MTGStocks lists some sets with no date. Ones missingReleaseDates doesn't
// cover can't be placed in the year window, so they always show rather than
// never.
func TestTrendsList_UndatedSetShows(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	const sets = `[
	  {"name": "Old Set", "abbreviation": "OLD", "date": "2010-01-01", "products": [
	    {"id": 50, "name": "Old Draft Booster Pack", "type": "draft_booster", "latestPrice": {"average": 4, "market": 4}}
	  ]},
	  {"name": "Undated Set", "abbreviation": "UND", "products": [
	    {"id": 13300, "name": "Booster Pack", "type": "booster", "latestPrice": {"average": 30, "market": 27.92}},
	    {"id": 13301, "name": "Booster Display", "type": "boosterbox", "latestPrice": {"average": 512.45, "market": 468.63}}
	  ]}
	]`
	_ = db.StoreHistory(ctx, pool, 13300, series("2023-10-01", repeat(28, 90)...))

	rr := httptest.NewRecorder()
	withMockClient(200, sets, func() {
		newTestTrendsHandler(t).List(rr, httptest.NewRequest(http.MethodGet, "/api/trends?years=1", nil))
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("%d %s", rr.Code, rr.Body)
	}
	var resp trendsResponse
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	got := map[int]trendRow{}
	for _, r := range resp.Products {
		got[r.MTGStocksID] = r
	}
	pack, ok := got[13300]
	if !ok || got[13301].MTGStocksID == 0 || len(got) != 2 {
		t.Fatalf("want the undated pack and box only (old dated set is outside the window), got %v", slices.Collect(maps.Keys(got)))
	}
	if pack.Trend == nil || pack.Trend.Current != 28 || pack.Trend.Released != nil {
		t.Errorf("undated pack should still get a trend from its history, without a release date: %+v", pack.Trend)
	}
}

func TestTrendsList_Errors(t *testing.T) {
	trendsDB(t)
	h := newTestTrendsHandler(t)
	rr := httptest.NewRecorder()
	withMockClient(403, "", func() { h.List(rr, httptest.NewRequest(http.MethodGet, "/api/trends", nil)) })
	if rr.Code != http.StatusBadGateway {
		t.Errorf("no catalog: want 502, got %d", rr.Code)
	}
}

func TestTrendsHistoryAndWatch(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	_ = db.StoreHistory(ctx, pool, 7, series("2026-01-01", 5, 6))
	h := newTestTrendsHandler(t)

	call := func(fn http.HandlerFunc, id, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body))
		req.SetPathValue("mtgstocksId", id)
		rr := httptest.NewRecorder()
		fn(rr, req)
		return rr
	}

	if rr := call(h.History, "7", ""); rr.Code != 200 || !strings.Contains(rr.Body.String(), `"price":6`) {
		t.Errorf("history: %d %s", rr.Code, rr.Body)
	}
	if rr := call(h.History, "8", ""); rr.Body.String() != "[]\n" {
		t.Errorf("empty history: %s", rr.Body)
	}
	if rr := call(h.History, "x", ""); rr.Code != 400 {
		t.Errorf("bad id: %d", rr.Code)
	}

	for body, want := range map[string]int{
		`{"watch":true,"priceAlert":99.5}`:       204,
		`{"watch":true}`:                         204,
		`{"watch":false}`:                        204,
		`{"watch":true,"priceAlert":-5}`:         400,
		`{"watch":true,"priceAlert":0}`:          400,
		`{"watch":true,"priceAlert":0.009}`:      400,
		`{"watch":true,"priceAlert":0.01}`:       204,
		`{"watch":true,"priceAlert":1000000}`:    204,
		`{"watch":true,"priceAlert":1000000.01}`: 400,
		`nope`:                                   400,
	} {
		if rr := call(h.SetWatch, "7", body); rr.Code != want {
			t.Errorf("%s: want %d, got %d", body, want, rr.Code)
		}
	}
	if rr := call(h.SetWatch, "x", `{}`); rr.Code != 400 {
		t.Errorf("bad id: %d", rr.Code)
	}

	closed := &TrendsHandler{pool: closedPool(t), now: time.Now}
	if rr := call(closed.History, "7", ""); rr.Code != 500 {
		t.Errorf("history db down: %d", rr.Code)
	}
	if rr := call(closed.SetWatch, "7", `{"watch":true}`); rr.Code != 500 {
		t.Errorf("watch db down: %d", rr.Code)
	}
	withMockClient(200, fakeSetsJSON, func() {
		rr := httptest.NewRecorder()
		closed.List(rr, httptest.NewRequest(http.MethodGet, "/api/trends", nil))
		if rr.Code != 500 {
			t.Errorf("list db down: %d", rr.Code)
		}
	})
}

func TestTrendsSetWatchMany(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	h := newTestTrendsHandler(t)
	put := func(hh *TrendsHandler, body string) int {
		rr := httptest.NewRecorder()
		hh.SetWatchMany(rr, httptest.NewRequest(http.MethodPut, "/api/trends/watch", strings.NewReader(body)))
		return rr.Code
	}
	if code := put(h, `{"ids":[1,2],"watch":true}`); code != 204 {
		t.Fatalf("watch: %d", code)
	}
	if w, _ := db.ListWatches(ctx, pool); len(w) != 2 {
		t.Errorf("watched: %v", w)
	}
	if code := put(h, `{"ids":[1],"watch":false}`); code != 204 {
		t.Fatalf("unwatch: %d", code)
	}
	if w, _ := db.ListWatches(ctx, pool); len(w) != 1 {
		t.Errorf("after unwatch: %v", w)
	}
	ids := func(n int) string {
		b, _ := json.Marshal(map[string]any{"ids": slices.Collect(func(yield func(int) bool) {
			for i := range n {
				if !yield(i + 1000) {
					return
				}
			}
		}), "watch": true})
		return string(b)
	}
	if code := put(h, ids(2000)); code != 204 {
		t.Errorf("2000 ids (the most): %d", code)
	}
	for _, bad := range []string{`nope`, `{"ids":[],"watch":true}`, ids(2001)} {
		if code := put(h, bad); code != 400 {
			t.Errorf("%s: want 400, got %d", bad, code)
		}
	}
	if code := put(&TrendsHandler{pool: closedPool(t), now: time.Now}, `{"ids":[1],"watch":true}`); code != 500 {
		t.Errorf("db down: %d", code)
	}
}

func TestPackKindAndStock(t *testing.T) {
	for in, want := range map[string]string{
		"Play Booster Box": "play booster", "Play Booster": "play booster", "Sleeved Play Booster": "play booster",
		"Booster Box": "booster", "Booster Pack": "booster", "Collector Booster Box": "collector booster",
	} {
		if got := packKind(in); got != want {
			t.Errorf("%q: want %q, got %q", in, want, got)
		}
	}
	idx := newStockIndex([]db.CollectionPack{
		{SetName: "Bloomburrow", SetCode: "BLB", ProductType: "Play Booster", Quantity: 7},
		{SetName: "Bloomburrow", SetCode: "BLB", ProductType: "Sleeved Play Booster", Quantity: 1},
		{SetName: "Old Set", ProductType: "Booster Pack", Quantity: 4},
		{SetName: "Old Set", ProductType: "Booster Pack", Quantity: 2}, // e.g. another language
	})
	cases := []struct {
		p    SearchResult
		want int
	}{
		{SearchResult{SetName: "Bloomburrow", SetCode: "BLB", ProductType: "Play Booster Box"}, 8},
		{SearchResult{SetName: "Bloomburrow", SetCode: "blb", ProductType: "Play Booster"}, 8},
		{SearchResult{SetName: "Bloomburrow", SetCode: "BLB", ProductType: "Collector Booster Box"}, 0},
		{SearchResult{SetName: "Old Set", SetCode: "OLD", ProductType: "Booster Box"}, 6},               // matched by name
		{SearchResult{SetName: "Bloomburrow (Retail)", SetCode: "BLB", ProductType: "Play Booster"}, 8}, // by code
	}
	for _, tc := range cases {
		if got := idx.of(tc.p); got != tc.want {
			t.Errorf("%s %s: want %d, got %d", tc.p.SetName, tc.p.ProductType, tc.want, got)
		}
	}
}

func TestFloorRulesDifferForCollectorProducts(t *testing.T) {
	if ruleKind("Collector Booster Box") != "collector" || ruleKind("Collector Booster") != "collector" || ruleKind("Play Booster Box") != "regular" {
		t.Fatal("rule kinds")
	}
	// Released 200 days ago, slipped only ~5% from release, then steady near
	// a recent low for weeks: typical for a Collector box.
	today := day("2026-01-01")
	rel := today.AddDate(0, 0, -200)
	prices := append(append(repeat(100, 30), repeat(96, 140)...), repeat(95, 30)...)
	pts := series(rel.Format("2006-01-02"), prices...)
	if s := summarize(pts, &rel, today, defaultFloorRules["collector"]).Signal; s != SignalFloor {
		t.Errorf("collector rule: want floor, got %s", s)
	}
	if s := summarize(pts, &rel, today, defaultFloorRules["regular"]).Signal; s == SignalFloor {
		t.Errorf("regular rule needs a 10%% drop: got %s", s)
	}
}

func TestFloorNeedsARecentLow(t *testing.T) {
	// Fell to $6 early, recovered to $6.10 and sat there: the low (day 40) was
	// months ago, so this isn't a floor any more, it's a recovery.
	today := day("2026-01-01")
	rel := today.AddDate(0, 0, -300)
	prices := append(append(append(repeat(10, 20), repeat(8, 20)...), repeat(6, 10)...), repeat(6.1, 250)...)
	pts := series(rel.Format("2006-01-02"), prices...)
	stale := summarize(pts, &rel, today, defaultFloorRules["collector"])
	if stale.Signal == SignalFloor {
		t.Error("a low from months ago shouldn't read as a floor")
	}
	noRecency := defaultFloorRules["collector"]
	noRecency.Recent = 0
	if summarize(pts, &rel, today, noRecency).Signal != SignalFloor {
		t.Error("without the recency check it would (wrongly) be a floor")
	}
}

func TestLoadFloorRules_ReplacesOutdatedSeededDefaults(t *testing.T) {
	restoreRules(t)
	ctx := context.Background()
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "floor_rules")
	if _, err := pool.Exec(ctx, `TRUNCATE floor_rules`); err != nil {
		t.Fatal(err)
	}
	old := FloorRule{MinAge: 150, Drop: 0.10, Window: 14, Band: 0.12, Near: 0.10}
	raw, _ := json.Marshal(old)
	// An old seeded default is replaced; an approved rule is kept.
	_ = db.SetActiveRule(ctx, pool, "regular", raw, seededMarker)
	approved := FloorRule{MinAge: 120, Drop: 0.2, Window: 28, Band: 0.06, Near: 0.03, Recent: 30}
	rawApproved, _ := json.Marshal(approved)
	_ = db.SetActiveRule(ctx, pool, "collector", rawApproved, json.RawMessage(`{"proposed":{"hit5":0.3}}`))

	if err := LoadFloorRules(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if ruleFor("Play Booster") != defaultFloorRules["regular"] {
		t.Errorf("outdated default kept: %+v", ruleFor("Play Booster"))
	}
	if ruleFor("Collector Booster") != approved {
		t.Errorf("approved rule replaced: %+v", ruleFor("Collector Booster"))
	}
	active, _ := db.RulesByStatus(ctx, pool, "active")
	if len(active) != 2 {
		t.Errorf("active rows: %+v", active)
	}
}

// A rule approved before floors had to be at the low is replaced too.
func TestLoadFloorRules_ReplacesRulesAllowingPricesOffTheLow(t *testing.T) {
	restoreRules(t)
	ctx := context.Background()
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "floor_rules")
	raw, _ := json.Marshal(FloorRule{MinAge: 120, Drop: 0.2, Window: 28, Band: 0.06, Near: 0.05, Recent: 30})
	_ = db.SetActiveRule(ctx, pool, "regular", raw, json.RawMessage(`{"proposed":{"hit5":0.3}}`))
	if err := LoadFloorRules(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if ruleFor("Play Booster") != defaultFloorRules["regular"] {
		t.Errorf("a rule allowing 5%% over the low was kept: %+v", ruleFor("Play Booster"))
	}
}

// Older code seeded the defaults without any metrics; those are defaults
// too, so newer defaults replace them (this kept stale floors alive).
func TestLoadFloorRules_ReplacesDefaultsSeededWithoutMetrics(t *testing.T) {
	restoreRules(t)
	ctx := context.Background()
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "floor_rules")
	old := FloorRule{MinAge: 150, Drop: 0, Window: 14, Band: 0.08, Near: 0.20}
	raw, _ := json.Marshal(old)
	_ = db.SetActiveRule(ctx, pool, "collector", raw, nil)
	_ = db.SetActiveRule(ctx, pool, "regular", raw, json.RawMessage(`null`))
	if err := LoadFloorRules(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if ruleFor("Collector Booster") != defaultFloorRules["collector"] || ruleFor("Play Booster") != defaultFloorRules["regular"] {
		t.Errorf("old defaults kept: %+v / %+v", ruleFor("Collector Booster"), ruleFor("Play Booster"))
	}
	active, _ := db.RulesByStatus(ctx, pool, "active")
	if len(active) != 2 {
		t.Errorf("active rows: %+v", active)
	}
}

func TestNewLow(t *testing.T) {
	proveAll(t)
	rel := day("2025-01-01")
	today := day("2026-01-01")
	// Settled around $6 for months, then broke clearly lower in the last week.
	broke := append(append(repeat(10, 20), repeat(6, 200)...), repeat(5.5, 10)...)
	tr := summarize(series("2025-01-01", broke...), &rel, today, defaultFloorRules["regular"])
	if !tr.NewLow || math.Abs(tr.PrevLow-6) > 1e-9 {
		t.Errorf("break below $6: newLow=%v prev=%v", tr.NewLow, tr.PrevLow)
	}
	if got := alertsFor(tr, &db.Watch{}, 0, "Play Booster"); !slices.Contains(got, AlertNewLow) {
		t.Errorf("alerts: %v", got)
	}
	// One cheap sale isn't a new low: the weekly average barely moves.
	blip := append(append(repeat(10, 20), repeat(6, 205)...), 5.0, 6, 6, 6, 6)
	if summarize(series("2025-01-01", blip...), &rel, today, defaultFloorRules["regular"]).NewLow {
		t.Error("a one-day dip shouldn't count")
	}
	// The post-release slide isn't a "new low" every day: too little history.
	slide := []float64{10, 9.8, 9.6, 9.4, 9.2, 9, 8.8, 8.6, 8.4, 8.2, 8, 7.8, 7.6, 7.4, 7.2, 7, 6.8, 6.6, 6.4, 6.2, 6, 5.8, 5.6}
	if summarize(series("2025-01-01", slide...), &rel, today, defaultFloorRules["regular"]).NewLow {
		t.Error("the release slide shouldn't count")
	}
	// Flat: no new low.
	if summarize(series("2025-01-01", repeat(6, 200)...), &rel, today, defaultFloorRules["regular"]).NewLow {
		t.Error("flat isn't a new low")
	}
}

func TestDipBelowUsual(t *testing.T) {
	proveAll(t)
	rel := day("2020-01-01")
	// Steady at $10 for years, then the last week at $8: 20% under usual.
	prices := append(repeat(10, 1000), repeat(8, 10)...)
	pts := series("2020-01-01", prices...)
	today := pts[len(pts)-1].Day
	tr := summarize(pts, &rel, today, defaultFloorRules["regular"])
	if !tr.Dip || tr.Usual == nil || *tr.Usual != 10 || math.Abs(*tr.VsUsual+0.2) > 1e-9 {
		t.Fatalf("dip: %v usual %v vs %v", tr.Dip, tr.Usual, tr.VsUsual)
	}
	if got := alertsFor(tr, &db.Watch{}, 0, "Play Booster"); !slices.Contains(got, AlertDip) {
		t.Errorf("alerts: %v", got)
	}
	// 10% under: noted, not a dip.
	small := summarize(series("2020-01-01", append(repeat(10, 1000), repeat(9, 10)...)...), &rel, today, defaultFloorRules["regular"])
	if small.Dip || small.VsUsual == nil || math.Abs(*small.VsUsual+0.1) > 1e-9 {
		t.Errorf("10%% under: dip %v vs %v", small.Dip, small.VsUsual)
	}
	// A pack under two years old: no usual price (new sets use the floor signals).
	young := day("2025-06-01")
	if y := summarize(pts, &young, today, defaultFloorRules["regular"]); y.Usual != nil || y.Dip {
		t.Errorf("young pack: %+v", y)
	}
	// Too little history in the usual window.
	if _, _, ok := usualPrice(series("2020-01-01", repeat(10, 40)...)); ok {
		t.Error("40 days of history shouldn't give a usual price")
	}
	if _, _, ok := usualPrice(nil); ok {
		t.Error("no history")
	}
	if m := median([]float64{3, 1, 2, 10}); m != 2.5 {
		t.Errorf("median: %v", m)
	}
	// Message wording.
	p := SearchResult{SetName: "Dragon's Maze", ProductType: "Booster Pack"}
	title, body := alertMessage(watchedAlert{product: p, trend: tr}, AlertDip)
	if title != "Below usual: Dragon's Maze Booster Pack" || body != "$8.00, 20% under its usual $10.00 (6-month median)." {
		t.Errorf("message: %q / %q", title, body)
	}
	if line := alertLine(watchedAlert{product: p, trend: tr}, AlertDip); line != "▽ Dragon's Maze Booster Pack: $8.00, 20% under its usual $10.00" {
		t.Errorf("line: %q", line)
	}
}

func TestCheapest(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	// fakeSetsJSON packs: 4 Another Set Draft $3.00 (2022-06-01), 1 Test Set Draft $4.50, 2 Test Set Collector $8.00 (2023-01-01).
	_ = db.StoreHistory(ctx, pool, 4, series("2022-06-01", append(repeat(3.5, 600), repeat(2.8, 10)...)...))
	_ = db.SetWatch(ctx, pool, db.Watch{MTGStocksID: 4})
	h := NewTrendsHandler(pool)
	h.now = func() time.Time { return day("2024-06-01") }
	get := func(url string) (int, []trendRow) {
		rr := httptest.NewRecorder()
		withMockClient(200, fakeSetsJSON, func() { h.Cheapest(rr, httptest.NewRequest(http.MethodGet, url, nil)) })
		var resp struct{ Products []trendRow }
		_ = json.NewDecoder(rr.Body).Decode(&resp)
		return rr.Code, resp.Products
	}
	code, rows := get("/api/cheapest/trends")
	if code != 200 || len(rows) != 3 || rows[0].MTGStocksID != 4 || rows[2].MTGStocksID != 2 {
		t.Fatalf("all: %d %+v", code, rows)
	}
	if rows[0].Trend == nil || rows[0].Watch == nil {
		t.Fatalf("cheapest row should carry its trend and watch: %+v", rows[0])
	}
	if code, rows = get("/api/cheapest/trends?before=2023-01-01"); code != 200 || len(rows) != 1 || rows[0].MTGStocksID != 4 {
		t.Errorf("before 2023: %d %+v", code, rows)
	}
	if code, _ = get("/api/cheapest/trends?before=junk"); code != http.StatusBadRequest {
		t.Errorf("bad date: %d", code)
	}
	rr := httptest.NewRecorder()
	resetProductsCache()
	withMockClient(403, "", func() { h.Cheapest(rr, httptest.NewRequest(http.MethodGet, "/api/cheapest/trends", nil)) })
	if rr.Code != http.StatusBadGateway {
		t.Errorf("no catalog: %d", rr.Code)
	}
}

// ?hideStock=N leaves out packs with N or more in the collection.
func TestCheapest_HideStock(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	if _, err := db.AddPack(ctx, pool, 1, "x", "Test Set", "TST", "Draft Booster", 5, 1, nil, 15); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string][]int{"": {4, 1, 2}, "?hideStock=6": {4, 1, 2}, "?hideStock=5": {4, 2}} {
		rr := httptest.NewRecorder()
		withMockClient(200, fakeSetsJSON, func() {
			newTestTrendsHandler(t).Cheapest(rr, httptest.NewRequest(http.MethodGet, "/api/cheapest/trends"+q, nil))
		})
		var resp struct{ Products []trendRow }
		_ = json.NewDecoder(rr.Body).Decode(&resp)
		got := []int{}
		for _, p := range resp.Products {
			got = append(got, p.MTGStocksID)
		}
		if rr.Code != 200 || !slices.Equal(got, want) {
			t.Errorf("%q: %d %v, want %v", q, rr.Code, got, want)
		}
	}
	for _, bad := range []string{"x", "0", "-1", "1.5"} {
		rr := httptest.NewRecorder()
		newTestTrendsHandler(t).Cheapest(rr, httptest.NewRequest(http.MethodGet, "/api/cheapest/trends?hideStock="+bad, nil))
		if rr.Code != http.StatusBadRequest {
			t.Errorf("hideStock=%s: %d", bad, rr.Code)
		}
	}
}

// A product whose price looks wrong raises no alerts, even when watched.
// Cheapest lists single packs with a price: no boxes, no unpriced packs.
func TestCheapest_OnlyPricedPacks(t *testing.T) {
	trendsDB(t)
	const sets = `[{"name": "Set", "abbreviation": "SET", "date": "2020-01-01", "products": [
	  {"id": 1, "name": "Booster Display", "type": "boosterbox", "latestPrice": {"average": 90, "market": 90}},
	  {"id": 2, "name": "Draft Booster Pack", "type": "draft_booster", "latestPrice": null},
	  {"id": 3, "name": "Collector Booster Pack", "type": "collector_booster", "latestPrice": {"average": 20, "market": 20}}
	]}]`
	rr := httptest.NewRecorder()
	withMockClient(200, sets, func() {
		newTestTrendsHandler(t).Cheapest(rr, httptest.NewRequest(http.MethodGet, "/api/cheapest/trends", nil))
	})
	var resp struct{ Products []trendRow }
	_ = json.NewDecoder(rr.Body).Decode(&resp)
	if rr.Code != 200 || len(resp.Products) != 1 || resp.Products[0].MTGStocksID != 3 {
		t.Errorf("want only the priced collector pack: %d %+v", rr.Code, resp.Products)
	}
}

func TestRows_DoubtfulPricesRaiseNoAlerts(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	c, _ := parseCatalog([]byte(fakeSetsJSON))
	c.products[0].PriceDoubt = "box and pack disagree"
	at := 9.0
	_ = db.SetWatch(ctx, pool, db.Watch{MTGStocksID: c.products[0].MTGStocksID, PriceAlert: &at})
	_ = db.StoreHistory(ctx, pool, c.products[0].MTGStocksID, series("2023-01-01", append(repeat(10, 20), repeat(5, 300)...)...))
	watches, _ := db.ListWatches(ctx, pool)
	rows, err := NewTrendsHandler(pool).rows(ctx, c, c.products[:1], watches, time.Time{}, day("2024-01-01"))
	if err != nil || len(rows) != 1 || len(rows[0].Alerts) != 0 || rows[0].PriceDoubt == "" {
		t.Errorf("rows: %+v %v", rows, err)
	}
}

// The recent low looks back about 6 months only: an old low from years ago
// doesn't make every older pack look expensive.
func TestSummarize_RecentLow(t *testing.T) {
	rel := day("2024-01-01")
	prices := append(append(append(repeat(5, 150), repeat(10, 200)...), repeat(8, 50)...), repeat(12, 20)...)
	pts := series("2024-01-01", prices...)
	tr := summarize(pts, &rel, pts[len(pts)-1].Day, defaultFloorRules["regular"])
	if tr.Low != 5 || tr.RecentLow != 8 || math.Abs(tr.AboveRecentLow-0.5) > 1e-9 {
		t.Errorf("low %v, recent low %v, above it %v", tr.Low, tr.RecentLow, tr.AboveRecentLow)
	}
	// At its recent low: 0 above.
	flat := series("2024-01-01", repeat(7, 30)...)
	if tr := summarize(flat, &rel, flat[29].Day, defaultFloorRules["regular"]); tr.RecentLow != 7 || tr.AboveRecentLow != 0 {
		t.Errorf("flat: %+v", tr)
	}
}

// Price changes count over the last 90 days only.
func TestPriceChanges(t *testing.T) {
	pts := series("2026-01-01", 5, 5, 6, 6, 7, 7, 7, 8)
	if n := priceChanges(pts, day("2025-12-31")); n != 3 {
		t.Errorf("all: %d", n)
	}
	if n := priceChanges(pts, day("2026-01-04")); n != 2 { // the changes on the 5th and 8th
		t.Errorf("recent: %d", n)
	}
	tr := summarize(series("2026-01-01", append(repeat(5, 100), 6)...), nil, day("2026-04-11"), defaultFloorRules["regular"])
	if tr.PriceChanges != 1 {
		t.Errorf("summary: %d", tr.PriceChanges)
	}
}
