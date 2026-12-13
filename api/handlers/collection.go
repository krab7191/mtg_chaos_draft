package handlers

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"

	"mtg-chaos-draft/db"

	"github.com/jackc/pgx/v5/pgxpool"
)

type CollectionHandler struct {
	pool *pgxpool.Pool
}

func NewCollectionHandler(pool *pgxpool.Pool) *CollectionHandler {
	return &CollectionHandler{pool: pool}
}

// listedPack is a collection pack with its set's release date, from the
// catalog ("" when unknown), for sorting by release.
type listedPack struct {
	db.CollectionPack
	ReleasedAt string `json:"releasedAt,omitempty"`
	// The only languages the row can be marked with; absent when any.
	Languages []string `json:"languages,omitempty"`
}

// releaseDates is every catalog product's release date by MTGStocks id; nil
// when the catalog can't be read (the list still loads, undated).
func releaseDates() map[int]string {
	c, err := getCatalog()
	if err != nil {
		return nil
	}
	out := make(map[int]string, len(c.released)+len(c.products)+len(c.boxes))
	for _, ps := range [][]SearchResult{c.products, c.boxes} {
		for _, p := range ps {
			out[p.MTGStocksID] = p.ReleasedAt
		}
	}
	for id, d := range c.released {
		out[id] = d
	}
	return out
}

func (h *CollectionHandler) List(w http.ResponseWriter, r *http.Request) {
	packs, err := db.ListCollection(r.Context(), h.pool)
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	released := releaseDates()
	out := make([]listedPack, 0, len(packs))
	for _, p := range packs {
		lp := listedPack{CollectionPack: p}
		if p.MTGStocksID != nil {
			lp.ReleasedAt = released[*p.MTGStocksID]
			lp.Languages = packLanguages(p.Name)
		}
		out = append(out, lp)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func (h *CollectionHandler) Add(w http.ResponseWriter, r *http.Request) {
	var body struct {
		MTGStocksID int      `json:"mtgstocksId"`
		Name        string   `json:"name"`
		SetName     string   `json:"setName"`
		SetCode     string   `json:"setCode"`
		ProductType string   `json:"productType"`
		Quantity    int      `json:"quantity"`
		Weight      float64  `json:"weight"`
		MarketPrice *float64 `json:"marketPrice"`
		// Optional: what was paid, per pack or in total, and when (YYYY-MM-DD, default today).
		PaidPrice   *float64 `json:"paidPrice"`
		PaidTotal   *float64 `json:"paidTotal"`
		Fees        *float64 `json:"fees"` // tax & shipping within the price paid
		PurchasedOn string   `json:"purchasedOn"`
		// Default true. False logs the purchase without adding stock (packs since opened).
		AddToStock *bool `json:"addToStock"`
		// Optional pack language ("ja", "de", …); default the product's own.
		Language string `json:"language"`
		// Gift: the packs were received, not bought. Their value defaults to
		// the market price now.
		Gift bool `json:"gift"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if body.MTGStocksID == 0 || body.ProductType == "" {
		http.Error(w, "mtgstocksId and productType required", http.StatusBadRequest)
		return
	}
	if body.Quantity == 0 {
		body.Quantity = 1
	}
	lang := productLanguage(body.Name)
	if body.Language != "" {
		if !validLanguage(body.Language) {
			http.Error(w, "unknown language", http.StatusBadRequest)
			return
		}
		if !languageAllowed(body.Name, body.Language) {
			http.Error(w, "this product is only in "+languageNames[lang], http.StatusBadRequest)
			return
		}
		lang = body.Language
	}
	// A pack in another language than its product is priced from that
	// language's product or estimated (packPrice): never at the other
	// language's price. With no price sent (a new language row started from
	// the Finance page), it's the catalog's.
	estimated := false
	if src := priceSource(body.MTGStocksID, body.Name, lang); src != body.MTGStocksID || body.MarketPrice == nil {
		price, _ := packPrice(body.MTGStocksID, body.Name, lang, catalogLookup)
		body.MarketPrice, estimated = price.Price, price.Estimated
	}
	if body.Gift && body.PaidPrice == nil && body.PaidTotal == nil {
		if body.MarketPrice == nil {
			http.Error(w, "this pack has no market price: enter what the gift is worth", http.StatusBadRequest)
			return
		}
		body.PaidPrice = body.MarketPrice
	}
	var buy *db.NewPurchase
	msg := validateDate(body.PurchasedOn)
	if msg == "" && (body.PaidPrice != nil || body.PaidTotal != nil) {
		var b db.NewPurchase
		b, msg = checkPurchase(body.Quantity, body.PaidPrice, body.PaidTotal, body.Fees, body.PurchasedOn, body.Gift)
		buy = &b
	}
	if msg != "" {
		http.Error(w, msg, http.StatusBadRequest)
		return
	}
	if body.Weight == 0 {
		body.Weight = 1.0
	}
	stock := body.Quantity
	if body.AddToStock != nil && !*body.AddToStock {
		stock = 0
	}
	newPack := db.NewPack{MTGStocksID: body.MTGStocksID, Name: body.Name, SetName: body.SetName, SetCode: body.SetCode,
		ProductType: body.ProductType, Language: lang, Quantity: stock, Weight: body.Weight, MarketPrice: body.MarketPrice,
		PriceEstimated: estimated, CardsPerPack: lookupCardsPerPack(body.SetCode, body.ProductType)}
	var pack *db.CollectionPack
	var purchase *db.Purchase
	var err error
	if buy != nil {
		pack, purchase, err = db.AddPackWithPurchase(r.Context(), h.pool, newPack, *buy)
	} else {
		pack, err = db.InsertPack(r.Context(), h.pool, newPack)
	}
	if err != nil {
		log.Printf("collection add: %v", err) // details stay in the server log
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	// The pack, plus the purchase when one was logged.
	_ = json.NewEncoder(w).Encode(struct {
		*db.CollectionPack
		Languages []string     `json:"languages,omitempty"`
		Purchase  *db.Purchase `json:"purchase,omitempty"`
	}{pack, packLanguages(pack.Name), purchase})
}

func (h *CollectionHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	var body struct {
		Quantity    *int     `json:"quantity"`
		Weight      *float64 `json:"weight"`
		Notes       *string  `json:"notes"`
		MarketPrice *float64 `json:"marketPrice"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	pack, err := db.UpdatePack(r.Context(), h.pool, id, body.Quantity, body.Weight, body.Notes, nil, body.MarketPrice, nil)
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(pack)
}

// LinkPrice saves an MTGStocks ID for a pack and immediately fetches its price.
func (h *CollectionHandler) LinkPrice(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	var body struct {
		MTGStocksID int `json:"mtgstocksId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.MTGStocksID == 0 {
		http.Error(w, "mtgstocksId required", http.StatusBadRequest)
		return
	}

	packs, err := db.GetPacksByIDs(r.Context(), h.pool, []int{id})
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	if len(packs) == 0 {
		http.Error(w, "pack not found", http.StatusNotFound)
		return
	}
	// The new product's price, or none: never another product's. When
	// MTGStocks can't tell, a re-link to the same product keeps its price.
	price, known := packPrice(body.MTGStocksID, packs[0].Name, packs[0].Language, fetchSealedPrice)
	if !known && packs[0].MTGStocksID != nil && *packs[0].MTGStocksID == body.MTGStocksID {
		price = db.PackPrice{Price: packs[0].MarketPrice, Estimated: packs[0].PriceEstimated}
	}
	if _, err := db.UpdatePack(r.Context(), h.pool, id, nil, nil, nil, &body.MTGStocksID, nil, nil); err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	if err := db.SetPackPrices(r.Context(), h.pool, map[int]db.PackPrice{id: price}); err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	linked, err := db.GetPacksByIDs(r.Context(), h.pool, []int{id})
	if err != nil || len(linked) == 0 {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	pack := &linked[0]
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(pack)
}

// RefreshPrice fetches the current MTGStocks price for a single pack, stores it,
// and returns the updated pack. If the live fetch fails, the stored pack is
// returned unchanged so callers can fall back to the last known price.
func (h *CollectionHandler) RefreshPrice(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	packs, err := db.GetPacksByIDs(r.Context(), h.pool, []int{id})
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	if len(packs) == 0 {
		http.Error(w, "pack not found", http.StatusNotFound)
		return
	}
	pack := &packs[0]
	if pack.MTGStocksID != nil {
		// No price or estimate in the pack's language, or no sales: unpriced.
		// When MTGStocks can't tell, the last price stays.
		price, known := packPrice(*pack.MTGStocksID, pack.Name, pack.Language, fetchSealedPrice)
		if known {
			if err := db.SetPackPrices(r.Context(), h.pool, map[int]db.PackPrice{id: price}); err != nil {
				http.Error(w, "db error", http.StatusInternalServerError)
				return
			}
			pack.MarketPrice, pack.PriceEstimated = price.Price, price.Estimated && price.Price != nil
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(pack)
}

// SetLanguage marks packs as being in another language (body:
// {"language": "ja", "quantity": 2}). Without a quantity the whole row moves,
// its purchases and sales with it; with one, only that many packs of its stock
// move to the row for that language. Returns the row the packs are in now.
func (h *CollectionHandler) SetLanguage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	var body struct {
		Language string `json:"language"`
		Quantity *int   `json:"quantity"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if !validLanguage(body.Language) {
		http.Error(w, "unknown language", http.StatusBadRequest)
		return
	}
	if body.Quantity != nil && *body.Quantity < 1 {
		http.Error(w, "quantity must be at least 1", http.StatusBadRequest)
		return
	}
	packs, err := db.GetPacksByIDs(r.Context(), h.pool, []int{id})
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	if len(packs) == 0 {
		http.Error(w, "pack not found", http.StatusNotFound)
		return
	}
	p := packs[0]
	if p.MTGStocksID != nil && !languageAllowed(p.Name, body.Language) {
		http.Error(w, "this product is only in "+languageNames[productLanguage(p.Name)], http.StatusBadRequest)
		return
	}
	qty := p.Quantity
	if body.Quantity != nil {
		qty = *body.Quantity
	}
	var price db.PackPrice
	if p.MTGStocksID != nil {
		price, _ = packPrice(*p.MTGStocksID, p.Name, body.Language, catalogLookup)
	}
	moved, err := db.MovePackLanguage(r.Context(), h.pool, id, body.Language, qty, price)
	switch {
	case errors.Is(err, db.ErrPackNotFound):
		http.Error(w, "pack not found", http.StatusNotFound)
		return
	case errors.Is(err, db.ErrNotEnoughStock):
		http.Error(w, "not enough packs in stock", http.StatusConflict)
		return
	case err != nil:
		log.Printf("collection language: %v", err)
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(moved)
}

func (h *CollectionHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	if err := db.DeletePack(r.Context(), h.pool, id); err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
