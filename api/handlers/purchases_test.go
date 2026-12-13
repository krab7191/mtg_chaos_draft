package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"mtg-chaos-draft/db"
	"mtg-chaos-draft/handlers"
	"mtg-chaos-draft/testhelper"
)

func postJSON(t *testing.T, h http.HandlerFunc, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
	rr := httptest.NewRecorder()
	h(rr, req)
	return rr
}

func listPurchases(t *testing.T) []db.Purchase {
	t.Helper()
	list, err := db.ListPurchases(context.Background(), testhelper.Pool(t))
	if err != nil {
		t.Fatalf("ListPurchases: %v", err)
	}
	return list
}

func TestCollectionHandler_Add_WithPaidPrice(t *testing.T) {
	testhelper.Truncate(t, testhelper.Pool(t), "collection_packs")
	h := newCollectionHandler(t)

	rr := postJSON(t, h.Add, "/api/collection", map[string]any{
		"mtgstocksId": 62001, "name": "FDN", "setName": "Foundations", "productType": "Play Booster",
		"quantity": 4, "marketPrice": 5.0, "paidPrice": 3.75, "purchasedOn": "2026-11-01",
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("status: want 201, got %d — %s", rr.Code, rr.Body)
	}
	list := listPurchases(t)
	if len(list) != 1 || list[0].UnitPrice != 3.75 || list[0].Quantity != 4 || list[0].PurchasedOn != "2026-11-01" {
		t.Errorf("unexpected purchases: %+v", list)
	}
}

func TestCollectionHandler_Add_WithoutPaidPriceLogsNothing(t *testing.T) {
	testhelper.Truncate(t, testhelper.Pool(t), "collection_packs")
	h := newCollectionHandler(t)
	rr := postJSON(t, h.Add, "/api/collection", map[string]any{
		"mtgstocksId": 62002, "setName": "Foundations", "productType": "Collector Booster",
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("status: want 201, got %d", rr.Code)
	}
	if n := len(listPurchases(t)); n != 0 {
		t.Errorf("want no purchases, got %d", n)
	}
}

func TestCollectionHandler_Add_RejectsBadPurchase(t *testing.T) {
	h := newCollectionHandler(t)
	future := time.Now().AddDate(0, 0, 5).Format(time.DateOnly)
	for name, extra := range map[string]map[string]any{
		"negative price": {"paidPrice": -1},
		"bad date":       {"paidPrice": 1, "purchasedOn": "11/01/2026"},
		"future date":    {"paidPrice": 1, "purchasedOn": future},
	} {
		t.Run(name, func(t *testing.T) {
			body := map[string]any{"mtgstocksId": 62003, "productType": "Play Booster"}
			for k, v := range extra {
				body[k] = v
			}
			if rr := postJSON(t, h.Add, "/api/collection", body); rr.Code != http.StatusBadRequest {
				t.Errorf("want 400, got %d", rr.Code)
			}
		})
	}
}

func TestPurchaseHandler_CreateListDelete(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	pack := addTestPack(t, 62004, "OTJ", "Outlaws of Thunder Junction", "Play Booster", 2)
	h := handlers.NewPurchaseHandler(pool)

	rr := postJSON(t, h.Create, "/api/purchases", map[string]any{
		"packId": pack.ID, "quantity": 3, "paidPrice": 4.0, "addToStock": true,
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("create: want 201, got %d — %s", rr.Code, rr.Body)
	}
	var created db.Purchase
	_ = json.NewDecoder(rr.Body).Decode(&created)
	packs, _ := db.GetPacksByIDs(context.Background(), pool, []int{pack.ID})
	if packs[0].Quantity != 5 {
		t.Errorf("addToStock: want quantity 5, got %d", packs[0].Quantity)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/purchases", nil)
	lr := httptest.NewRecorder()
	h.List(lr, req)
	var list []db.Purchase
	_ = json.NewDecoder(lr.Body).Decode(&list)
	if lr.Code != http.StatusOK || len(list) != 1 || list[0].ID != created.ID {
		t.Fatalf("list: %d %+v", lr.Code, list)
	}

	dreq := httptest.NewRequest(http.MethodDelete, "/api/purchases/x", nil)
	dreq.SetPathValue("id", itoa(created.ID))
	dr := httptest.NewRecorder()
	h.Delete(dr, dreq)
	if dr.Code != http.StatusNoContent {
		t.Errorf("delete: want 204, got %d", dr.Code)
	}
	if n := len(listPurchases(t)); n != 0 {
		t.Errorf("want 0 purchases after delete, got %d", n)
	}
}

func TestPurchaseHandler_List_Empty(t *testing.T) {
	testhelper.Truncate(t, testhelper.Pool(t), "collection_packs")
	h := handlers.NewPurchaseHandler(testhelper.Pool(t))
	rr := httptest.NewRecorder()
	h.List(rr, httptest.NewRequest(http.MethodGet, "/api/purchases", nil))
	if body := bytes.TrimSpace(rr.Body.Bytes()); string(body) != "[]" {
		t.Errorf("want [], got %s", body)
	}
}

func TestPurchaseHandler_Create_Invalid(t *testing.T) {
	h := handlers.NewPurchaseHandler(testhelper.Pool(t))
	cases := map[string]map[string]any{
		"missing price": {"packId": 1, "quantity": 1},
		"both prices":   {"packId": 1, "quantity": 1, "paidPrice": 1, "paidTotal": 1},
		"negative fees": {"packId": 1, "quantity": 1, "paidTotal": 1, "fees": -1},
		"missing pack":  {"quantity": 1, "paidPrice": 1},
		"zero quantity": {"packId": 1, "paidPrice": 1},
		"bad date":      {"packId": 1, "quantity": 1, "paidPrice": 1, "purchasedOn": "yesterday"},
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if rr := postJSON(t, h.Create, "/api/purchases", body); rr.Code != http.StatusBadRequest {
				t.Errorf("want 400, got %d", rr.Code)
			}
		})
	}
	req := httptest.NewRequest(http.MethodPost, "/api/purchases", bytes.NewReader([]byte("{")))
	rr := httptest.NewRecorder()
	h.Create(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("bad json: want 400, got %d", rr.Code)
	}
}

// The limits themselves are allowed: a $0 purchase (a gift) and fees that
// are the whole total.
func TestPurchaseHandler_Create_Limits(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	pack := addTestPack(t, 62010, "OTJ", "Outlaws of Thunder Junction", "Play Booster", 2)
	h := handlers.NewPurchaseHandler(pool)
	for name, tc := range map[string]struct {
		body map[string]any
		want int
	}{
		"zero total":          {map[string]any{"paidTotal": 0}, http.StatusCreated},
		"zero per pack":       {map[string]any{"paidPrice": 0}, http.StatusCreated},
		"zero fees":           {map[string]any{"paidTotal": 10, "fees": 0}, http.StatusCreated},
		"fees are the total":  {map[string]any{"paidTotal": 10, "fees": 10}, http.StatusCreated},
		"fees over the total": {map[string]any{"paidTotal": 10, "fees": 10.01}, http.StatusBadRequest},
		"negative per pack":   {map[string]any{"paidPrice": -0.01}, http.StatusBadRequest},
		"negative total":      {map[string]any{"paidTotal": -0.01}, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			body := map[string]any{"packId": pack.ID, "quantity": 2}
			for k, v := range tc.body {
				body[k] = v
			}
			if rr := postJSON(t, h.Create, "/api/purchases", body); rr.Code != tc.want {
				t.Errorf("want %d, got %d — %s", tc.want, rr.Code, rr.Body)
			}
		})
	}
}

func TestPurchaseHandler_Create_UnknownPack(t *testing.T) {
	h := handlers.NewPurchaseHandler(testhelper.Pool(t))
	rr := postJSON(t, h.Create, "/api/purchases", map[string]any{"packId": 999999, "quantity": 1, "paidPrice": 1})
	if rr.Code != http.StatusNotFound {
		t.Errorf("want 404, got %d", rr.Code)
	}
}

func TestPurchaseHandler_Delete_BadID(t *testing.T) {
	h := handlers.NewPurchaseHandler(testhelper.Pool(t))
	req := httptest.NewRequest(http.MethodDelete, "/api/purchases/x", nil)
	req.SetPathValue("id", "x")
	rr := httptest.NewRecorder()
	h.Delete(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("want 400, got %d", rr.Code)
	}
}

func TestCollectionHandler_Add_WithPaidTotal(t *testing.T) {
	testhelper.Truncate(t, testhelper.Pool(t), "collection_packs")
	h := newCollectionHandler(t)
	rr := postJSON(t, h.Add, "/api/collection", map[string]any{
		"mtgstocksId": 62006, "setName": "Edge of Eternities", "productType": "Play Booster",
		"quantity": 30, "paidTotal": 132.18, "fees": 10.68,
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("status: want 201, got %d — %s", rr.Code, rr.Body)
	}
	list := listPurchases(t)
	// The total is kept exactly; the per-pack price is derived from it.
	if len(list) != 1 || list[0].TotalPrice != 132.18 || list[0].Fees != 10.68 || list[0].Quantity != 30 {
		t.Fatalf("unexpected purchases: %+v", list)
	}
	if got := list[0].UnitPrice; got < 4.4059 || got > 4.4061 {
		t.Errorf("unit price: want ~4.406, got %v", got)
	}
}

func TestCollectionHandler_Add_RejectsPriceAndTotal(t *testing.T) {
	h := newCollectionHandler(t)
	for name, body := range map[string]map[string]any{
		"both":            {"paidPrice": 1, "paidTotal": 30},
		"negative total":  {"paidTotal": -5},
		"fees over total": {"paidTotal": 5, "fees": 6},
	} {
		t.Run(name, func(t *testing.T) {
			body["mtgstocksId"] = 62007
			body["productType"] = "Play Booster"
			if rr := postJSON(t, h.Add, "/api/collection", body); rr.Code != http.StatusBadRequest {
				t.Errorf("want 400, got %d", rr.Code)
			}
		})
	}
}

func putJSON(t *testing.T, h http.HandlerFunc, id string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var b []byte
	if s, ok := body.(string); ok {
		b = []byte(s)
	} else {
		b, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(http.MethodPut, "/api/purchases/"+id, bytes.NewReader(b))
	req.SetPathValue("id", id)
	rr := httptest.NewRecorder()
	h(rr, req)
	return rr
}

func TestPurchaseHandler_Update(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	pack := addTestPack(t, 62008, "SPM", "Marvel's Spider-Man", "Play Booster", 30)
	created, err := db.LogPurchase(context.Background(), pool, pack.ID, db.NewPurchase{Quantity: 30, TotalPrice: 130, Fees: 0, PurchasedOn: "2026-11-01"}, false)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	h := handlers.NewPurchaseHandler(pool)

	rr := putJSON(t, h.Update, itoa(created.ID), map[string]any{"quantity": 30, "paidTotal": 132.18, "fees": 9.5, "purchasedOn": "2026-11-02"})
	if rr.Code != http.StatusOK {
		t.Fatalf("update: want 200, got %d — %s", rr.Code, rr.Body)
	}
	var got db.Purchase
	_ = json.NewDecoder(rr.Body).Decode(&got)
	if got.TotalPrice != 132.18 || got.Fees != 9.5 || got.PurchasedOn != "2026-11-02" {
		t.Errorf("unexpected update: %+v", got)
	}

	// Per-pack price works too.
	rr = putJSON(t, h.Update, itoa(created.ID), map[string]any{"quantity": 2, "paidPrice": 4.5, "purchasedOn": "2026-11-02"})
	_ = json.NewDecoder(rr.Body).Decode(&got)
	if rr.Code != http.StatusOK || got.TotalPrice != 9 {
		t.Errorf("per-pack update: %d %+v", rr.Code, got)
	}
}

func TestPurchaseHandler_Update_Invalid(t *testing.T) {
	h := handlers.NewPurchaseHandler(testhelper.Pool(t))
	cases := map[string]struct {
		id   string
		body any
		want int
	}{
		"bad id":       {"x", map[string]any{}, http.StatusBadRequest},
		"bad json":     {"1", "{", http.StatusBadRequest},
		"no price":     {"1", map[string]any{"quantity": 1, "purchasedOn": "2026-11-01"}, http.StatusBadRequest},
		"no date":      {"1", map[string]any{"quantity": 1, "paidTotal": 1}, http.StatusBadRequest},
		"no quantity":  {"1", map[string]any{"paidTotal": 1, "purchasedOn": "2026-11-01"}, http.StatusBadRequest},
		"fees > total": {"1", map[string]any{"quantity": 1, "paidTotal": 1, "fees": 2, "purchasedOn": "2026-11-01"}, http.StatusBadRequest},
		"not found":    {"999999", map[string]any{"quantity": 1, "paidTotal": 1, "purchasedOn": "2026-11-01"}, http.StatusNotFound},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if rr := putJSON(t, h.Update, tc.id, tc.body); rr.Code != tc.want {
				t.Errorf("want %d, got %d", tc.want, rr.Code)
			}
		})
	}
}

func TestCollectionHandler_Add_PurchaseWithoutStock(t *testing.T) {
	testhelper.Truncate(t, testhelper.Pool(t), "collection_packs")
	h := newCollectionHandler(t)
	rr := postJSON(t, h.Add, "/api/collection", map[string]any{
		"mtgstocksId": 62010, "setName": "Homelands", "productType": "Booster Pack",
		"quantity": 4, "paidTotal": 55.92, "fees": 5.92, "purchasedOn": "2026-03-29", "addToStock": false,
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("status: want 201, got %d — %s", rr.Code, rr.Body)
	}
	var got struct {
		db.CollectionPack
		Purchase *db.Purchase `json:"purchase"`
	}
	if err := json.NewDecoder(rr.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Quantity != 0 || got.Purchase == nil || got.Purchase.Quantity != 4 || got.Purchase.PackID != got.ID {
		t.Errorf("want pack with no stock and a 4-pack purchase, got %+v / %+v", got.CollectionPack, got.Purchase)
	}
}

func TestCollectionHandler_Add_NoPurchaseInResponseWithoutPrice(t *testing.T) {
	testhelper.Truncate(t, testhelper.Pool(t), "collection_packs")
	h := newCollectionHandler(t)
	rr := postJSON(t, h.Add, "/api/collection", map[string]any{
		"mtgstocksId": 62011, "setName": "Chronicles", "productType": "Booster Pack", "quantity": 2,
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("status: want 201, got %d", rr.Code)
	}
	var got map[string]any
	_ = json.NewDecoder(rr.Body).Decode(&got)
	if _, ok := got["purchase"]; ok || got["quantity"] != float64(2) {
		t.Errorf("unexpected response: %v", got)
	}
}

func TestPurchaseHandler_Gift(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	ctx := context.Background()
	price := 6.5
	pack, err := db.AddPack(ctx, pool, 62101, "Play Booster Pack", "Duskmourn", "DSK", "Play Booster", 0, 1, &price, 14)
	if err != nil {
		t.Fatal(err)
	}
	h := handlers.NewPurchaseHandler(pool)

	// No value given: the market price now.
	rr := postJSON(t, h.Create, "/api/purchases", map[string]any{
		"packId": pack.ID, "quantity": 2, "gift": true, "addToStock": true, "purchasedOn": "2026-12-01",
	})
	var gift db.Purchase
	_ = json.NewDecoder(rr.Body).Decode(&gift)
	if rr.Code != http.StatusCreated || gift.Kind != db.KindGift || gift.TotalPrice != 13 || gift.Fees != 0 {
		t.Fatalf("gift: %d %+v", rr.Code, gift)
	}

	// Editing keeps it a gift, so tax & shipping are refused.
	if rr := putJSON(t, h.Update, itoa(gift.ID), map[string]any{
		"quantity": 2, "paidTotal": 14, "fees": 1, "purchasedOn": "2026-12-01",
	}); rr.Code != http.StatusBadRequest {
		t.Errorf("gift with fees: want 400, got %d", rr.Code)
	}
	rr = putJSON(t, h.Update, itoa(gift.ID), map[string]any{"quantity": 2, "paidTotal": 14, "purchasedOn": "2026-12-01"})
	var got db.Purchase
	_ = json.NewDecoder(rr.Body).Decode(&got)
	if rr.Code != http.StatusOK || got.Kind != db.KindGift || got.TotalPrice != 14 {
		t.Errorf("gift update: %d %+v", rr.Code, got)
	}
	// It can be turned into a purchase, and moved to another pack.
	other, _ := db.InsertPack(ctx, pool, db.NewPack{MTGStocksID: 62101, Name: "Play Booster Pack", SetName: "Duskmourn",
		ProductType: "Play Booster", Language: "ja", Weight: 1, CardsPerPack: 14})
	rr = putJSON(t, h.Update, itoa(gift.ID), map[string]any{
		"quantity": 2, "paidTotal": 10, "fees": 1, "purchasedOn": "2026-12-01", "kind": "purchase", "packId": other.ID,
	})
	_ = json.NewDecoder(rr.Body).Decode(&got)
	if rr.Code != http.StatusOK || got.Kind != db.KindPurchase || got.PackID != other.ID || got.Language != "ja" || got.Fees != 1 {
		t.Errorf("to purchase, moved: %d %+v", rr.Code, got)
	}

	bad := map[string]struct {
		id   string
		body any
		want int
	}{
		"bad kind":     {itoa(gift.ID), map[string]any{"quantity": 1, "paidTotal": 1, "purchasedOn": "2026-12-01", "kind": "loot"}, http.StatusBadRequest},
		"unknown pack": {itoa(gift.ID), map[string]any{"quantity": 1, "paidTotal": 1, "purchasedOn": "2026-12-01", "packId": 999999}, http.StatusNotFound},
	}
	for name, tc := range bad {
		if rr := putJSON(t, h.Update, tc.id, tc.body); rr.Code != tc.want {
			t.Errorf("%s: want %d, got %d", name, tc.want, rr.Code)
		}
	}

	// No market price and no value: refused.
	unpriced, _ := db.AddPack(ctx, pool, 62102, "X", "X", "", "Play Booster", 0, 1, nil, 14)
	if rr := postJSON(t, h.Create, "/api/purchases", map[string]any{"packId": unpriced.ID, "quantity": 1, "gift": true}); rr.Code != http.StatusBadRequest {
		t.Errorf("unpriced gift: want 400, got %d", rr.Code)
	}
	if rr := postJSON(t, h.Create, "/api/purchases", map[string]any{"packId": 999999, "quantity": 1, "gift": true}); rr.Code != http.StatusNotFound {
		t.Errorf("gift of unknown pack: want 404, got %d", rr.Code)
	}
	if rr := postJSON(t, h.Create, "/api/purchases", map[string]any{"packId": unpriced.ID, "quantity": 1, "gift": true, "paidTotal": 3, "fees": 1}); rr.Code != http.StatusBadRequest {
		t.Errorf("gift with fees: want 400, got %d", rr.Code)
	}
}
