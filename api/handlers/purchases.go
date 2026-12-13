package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"mtg-chaos-draft/db"

	"github.com/jackc/pgx/v5/pgxpool"
)

// PurchaseHandler records what was paid for packs.
type PurchaseHandler struct {
	pool *pgxpool.Pool
}

func NewPurchaseHandler(pool *pgxpool.Pool) *PurchaseHandler {
	return &PurchaseHandler{pool: pool}
}

// paidTotal works out the total paid from either the per-pack price or the
// total (a display bought for one price). It returns nil when neither is set,
// and a message for the client when the input is invalid.
func paidTotal(perPack, total *float64, quantity int) (*float64, string) {
	return resolveTotal(perPack, total, quantity, "paidPrice", "paidTotal")
}

// resolveTotal turns a per-pack price or a total (named perName / totalName
// in the request) into the total for quantity packs.
func resolveTotal(perPack, total *float64, quantity int, perName, totalName string) (*float64, string) {
	switch {
	case perPack != nil && total != nil:
		return nil, "send " + perName + " or " + totalName + ", not both"
	case total != nil:
		if *total < 0 {
			return nil, totalName + " must not be negative"
		}
		return total, ""
	case perPack != nil:
		if *perPack < 0 {
			return nil, perName + " must not be negative"
		}
		t := *perPack * float64(quantity)
		return &t, ""
	}
	return nil, ""
}

// validateDate checks an optional purchase date, returning a message for the
// client, or "" when it's fine.
func validateDate(purchasedOn string) string {
	if purchasedOn == "" {
		return ""
	}
	d, err := time.Parse(time.DateOnly, purchasedOn)
	if err != nil {
		return "purchasedOn must be YYYY-MM-DD"
	}
	// Allow a day of slack for clients ahead of the server's timezone.
	if d.After(time.Now().AddDate(0, 0, 1)) {
		return "purchasedOn is in the future"
	}
	return ""
}

func (h *PurchaseHandler) List(w http.ResponseWriter, r *http.Request) {
	purchases, err := db.ListPurchases(r.Context(), h.pool)
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	if purchases == nil {
		purchases = []db.Purchase{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(purchases)
}

// Create logs a purchase of a pack already in the collection.
func (h *PurchaseHandler) Create(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PackID      int      `json:"packId"`
		Quantity    int      `json:"quantity"`
		PaidPrice   *float64 `json:"paidPrice"` // per pack (a gift: its value)
		PaidTotal   *float64 `json:"paidTotal"` // for all packs
		Fees        *float64 `json:"fees"`      // tax & shipping within the total
		PurchasedOn string   `json:"purchasedOn"`
		AddToStock  bool     `json:"addToStock"`
		// Gift: received, not bought. Without a value it's the pack's market price now.
		Gift bool `json:"gift"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	msg := ""
	if body.PackID == 0 {
		msg = "packId required"
	}
	if msg == "" && body.Gift && body.PaidPrice == nil && body.PaidTotal == nil {
		packs, err := db.GetPacksByIDs(r.Context(), h.pool, []int{body.PackID})
		if err != nil {
			http.Error(w, "db error", http.StatusInternalServerError)
			return
		}
		if len(packs) == 0 {
			http.Error(w, "pack not found", http.StatusNotFound)
			return
		}
		body.PaidPrice = packs[0].MarketPrice
		if body.PaidPrice == nil {
			msg = "this pack has no market price: enter what the gift is worth"
		}
	}
	var b db.NewPurchase
	if msg == "" {
		b, msg = checkPurchase(body.Quantity, body.PaidPrice, body.PaidTotal, body.Fees, body.PurchasedOn, body.Gift)
	}
	if msg != "" {
		http.Error(w, msg, http.StatusBadRequest)
		return
	}
	p, err := db.LogPurchase(r.Context(), h.pool, body.PackID, b, body.AddToStock)
	if errors.Is(err, db.ErrPackNotFound) {
		http.Error(w, "pack not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(p)
}

func checkFees(fees *float64, total float64) (float64, string) {
	if fees == nil {
		return 0, ""
	}
	if *fees < 0 {
		return 0, "fees must not be negative"
	}
	if *fees > total {
		return 0, "fees can't be more than the total paid"
	}
	return *fees, ""
}

// checkPurchase validates a purchase, or a gift (whose price is its value at
// market, with no tax or shipping), and returns it or a message for the client.
func checkPurchase(quantity int, perPack, total, fees *float64, purchasedOn string, gift bool) (db.NewPurchase, string) {
	if quantity <= 0 {
		return db.NewPurchase{}, "quantity must be at least 1"
	}
	t, msg := paidTotal(perPack, total, quantity)
	if msg != "" {
		return db.NewPurchase{}, msg
	}
	if t == nil {
		return db.NewPurchase{}, "paidPrice or paidTotal required"
	}
	if msg := validateDate(purchasedOn); msg != "" {
		return db.NewPurchase{}, msg
	}
	b := db.NewPurchase{Kind: db.KindPurchase, Quantity: quantity, TotalPrice: *t, PurchasedOn: purchasedOn}
	if gift {
		if fees != nil && *fees != 0 {
			return db.NewPurchase{}, "a gift has no tax or shipping"
		}
		b.Kind = db.KindGift
		return b, ""
	}
	b.Fees, msg = checkFees(fees, *t)
	return b, msg
}

func (h *PurchaseHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	var body struct {
		Quantity    int      `json:"quantity"`
		PaidPrice   *float64 `json:"paidPrice"`
		PaidTotal   *float64 `json:"paidTotal"`
		Fees        *float64 `json:"fees"`
		PurchasedOn string   `json:"purchasedOn"`
		// Optional: "purchase" or "gift"; empty keeps the kind.
		Kind string `json:"kind"`
		// Optional: move the purchase to another collection pack (e.g. the
		// same product in another language).
		PackID int `json:"packId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	msg := ""
	if body.Kind != "" && body.Kind != db.KindPurchase && body.Kind != db.KindGift {
		msg = "kind must be purchase or gift"
	}
	var b db.NewPurchase
	if msg == "" {
		b, msg = checkPurchase(body.Quantity, body.PaidPrice, body.PaidTotal, body.Fees, body.PurchasedOn, body.Kind == db.KindGift)
	}
	if msg == "" && body.PurchasedOn == "" {
		msg = "purchasedOn required"
	}
	if msg != "" {
		http.Error(w, msg, http.StatusBadRequest)
		return
	}
	if body.Kind == "" {
		// The kind stays: a gift can't gain tax & shipping.
		b.Kind, err = db.PurchaseKind(r.Context(), h.pool, id)
		if errors.Is(err, db.ErrPurchaseNotFound) {
			http.Error(w, "purchase not found", http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, "db error", http.StatusInternalServerError)
			return
		}
		if b.Kind == db.KindGift && b.Fees != 0 {
			http.Error(w, "a gift has no tax or shipping", http.StatusBadRequest)
			return
		}
	}
	p, err := db.UpdatePurchase(r.Context(), h.pool, id, body.PackID, b)
	if errors.Is(err, db.ErrPurchaseNotFound) {
		http.Error(w, "purchase not found", http.StatusNotFound)
		return
	}
	if errors.Is(err, db.ErrPackNotFound) {
		http.Error(w, "pack not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(p)
}

func (h *PurchaseHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	if err := db.DeletePurchase(r.Context(), h.pool, id); err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
