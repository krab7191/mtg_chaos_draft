package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"mtg-chaos-draft/db"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Price trends: daily prices for single packs and booster boxes, recorded
// every day and backfilled from MTGStocks' history, to show where each set
// is between release hype, the post-release low, and scarcity.

// ── Recording ─────────────────────────────────────────────────

// trackedProducts are the products whose prices are recorded: single packs
// (one per set and pack type) and booster boxes. Left out: sleeved packs
// (can't be hunted down after release weeks), Jumpstart (casual half-decks,
// not drafted; their noisy prices would skew the floor rules), and products
// with no recent sales, priced only from a few asking prices (e.g. Beta packs
// "at" $19,645): their price means little and made false deals. They come
// back once MTGStocks records a sale.
func trackedProducts(c *catalog) []SearchResult {
	out := make([]SearchResult, 0, len(c.products)+len(c.boxes))
	for _, p := range append(slices.Clip(c.products), c.boxes...) {
		if !isSleeved(p) && !isJumpstart(p.SetName, p.ProductType) && !p.NoSales {
			out = append(out, p)
		}
	}
	return out
}

// recordDailyPrices stores today's prices from a live catalog. Saved or
// uploaded catalogs are skipped: their prices aren't today's.
func recordDailyPrices(ctx context.Context, pool *pgxpool.Pool, c *catalog) {
	if c.source != "live" {
		return
	}
	prices := make(map[int]float64)
	for _, p := range trackedProducts(c) {
		if p.MarketPrice != nil {
			prices[p.MTGStocksID] = *p.MarketPrice
		}
	}
	day := c.fetchedAt.UTC().Truncate(24 * time.Hour)
	if err := db.RecordPrices(ctx, pool, day, prices); err != nil {
		log.Printf("price history: recording %d prices: %v", len(prices), err)
		return
	}
	log.Printf("price history: recorded %d prices for %s", len(prices), day.Format("2006-01-02"))
}

// ── Backfill ──────────────────────────────────────────────────

// backfillDelay spaces out history requests so a backfill is gentle on
// MTGStocks, which rate-limits fast clients. A 429 stops the run; it resumes
// on the next hourly run.
var backfillDelay = 5 * time.Second

// fetchHistory gets a product's daily market prices from MTGStocks, falling
// back to the average series when there is no market series.
func fetchHistory(mtgstocksID int) ([]db.PricePoint, error) {
	body, status, err := proxyMTGStocks(fmt.Sprintf("https://api.mtgstocks.com/sealed/%d/prices", mtgstocksID))
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, nil // no history: mark done anyway
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("mtgstocks returned %d", status)
	}
	var series map[string][][2]float64
	if err := json.Unmarshal(body, &series); err != nil {
		return nil, fmt.Errorf("decode history: %w", err)
	}
	raw := series["market"]
	if len(raw) == 0 {
		raw = series["average"]
	}
	points := make([]db.PricePoint, 0, len(raw))
	for _, pt := range raw {
		if pt[1] > 0 {
			day := time.UnixMilli(int64(pt[0])).UTC().Truncate(24 * time.Hour)
			points = append(points, db.PricePoint{Day: day, Price: pt[1]})
		}
	}
	return points, nil
}

// BackfillPriceHistory fetches the full history of every tracked product not
// yet backfilled. It stops early, to resume next time, when ctx ends or
// MTGStocks fails (blocked, or the proxy tunnel is off). Returns how many
// products were backfilled.
func BackfillPriceHistory(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	c, err := getCatalog()
	if err != nil {
		return 0, err
	}
	done, err := db.BackfilledIDs(ctx, pool)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, p := range trackedProducts(c) {
		if done[p.MTGStocksID] {
			continue
		}
		if n > 0 {
			select {
			case <-time.After(backfillDelay):
			case <-ctx.Done():
				return n, ctx.Err()
			}
		}
		points, err := fetchHistory(p.MTGStocksID)
		if err != nil {
			return n, fmt.Errorf("history for %s %s: %w", p.SetName, p.ProductType, err)
		}
		if err := db.StoreHistory(ctx, pool, p.MTGStocksID, points); err != nil {
			return n, err
		}
		done[p.MTGStocksID] = true
		n++
	}
	if n > 0 {
		log.Printf("price history: backfilled %d products", n)
	}
	// Then each single pack's TCGplayer page, at the same gentle pace.
	if _, err := backfillTCGLinks(ctx, pool, c); err != nil {
		return n, err
	}
	return n, nil
}

// ── Signals ───────────────────────────────────────────────────

// Signal thresholds, shown on the page so the labels can be checked.
const (
	newSetDays  = 45   // first weeks after release: hype prices
	trendWindow = 30   // days the trend is measured over
	trendMove   = 0.05 // ±5% over the window counts as falling/rising

	// Climbing: a year+ after release, up climbMove over the past year and not
	// falling over trendWindow. Backtest (2019–2026 packs, checked every two
	// weeks): 6 months later such packs were higher 93% (Collector) / 85%
	// (regular) of the time, median +26% / +16%, vs 73% / 71% for the rest;
	// only 8–10% dipped 10%+ below the price within 6 months. Waiting rarely pays.
	climbMove = 0.25
)

// FloorRule says when a product counts as a possible floor: old enough,
// down from release, then within a narrow band for a while, near its low.
type FloorRule struct {
	MinAge int     `json:"minAge"` // days since release
	Drop   float64 `json:"drop"`   // at least this far below the release price
	Window int     `json:"window"` // days the band is measured over
	Band   float64 `json:"band"`   // highest/lowest in the window within this
	Near   float64 `json:"near"`   // and within this of the low since release (at most floorMaxNear)
	// Recent, if > 0: the low must have happened within this many days, so
	// a low that came and went months ago doesn't read as a floor now.
	Recent int `json:"recent"`
}

// The active rules (floorRules, ruleFor) and their defaults live in
// backtest.go, which re-tunes them quarterly. The defaults came from
// backtesting real price histories (sets 2019 to mid 2025) with
// leave-one-release-year-out cross-validation:
//   - regular packs and boxes (102): fires on ~79%, buying ~10% (median)
//     above the eventual low, against ~17% for "wait 3 months";
//   - Collector packs and boxes (61) get their own rule: their prices often
//     don't drop much, so no minimum drop and a wider "near the low"; fires
//     on ~79% at ~16% above the low, against ~22% for "wait 3 months".

// ruleKind is which floor rule applies to a product type.
func ruleKind(productType string) string {
	if strings.Contains(strings.ToLower(productType), "collector") {
		return "collector"
	}
	return "regular"
}

// Signal is where a product is in its price cycle.
type Signal string

const (
	SignalPreorder Signal = "preorder" // not released yet
	SignalNew      Signal = "new"      // released under newSetDays ago
	SignalFalling  Signal = "falling"  // down over trendMove in trendWindow
	SignalFloor    Signal = "floor"    // fell from release, then flat near its low
	SignalRising   Signal = "rising"   // up over trendMove in trendWindow
	SignalStable   Signal = "stable"   // flat, well above its low
	SignalClimbing Signal = "climbing" // up climbMove over a year and not falling
)

// Trend summarizes a product's price history.
type Trend struct {
	Current float64   `json:"current"`
	Low     float64   `json:"low"`
	LowDay  time.Time `json:"lowDay"`
	// NewLow: the 7-day median price broke below its previous low (PrevLow).
	NewLow   bool      `json:"newLow"`
	PrevLow  float64   `json:"prevLow"`
	LastDay  time.Time `json:"lastDay"`  // day of the latest price
	AboveLow float64   `json:"aboveLow"` // fraction above the low
	// RecentLow: the lowest 7-day median over the last recentLowDays (since
	// release); AboveRecentLow how far the price is above it. What it could
	// have been had for lately: the page colours prices by it.
	RecentLow      float64  `json:"recentLow"`
	AboveRecentLow float64  `json:"aboveRecentLow"`
	Change30       *float64 `json:"change30"` // fraction over trendWindow; nil without enough history
	// Change365 is the change over the past year; nil without a year of history.
	Change365 *float64 `json:"change365,omitempty"`
	// ReleasePrice is the first price on or after release; DropFromRelease
	// how far below it the price is now (negative when above).
	ReleasePrice float64 `json:"releasePrice"`
	// ReleasePriceDay is the first price day ReleasePrice is taken from: for
	// products whose history starts well after release, the change is only
	// since then.
	ReleasePriceDay time.Time `json:"releasePriceDay"`
	DropFromRelease float64   `json:"dropFromRelease"`
	// Band is the spread between the highest and lowest price over the
	// rule's window, as a fraction of the lowest; nil without the history.
	Band        *float64  `json:"band"`
	Signal      Signal    `json:"signal"`
	Spark       []float64 `json:"spark"` // weekly prices since release, for a sparkline
	SparkStart  time.Time `json:"sparkStart"`
	HistoryDays int       `json:"historyDays"`
	// PriceChanges: how many times the daily price changed over the last
	// salesWindowDays. TCGplayer's market price moves with sales, so a low
	// count means few sales: the price is an old sale, a rough guide.
	PriceChanges int        `json:"priceChanges"`
	Released     *time.Time `json:"released"`
	// For older packs (dipMinAge+): the usual price (median over the 6
	// months before the last 2 weeks), how far the last week's median is
	// from it, and whether that's a dip worth a look.
	Usual   *float64 `json:"usual,omitempty"`
	VsUsual *float64 `json:"vsUsual,omitempty"`
	Dip     bool     `json:"dip,omitempty"`
}

// Dips for older packs. Backtested on 2019–2024 sets' packs after age two
// (88 packs): a 15%+ dip paid ~5% under the next 6 months' median price
// (~4% on an average day) and was a 10%+ bargain 36% of the time (27%), but
// half the time the price kept sliding. A "cheaper than usual" notice, not a
// bottom.
const (
	dipMinAge     = 730 // days since release
	dipUsualDays  = 180 // the usual price spans this many days...
	dipUsualGap   = 14  // ...ending this many days ago
	dipMinPoints  = 60  // prices needed in that span
	dipBelowUsual = 0.15
)

// usualPrice: the median price over [last-gap-span, last-gap) and the median
// of the last week; ok=false without enough history.
func usualPrice(points []db.PricePoint) (usual, week float64, ok bool) {
	if len(points) == 0 {
		return 0, 0, false
	}
	last := points[len(points)-1].Day
	from, to := last.AddDate(0, 0, -(dipUsualGap+dipUsualDays)), last.AddDate(0, 0, -dipUsualGap)
	weekFrom := last.AddDate(0, 0, -6)
	var span, recent []float64
	for _, p := range points {
		if !p.Day.Before(from) && p.Day.Before(to) {
			span = append(span, p.Price)
		}
		if !p.Day.Before(weekFrom) {
			recent = append(recent, p.Price)
		}
	}
	if len(span) < dipMinPoints || len(recent) == 0 {
		return 0, 0, false
	}
	return median(span), median(recent), true
}

func median(v []float64) float64 {
	s := slices.Clone(v)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// priceOn returns the last price on or before day.
func priceOn(points []db.PricePoint, day time.Time) (float64, bool) {
	i := sort.Search(len(points), func(i int) bool { return points[i].Day.After(day) })
	if i == 0 {
		return 0, false
	}
	return points[i-1].Price, true
}

// smoothDays: the trend measures (low, release price, changes, band) use the
// median price over this many days, not one day's price. Sealed product
// trades thinly: a single odd day would otherwise set "lowest since release"
// for good, or move a change by several percent.
const smoothDays = 7

// recentLowDays: the window for RecentLow, about 6 months.
const recentLowDays = 182

// smooth returns each day's median price over the smoothDays ending that day.
func smooth(points []db.PricePoint) []db.PricePoint {
	out := make([]db.PricePoint, len(points))
	from := 0
	for i, p := range points {
		for points[from].Day.Before(p.Day.AddDate(0, 0, -(smoothDays - 1))) {
			from++
		}
		window := make([]float64, 0, i-from+1)
		for _, q := range points[from : i+1] {
			window = append(window, q.Price)
		}
		out[i] = db.PricePoint{Day: p.Day, Price: median(window)}
	}
	return out
}

// firstWeekPrice is the median price over the smoothDays from the first
// point on (the release price).
func firstWeekPrice(points []db.PricePoint) float64 {
	end := points[0].Day.AddDate(0, 0, smoothDays-1)
	var week []float64
	for _, p := range points {
		if p.Day.After(end) {
			break
		}
		week = append(week, p.Price)
	}
	return median(week)
}

// summarize computes a product's trend from its daily prices (oldest first)
// as of today. Prices before release (preorders) are ignored for the low.
// Current is the latest day's price (what it costs now); the measures that
// compare prices use smoothed prices (see smoothDays).
func summarize(points []db.PricePoint, released *time.Time, today time.Time, rule FloorRule) *Trend {
	if len(points) == 0 {
		return nil
	}
	last := points[len(points)-1]
	t := &Trend{Current: last.Price, HistoryDays: len(points), Released: released, LastDay: last.Day}
	sm := smooth(points)
	level := sm[len(sm)-1].Price

	since, smSince := points, sm
	if released != nil {
		i := sort.Search(len(points), func(i int) bool { return !points[i].Day.Before(*released) })
		if i < len(points) {
			since, smSince = points[i:], sm[i:]
		}
	}
	t.Low, t.LowDay = smSince[0].Price, smSince[0].Day
	for _, p := range smSince {
		if p.Price <= t.Low { // still at the low: it's as recent as today
			t.Low, t.LowDay = p.Price, p.Day
		}
	}
	t.AboveLow = level/t.Low - 1
	t.PriceChanges = priceChanges(points, last.Day.AddDate(0, 0, -salesWindowDays))
	from := last.Day.AddDate(0, 0, -recentLowDays)
	t.RecentLow = level
	for _, p := range smSince {
		if p.Day.After(from) && p.Price < t.RecentLow {
			t.RecentLow = p.Price
		}
	}
	t.AboveRecentLow = level/t.RecentLow - 1

	if before, ok := priceOn(sm, last.Day.AddDate(0, 0, -trendWindow)); ok && before > 0 {
		change := level/before - 1
		t.Change30 = &change
	}
	if yearAgo, ok := priceOn(sm, last.Day.AddDate(-1, 0, 0)); ok && yearAgo > 0 {
		change := level/yearAgo - 1
		t.Change365 = &change
	}

	t.ReleasePrice, t.ReleasePriceDay = firstWeekPrice(since), since[0].Day
	t.DropFromRelease = 1 - level/t.ReleasePrice

	// Band over the rule's window, if history covers it.
	windowStart := last.Day.AddDate(0, 0, -rule.Window)
	if !points[0].Day.After(windowStart) {
		lo, hi := math.Inf(1), math.Inf(-1)
		for i := len(sm) - 1; i >= 0 && !sm[i].Day.Before(windowStart); i-- {
			lo, hi = math.Min(lo, sm[i].Price), math.Max(hi, sm[i].Price)
		}
		band := hi/lo - 1
		t.Band = &band
	}

	// Weekly sparkline since release (or since history starts).
	t.SparkStart = since[0].Day
	for d := since[0].Day; !d.After(last.Day); d = d.AddDate(0, 0, 7) {
		if p, ok := priceOn(points, d); ok {
			t.Spark = append(t.Spark, math.Round(p*100)/100)
		}
	}
	if len(t.Spark) == 0 || t.Spark[len(t.Spark)-1] != last.Price {
		t.Spark = append(t.Spark, last.Price)
	}

	// Preorder prices routinely slide toward release: not a new low.
	if released == nil || !released.After(today) {
		t.NewLow, t.PrevLow = newLow(since)
	}
	if released != nil && today.Sub(*released) >= dipMinAge*24*time.Hour {
		if usual, week, ok := usualPrice(points); ok {
			vs := week/usual - 1
			t.Usual, t.VsUsual, t.Dip = &usual, &vs, vs <= -dipBelowUsual
		}
	}
	t.Signal = signalFor(t, released, today, rule)
	return t
}

func signalFor(t *Trend, released *time.Time, today time.Time, rule FloorRule) Signal {
	switch {
	case released != nil && released.After(today):
		return SignalPreorder
	case released != nil && today.Sub(*released) < newSetDays*24*time.Hour:
		return SignalNew
	case isFloor(t, released, today, rule):
		return SignalFloor
	case released != nil && today.Sub(*released) >= 365*24*time.Hour &&
		t.Change365 != nil && *t.Change365 >= climbMove && t.Change30 != nil && *t.Change30 > -trendMove:
		return SignalClimbing
	case t.Change30 != nil && *t.Change30 <= -trendMove:
		return SignalFalling
	case t.Change30 != nil && *t.Change30 >= trendMove:
		return SignalRising
	default:
		return SignalStable
	}
}

// isFloor: old enough, down from release, then flat for the rule's window
// near the low since release.
func isFloor(t *Trend, released *time.Time, today time.Time, rule FloorRule) bool {
	oldEnough := released != nil && today.Sub(*released) >= time.Duration(rule.MinAge)*24*time.Hour
	recentLow := rule.Recent <= 0 || t.LastDay.Sub(t.LowDay) <= time.Duration(rule.Recent)*24*time.Hour
	return oldEnough && recentLow && t.DropFromRelease >= rule.Drop && t.Band != nil && *t.Band <= rule.Band && t.AboveLow <= rule.Near
}

// ── API ───────────────────────────────────────────────────────

// TrendsHandler serves the price trends page.
type TrendsHandler struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

func NewTrendsHandler(pool *pgxpool.Pool) *TrendsHandler {
	return &TrendsHandler{pool: pool, now: time.Now}
}

type trendRow struct {
	SearchResult
	Trend  *Trend    `json:"trend"`
	Watch  *db.Watch `json:"watch"`
	Alerts []string  `json:"alerts"`
	// Deal is the best store listing well under market, if any.
	Deal *Deal `json:"deal,omitempty"`
	// EV is the value of the pack's contents (MTGJSON pull rates x card
	// prices) and how it moved over the last two weeks; packs only.
	EV *EVInfo `json:"ev,omitempty"`
	// Stock is how many packs of this set and pack type are in the
	// collection (a box row counts loose packs of the kind it holds).
	Stock int `json:"stock"`
	// Lifecycle: where it is in the usual life of a set's price.
	Lifecycle *RowLifecycle `json:"lifecycle,omitempty"`
}

// packKind normalizes a product type to the pack it is or holds, so boxes,
// loose packs and sleeved packs of one kind match: "Play Booster Box",
// "Play Booster" and "Sleeved Play Booster" → "play booster".
func packKind(productType string) string {
	k := strings.ToLower(strings.TrimSpace(productType))
	k = strings.TrimPrefix(k, "sleeved ")
	for _, suffix := range []string{" box", " pack"} {
		k = strings.TrimSuffix(k, suffix)
	}
	return k
}

// stockIndex counts collection packs by set (code and name) and pack kind.
type stockIndex map[string]int

func newStockIndex(packs []db.CollectionPack) stockIndex {
	idx := stockIndex{}
	for _, p := range packs {
		// Rows are products in their own language; a Japanese row of an
		// English product isn't stock of that product.
		if p.Language != "" && p.Language != productLanguage(p.Name) {
			continue
		}
		kind := packKind(p.ProductType)
		if p.SetCode != "" {
			idx["code|"+strings.ToLower(p.SetCode)+"|"+kind] += p.Quantity
		}
		idx["name|"+strings.ToLower(p.SetName)+"|"+kind] += p.Quantity
	}
	return idx
}

func (idx stockIndex) of(p SearchResult) int {
	kind := packKind(p.ProductType)
	if p.SetCode != "" {
		if n, ok := idx["code|"+strings.ToLower(p.SetCode)+"|"+kind]; ok {
			return n
		}
	}
	return idx["name|"+strings.ToLower(p.SetName)+"|"+kind]
}

// Alert reasons for watched products.
const (
	AlertFloor  = "floor"   // signal is a possible floor
	AlertDrop   = "drop"    // at or under the watch's price alert
	AlertNewLow = "new_low" // broke below its previous low
	AlertDeal   = "deal"    // listed at a store well under market
	AlertDip    = "dip"     // an older pack well under its usual price
)

// withDealAlert adds a deal alert for a watched product with a store deal,
// unless plenty of stock mutes its alerts.
func withDealAlert(alerts []string, w *db.Watch, d *Deal, stock int) []string {
	if w != nil && d != nil && stock < muteAtStock {
		alerts = append(alerts, AlertDeal)
	}
	return alerts
}

// New-low detection works on 7-day median prices, so a single cheap sale
// can't trigger it, and compares with the lowest weekly median from before
// the last two weeks.
const (
	newLowMinDays = 60   // post-release history needed (skips the release slide)
	newLowGap     = 14   // the previous low is from before the last this-many days
	newLowBreak   = 0.02 // at least this far below the previous low
)

// newLow reports whether the latest 7-day median price is a new low, and
// the previous low it broke.
func newLow(since []db.PricePoint) (bool, float64) {
	if len(since) < 21 || since[len(since)-1].Day.Sub(since[0].Day) < newLowMinDays*24*time.Hour {
		return false, 0
	}
	avg := make([]float64, len(since)) // trailing 7-day medians
	for i := range since {
		var week []float64
		for _, p := range since[max(0, i-6) : i+1] {
			week = append(week, p.Price)
		}
		avg[i] = median(week)
	}
	cutoff := since[len(since)-1].Day.AddDate(0, 0, -newLowGap)
	prev := math.Inf(1)
	for i, p := range since {
		if !p.Day.After(cutoff) {
			prev = math.Min(prev, avg[i])
		}
	}
	if math.IsInf(prev, 1) {
		return false, 0
	}
	return avg[len(avg)-1] < prev*(1-newLowBreak), prev
}

// muteAtStock: with this many packs of a product's kind in the collection,
// its alerts are muted (the signal still shows): no need to buy more.
const muteAtStock = 20

// alertPrice is the price a watch alerts at (nil: none). An alert set the old
// way, as a drop from the release price, is that much below it in dollars.
func alertPrice(w *db.Watch, t *Trend) *float64 {
	if w.PriceAlert != nil || w.DropAlert == nil || t == nil {
		return w.PriceAlert
	}
	p := math.Round(t.ReleasePrice*(1-*w.DropAlert)*100) / 100
	return &p
}

// alertsFor lists why a watched product needs attention, given how many
// packs of it the collection holds.
// Buy signals (a floor, climbing, rising, a dip, a new low) alert only once
// the backtest has shown that buying when they appear beats a typical day
// for products that age (see signals.go).
func alertsFor(t *Trend, w *db.Watch, stock int, productType string) []string {
	alerts := []string{}
	if t == nil || w == nil || stock >= muteAtStock {
		return alerts
	}
	switch t.Signal {
	case SignalFloor, SignalClimbing, SignalRising:
		if isProven(productType, string(t.Signal)) {
			alerts = append(alerts, string(t.Signal))
		}
	}
	if p := alertPrice(w, t); p != nil && t.Current <= *p {
		alerts = append(alerts, AlertDrop)
	}
	if t.NewLow && isProven(productType, AlertNewLow) {
		alerts = append(alerts, AlertNewLow)
	}
	if t.Dip && isProven(productType, AlertDip) {
		alerts = append(alerts, AlertDip)
	}
	return alerts
}

type trendsResponse struct {
	Products []trendRow `json:"products"`
	// Proposals are floor rules the quarterly backtest suggests.
	Proposals []RuleProposal `json:"proposals"`
	// LastBacktest is when the backtest last ran (null if never), and what it found.
	LastBacktest        *time.Time      `json:"lastBacktest"`
	LastBacktestSummary json.RawMessage `json:"lastBacktestSummary,omitempty"`
	// Proven: by rule kind, the buy signals that may alert (see signals.go).
	Proven map[string][]string `json:"proven"`
	// Notifications says whether phone alerts (ntfy) are set up.
	Notifications bool `json:"notifications"`
	Backfilled    int  `json:"backfilled"`
	Tracked       int  `json:"tracked"`
	Thresholds    struct {
		NewSetDays  int                  `json:"newSetDays"`
		MuteAtStock int                  `json:"muteAtStock"`
		TrendWindow int                  `json:"trendWindow"`
		TrendMove   float64              `json:"trendMove"`
		FloorRules  map[string]FloorRule `json:"floorRules"`
	} `json:"thresholds"`
}

// List returns packs and boxes released in the last `years` years (default 2),
// plus any older watched ones, with their trend summaries, newest set first.
func (h *TrendsHandler) List(w http.ResponseWriter, r *http.Request) {
	years := 2
	if y, err := strconv.Atoi(r.URL.Query().Get("years")); err == nil && y >= 1 && y <= 30 {
		years = y
	}
	c, err := getCatalog()
	if err != nil {
		http.Error(w, "couldn't reach MTGStocks — try again shortly", http.StatusBadGateway)
		return
	}
	today := h.now().UTC().Truncate(24 * time.Hour)
	cutoff := today.AddDate(-years, 0, 0)

	watches, err := db.ListWatches(r.Context(), h.pool)
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}

	// Products released in the window, plus every watched product: an older
	// one alerts the phone too, so it must show (and alert) here as well.
	// Undated products always show: MTGStocks leaves a few sets without a
	// date (e.g. Mystery Booster: Commander Edition), and hiding them would
	// leave them off the page for good.
	var picked []SearchResult
	from := cutoff // history from the earliest release shown, plus preorders
	all := trackedProducts(c)
	for _, p := range all {
		rel, err := time.Parse("2006-01-02", p.ReleasedAt)
		_, watched := watches[p.MTGStocksID]
		if !watched && err == nil && rel.Before(cutoff) {
			continue
		}
		if err == nil && rel.Before(from) {
			from = rel
		}
		picked = append(picked, p)
	}

	rows, err := h.rows(r.Context(), c, picked, watches, from.AddDate(0, -3, 0), today)
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	done, err := db.BackfilledIDs(r.Context(), h.pool)
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	proposals, err := openProposals(r.Context(), h.pool)
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	lastRun, lastSummary, err := db.LastBacktest(r.Context(), h.pool)
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}

	resp := trendsResponse{Products: rows, Tracked: len(all), Notifications: notificationsOn(), Proven: provenSignals()}
	for _, p := range all {
		if done[p.MTGStocksID] {
			resp.Backfilled++
		}
	}
	resp.Proposals = proposals
	if !lastRun.IsZero() {
		resp.LastBacktest, resp.LastBacktestSummary = &lastRun, lastSummary
	}
	th := &resp.Thresholds
	th.NewSetDays, th.TrendWindow, th.TrendMove, th.MuteAtStock = newSetDays, trendWindow, trendMove, muteAtStock
	th.FloorRules = activeRules()
	sort.SliceStable(resp.Products, func(i, j int) bool {
		return resp.Products[i].ReleasedAt > resp.Products[j].ReleasedAt
	})

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// rows builds table rows for products: trend from their price history
// (since from), watch, stock, best store deal and current alerts.
func (h *TrendsHandler) rows(ctx context.Context, c *catalog, products []SearchResult, watches map[int]db.Watch, from, today time.Time) ([]trendRow, error) {
	ids := make([]int, len(products))
	for i, p := range products {
		ids[i] = p.MTGStocksID
	}
	history, err := db.PriceHistory(ctx, h.pool, ids, from)
	if err != nil {
		return nil, err
	}
	collection, err := db.ListCollection(ctx, h.pool)
	if err != nil {
		return nil, err
	}
	stock := newStockIndex(collection)
	offers, err := db.ListStoreOffers(ctx, h.pool)
	if err != nil {
		return nil, err
	}
	langs, err := alertLanguages(ctx, h.pool)
	if err != nil {
		return nil, err
	}
	deals := bestDeals(inLanguages(offers, langs), c.sealed()) // deal alerts follow the admin's languages
	// A box's contents are its packs: the matching pack's EV × packs per box.
	packOf := boxPacks(c, products)
	evIDs := append([]int(nil), ids...)
	for _, packID := range packOf {
		evIDs = append(evIDs, packID)
	}
	evs, err := db.LatestEV(ctx, h.pool, evIDs, evMomentumDays)
	if err != nil {
		return nil, err
	}
	out := make([]trendRow, 0, len(products))
	for _, p := range products {
		var released *time.Time
		if rel, err := time.Parse("2006-01-02", p.ReleasedAt); err == nil {
			released = &rel
		}
		row := trendRow{SearchResult: p, Trend: summarize(history[p.MTGStocksID], released, today, ruleFor(p.ProductType)), Stock: stock.of(p),
			Lifecycle: lifecycleFor(history[p.MTGStocksID], released, today, p.ProductType)}
		if wt, ok := watches[p.MTGStocksID]; ok {
			wt.PriceAlert = alertPrice(&wt, row.Trend)
			row.Watch = &wt
		}
		row.Alerts = alertsFor(row.Trend, row.Watch, row.Stock, p.ProductType)
		row.Deal = deals[p.MTGStocksID]
		row.Alerts = withDealAlert(row.Alerts, row.Watch, row.Deal, row.Stock)
		if p.PriceDoubt != "" { // nothing is alerted on prices that don't add up
			row.Alerts, row.Deal = []string{}, nil
		}
		if e, ok := evs[p.MTGStocksID]; ok {
			row.EV = evInfo(e)
		} else if e, ok := evs[packOf[p.MTGStocksID]]; ok && p.PacksPerBox > 0 {
			info := evInfo(e) // the change is the pack's; the value scales
			info.Value *= float64(p.PacksPerBox)
			row.EV = info
		}
		out = append(out, row)
	}
	return out, nil
}

// boxPacks maps each box among products to the single pack it holds, as
// verified against MTGJSON's box contents (verifiedBoxes), when that pack is
// in the catalog.
func boxPacks(c *catalog, products []SearchResult) map[int]int {
	tracked := map[int]bool{}
	for _, p := range c.products {
		tracked[p.MTGStocksID] = true
	}
	out := map[int]int{}
	for _, p := range products {
		if id := verifiedBoxes[p.MTGStocksID].Pack; p.PacksPerBox > 0 && tracked[id] {
			out[p.MTGStocksID] = id
		}
	}
	return out
}

// cheapestLimit is how many packs the cheapest list shows.
const cheapestLimit = 10

// Cheapest lists the cheapest single packs (draftable: no sleeved or
// Jumpstart) released before ?before=YYYY-MM-DD (any date if empty), with
// trends, watches and alerts like the trends page.
// ?hideStock=N leaves out packs with N or more in the collection, so the list
// fills up with the next cheapest.
func (h *TrendsHandler) Cheapest(w http.ResponseWriter, r *http.Request) {
	var before time.Time
	if b := strings.TrimSpace(r.URL.Query().Get("before")); b != "" {
		t, err := time.Parse("2006-01-02", b)
		if err != nil {
			http.Error(w, "invalid before date, expected YYYY-MM-DD", http.StatusBadRequest)
			return
		}
		before = t
	}
	maxStock := 0 // no limit
	if v := r.URL.Query().Get("hideStock"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			http.Error(w, "invalid hideStock, expected a whole number of 1 or more", http.StatusBadRequest)
			return
		}
		maxStock = n
	}
	c, err := getCatalog()
	if err != nil {
		http.Error(w, "couldn't reach MTGStocks — try again shortly", http.StatusBadGateway)
		return
	}
	collection, err := db.ListCollection(r.Context(), h.pool)
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	stock := newStockIndex(collection)
	var packs []SearchResult
	for _, p := range trackedProducts(c) {
		if p.Box || p.MarketPrice == nil || *p.MarketPrice <= 0 || (maxStock > 0 && stock.of(p) >= maxStock) {
			continue
		}
		if !before.IsZero() {
			if rel, err := time.Parse("2006-01-02", p.ReleasedAt); err != nil || !rel.Before(before) {
				continue
			}
		}
		packs = append(packs, p)
	}
	sort.SliceStable(packs, func(i, j int) bool { return *packs[i].MarketPrice < *packs[j].MarketPrice })
	packs = packs[:min(len(packs), cheapestLimit)]
	for i := range packs {
		packs[i].TCGURL = tcgLink(packs[i].MTGStocksID)
	}
	watches, err := db.ListWatches(r.Context(), h.pool)
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	rows, err := h.rows(r.Context(), c, packs, watches, time.Time{}, h.now().UTC().Truncate(24*time.Hour))
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	resp := struct {
		Products      []trendRow `json:"products"`
		DipBelowUsual float64    `json:"dipBelowUsual"`
		MuteAtStock   int        `json:"muteAtStock"`
		Notifications bool       `json:"notifications"`
	}{rows, dipBelowUsual, muteAtStock, notificationsOn()}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// maxPriceAlert: no box costs more, and the column holds it.
const maxPriceAlert = 1_000_000

// SetWatch starts, updates (body {"watch":true,"priceAlert":99.5}) or stops
// ({"watch":false}) watching a product.
func (h *TrendsHandler) SetWatch(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("mtgstocksId"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	var body struct {
		Watch      bool     `json:"watch"`
		PriceAlert *float64 `json:"priceAlert"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	if body.PriceAlert != nil && (*body.PriceAlert < 0.01 || *body.PriceAlert > maxPriceAlert) {
		http.Error(w, "price alert must be between $0.01 and $1,000,000", http.StatusBadRequest)
		return
	}
	if body.Watch {
		err = db.SetWatch(r.Context(), h.pool, db.Watch{MTGStocksID: id, PriceAlert: body.PriceAlert})
	} else {
		err = db.DeleteWatch(r.Context(), h.pool, id)
	}
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	if body.Watch {
		markAlertsSeen(r.Context(), h.pool, []int{id})
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetWatchMany starts or stops watching many products at once
// (body {"ids":[1,2],"watch":true}); price alerts of watched ones are kept.
func (h *TrendsHandler) SetWatchMany(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs   []int `json:"ids"`
		Watch bool  `json:"watch"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.IDs) == 0 || len(body.IDs) > 2000 {
		http.Error(w, "ids required", http.StatusBadRequest)
		return
	}
	var err error
	if body.Watch {
		err = db.WatchMany(r.Context(), h.pool, body.IDs)
	} else {
		err = db.UnwatchMany(r.Context(), h.pool, body.IDs)
	}
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	if body.Watch {
		markAlertsSeen(r.Context(), h.pool, body.IDs)
	}
	w.WriteHeader(http.StatusNoContent)
}

// History returns one product's full daily price history, for its chart.
func (h *TrendsHandler) History(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("mtgstocksId"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	history, err := db.PriceHistory(r.Context(), h.pool, []int{id}, time.Time{})
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	points := history[id]
	if points == nil {
		points = []db.PricePoint{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(points)
}

// salesWindowDays: the window PriceChanges counts over.
const salesWindowDays = 90

// priceChanges counts day-to-day price changes after from.
func priceChanges(points []db.PricePoint, from time.Time) int {
	n := 0
	for i := 1; i < len(points); i++ {
		if points[i].Day.After(from) && points[i].Price != points[i-1].Price {
			n++
		}
	}
	return n
}
