package handlers

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"mtg-chaos-draft/db"
)

// Best deals: every buyable single pack and booster box with a verified
// pack count (in-stock store listings, plus TCGplayer at its market price),
// scored on how much cheaper buying it now
// is than paying the market price in 3 months. The page adds shipping,
// applies the viewer's filters and picks the top 3 from different sets.
//
//	score = market × (1 + expected 3-month change) ÷ (price + shipping) − 1
//
// The expected change is, in order: the move after a proven buy signal
// (climbing; rising for Collector), the record of the product's lifecycle
// stage (see lifecycle.go), or for a new set the move after release.
// The contents value is shown, not scored: sealed is bought to keep.

// signalAhead: the median price change over the 90 days after a signal,
// measured on real histories (2019–2026, every 14 days, TestRealHistories
// data). Only used for proven signals and new sets.
var signalAhead = map[string]map[Signal]float64{
	"collector": {SignalClimbing: 0.12, SignalRising: 0.077, SignalNew: -0.048},
	"regular":   {SignalClimbing: 0.082, SignalRising: 0.035, SignalNew: -0.065},
}

// Where an expected change comes from.
const (
	FromSignal = "signal"
	FromStage  = "stage"
)

// expectedChange: a product's expected 3-month price change and where it
// comes from ("" when nothing is known: 0).
func expectedChange(productType string, t *Trend, l *RowLifecycle) (float64, string) {
	kind := ruleKind(productType)
	if t != nil && (t.Signal == SignalClimbing || t.Signal == SignalRising) && isProven(productType, string(t.Signal)) {
		return signalAhead[kind][t.Signal], FromSignal
	}
	if l != nil && l.Ahead != nil {
		return l.Ahead.Change, FromStage
	}
	if t != nil && t.Signal == SignalNew {
		return signalAhead[kind][SignalNew], FromSignal
	}
	return 0, ""
}

// shippingDefaults: rough per-order shipping to the US, editable on the page.
// CardTrader Zero's smallest US envelope is $3.37; sealed product likely
// needs more. Card Kingdom's free shipping ($75) covers singles, not packs.
var shippingDefaults = map[string]float64{cardTraderName: 5, "TCGplayer": 4} // Card Kingdom: confirmed in storeCosts

// Candidate is one way to buy one pack or box.
type Candidate struct {
	MTGStocksID int    `json:"mtgstocksId"`
	SetName     string `json:"setName"`
	ProductType string `json:"productType"`
	ReleasedAt  string `json:"releasedAt"`
	// PacksPerBox: a booster box's verified pack count; 0 for a pack.
	PacksPerBox int     `json:"packsPerBox,omitempty"`
	Store       string  `json:"store"`
	URL         string  `json:"url"`
	Title       string  `json:"title"`
	Language    string  `json:"language"`
	Price       float64 `json:"price"`
	// Delivered: the price with the store's confirmed shipping and tax, when
	// known (see storeCosts); the page estimates the rest.
	Delivered *float64 `json:"delivered,omitempty"`
	Market    float64  `json:"market"`
	Contents  float64  `json:"contents"` // whole product; 0 without pull-rate data
	Signal    Signal   `json:"signal"`
	// Expected: the expected price change over 3 months; ExpectedFrom says
	// what it's based on (FromSignal, FromStage, or "" for none).
	Expected     float64       `json:"expected"`
	ExpectedFrom string        `json:"expectedFrom"`
	Lifecycle    *RowLifecycle `json:"lifecycle,omitempty"`
	// AboveRecentLow: how far the market price is over its 6-month low.
	AboveRecentLow *float64 `json:"aboveRecentLow,omitempty"`
	EVChange       *float64 `json:"evChange,omitempty"`
}

// score: how much cheaper buying now is than paying market in 3 months.
func (c Candidate) score() float64 {
	price := c.Price
	if c.Delivered != nil {
		price = *c.Delivered
	}
	return c.Market*(1+c.Expected)/price - 1
}

// BestDeals lists scoring candidates (GET /api/best-deals).
func (h *TrendsHandler) BestDeals(w http.ResponseWriter, r *http.Request) {
	c, err := getCatalog()
	if err != nil {
		http.Error(w, "couldn't reach MTGStocks — try again shortly", http.StatusBadGateway)
		return
	}
	today := h.now().UTC().Truncate(24 * time.Hour)
	// Released, sales-backed single packs, and boxes whose pack count is
	// verified (an unverified box has no per-pack price to compare).
	var packs []SearchResult
	for _, p := range trackedProducts(c) {
		if (p.Box && p.PacksPerBox == 0) || p.MarketPrice == nil || *p.MarketPrice <= 0 || p.PriceDoubt != "" || p.ReleasedAt > today.Format(time.DateOnly) {
			continue
		}
		packs = append(packs, p)
	}
	rows, err := h.rows(r.Context(), c, packs, nil, time.Time{}, today)
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	offers, err := db.ListStoreOffers(r.Context(), h.pool)
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	listings := map[int][]Deal{}
	for _, d := range offersWithMarket(offers, c.sealed()) {
		if d.Available {
			listings[d.MTGStocksID] = append(listings[d.MTGStocksID], d)
		}
	}
	packOf := boxPacks(c, packs)

	out := []Candidate{}
	for _, row := range rows {
		p := row.SearchResult
		base := Candidate{MTGStocksID: p.MTGStocksID, SetName: p.SetName, ProductType: p.ProductType, ReleasedAt: p.ReleasedAt,
			PacksPerBox: p.PacksPerBox, Market: *p.MarketPrice, Contents: packValue(p.MTGStocksID), Lifecycle: row.Lifecycle}
		if p.Box {
			base.Contents = packValue(packOf[p.MTGStocksID]) * float64(p.PacksPerBox)
		}
		base.Expected, base.ExpectedFrom = expectedChange(p.ProductType, row.Trend, row.Lifecycle)
		if row.Trend != nil {
			base.Signal = row.Trend.Signal
			above := row.Trend.AboveRecentLow
			base.AboveRecentLow = &above
		}
		if row.EV != nil {
			base.EVChange = row.EV.Change
		}
		// TCGplayer at its market price: what most sellers sell at.
		tcg := base
		tcg.Store, tcg.Language, tcg.Price, tcg.Title = "TCGplayer", "en", base.Market, p.SetName+" "+p.ProductType+" (market price)"
		tcg.URL = tcgLink(p.MTGStocksID)
		out = append(out, tcg)
		for _, d := range listings[p.MTGStocksID] {
			cand := base
			cand.Store, cand.URL, cand.Title, cand.Language, cand.Price = d.Store, d.URL, d.Title, d.Language, d.Price
			if d.CostsIncluded {
				cand.Delivered = &d.Delivered
			}
			out = append(out, cand)
		}
	}
	// Best first before shipping (the page re-ranks with it).
	sort.SliceStable(out, func(i, j int) bool { return out[i].score() > out[j].score() })
	resp := struct {
		Candidates []Candidate           `json:"candidates"`
		Shipping   map[string]float64    `json:"shipping"`
		Confirmed  map[string]StoreCosts `json:"confirmed"`
		AsOf       string                `json:"asOf"`
	}{out, shippingDefaults, storeCosts, today.Format(time.DateOnly)}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// Card Kingdom's whole sealed list is one request: re-read at most every
// ctLiveCache for live checks.
var (
	ckLiveMu    sync.Mutex
	ckLiveAt    time.Time
	ckLiveOffer []db.Offer
)

// liveCardKingdom returns Card Kingdom's current listings for the given packs.
func liveCardKingdom(ctx context.Context, idx *packIndex, ids []int) ([]db.Offer, error) {
	if cardKingdomURL == "" {
		return []db.Offer{}, nil
	}
	ckLiveMu.Lock()
	defer ckLiveMu.Unlock()
	if ckLiveOffer == nil || ctLiveClock().Sub(ckLiveAt) >= ctLiveCache {
		offers, _, err := fetchCardKingdom(ctx, idx)
		if err != nil {
			return nil, err
		}
		now := ctLiveClock().UTC()
		for i := range offers {
			offers[i].SeenAt = now
		}
		ckLiveOffer, ckLiveAt = offers, now
	}
	want := map[int]bool{}
	for _, id := range ids {
		want[id] = true
	}
	out := []db.Offer{}
	for _, o := range ckLiveOffer {
		if want[o.MTGStocksID] {
			out = append(out, o)
		}
	}
	return out, nil
}

// BestDealsLive re-checks CardTrader and Card Kingdom live for the packs and boxes a page is showing
// (GET /api/best-deals/live?ids=1,2,3; at most ctLiveMax) and returns their
// current listings, with the usual rules applied. Nothing is saved.
func (h *TrendsHandler) BestDealsLive(w http.ResponseWriter, r *http.Request) {
	var ids []int
	for _, f := range strings.Split(r.URL.Query().Get("ids"), ",") {
		if id, err := strconv.Atoi(strings.TrimSpace(f)); err == nil {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		http.Error(w, "ids required", http.StatusBadRequest)
		return
	}
	c, err := getCatalog()
	if err != nil {
		http.Error(w, "couldn't reach MTGStocks — try again shortly", http.StatusBadGateway)
		return
	}
	idx := newPackIndex(c.sealed())
	fresh, err := liveCardTrader(r.Context(), h.pool, idx, ids)
	if err != nil {
		log.Printf("best deals: live CardTrader check: %v", err)
		http.Error(w, "couldn't reach CardTrader right now", http.StatusBadGateway)
		return
	}
	ck, err := liveCardKingdom(r.Context(), idx, ids)
	if err != nil {
		log.Printf("best deals: live Card Kingdom check: %v", err)
		http.Error(w, "couldn't reach Card Kingdom right now", http.StatusBadGateway)
		return
	}
	fresh = append(fresh, ck...)
	deals := []Deal{}
	for _, d := range offersWithMarket(fresh, c.sealed()) {
		if d.Available {
			deals = append(deals, d)
		}
	}
	resp := struct {
		Offers    []Deal    `json:"offers"`
		CheckedAt time.Time `json:"checkedAt"`
	}{deals, time.Now().UTC()}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}
