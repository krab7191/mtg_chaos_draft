package db_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"mtg-chaos-draft/db"
	"mtg-chaos-draft/testhelper"
)

func TestAddPackWithPurchase_RecordsPurchase(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	ctx := context.Background()

	pack, p, err := db.AddPackWithPurchase(ctx, pool, db.NewPack{MTGStocksID: 61001, Name: "MH3", SetName: "Modern Horizons 3", SetCode: "MH3", ProductType: "Play Booster", Quantity: 6, Weight: 1.0, MarketPrice: fptr(7.5), CardsPerPack: 14}, db.NewPurchase{Quantity: 6, TotalPrice: 31.5, Fees: 0, PurchasedOn: "2026-10-01"})
	if err != nil {
		t.Fatalf("AddPackWithPurchase: %v", err)
	}
	if pack.Quantity != 6 {
		t.Errorf("quantity: want 6, got %d", pack.Quantity)
	}
	if p.PackID != pack.ID || p.Quantity != 6 || p.TotalPrice != 31.5 || p.UnitPrice != 5.25 {
		t.Errorf("unexpected purchase: %+v", p)
	}
	if p.PurchasedOn != "2026-10-01" || p.SetName != "Modern Horizons 3" || p.ProductType != "Play Booster" {
		t.Errorf("unexpected purchase details: %+v", p)
	}

	// Buying more of the same pack merges stock and adds a second purchase.
	pack, _, err = db.AddPackWithPurchase(ctx, pool, db.NewPack{MTGStocksID: 61001, Name: "MH3", SetName: "Modern Horizons 3", SetCode: "MH3", ProductType: "Play Booster", Quantity: 2, Weight: 1.0, MarketPrice: nil, CardsPerPack: 14}, db.NewPurchase{Quantity: 2, TotalPrice: 6, Fees: 0, PurchasedOn: ""})
	if err != nil {
		t.Fatalf("second AddPackWithPurchase: %v", err)
	}
	if pack.Quantity != 8 {
		t.Errorf("merged quantity: want 8, got %d", pack.Quantity)
	}
	list, err := db.ListPurchases(ctx, pool)
	if err != nil {
		t.Fatalf("ListPurchases: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("want 2 purchases, got %d", len(list))
	}
	// Newest date first; an empty date means today.
	if list[0].PurchasedOn != dbToday(t, pool) {
		t.Errorf("first listed purchase: %+v", list[0])
	}
	if list[0].CurrentPrice == nil || *list[0].CurrentPrice != 7.5 {
		t.Errorf("current price: want 7.5, got %v", list[0].CurrentPrice)
	}
}

func TestAddPackWithPurchase_RollsBackOnBadPurchase(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	ctx := context.Background()

	// Negative prices violate the table's CHECK, so the pack must not be added either.
	if _, _, err := db.AddPackWithPurchase(ctx, pool, db.NewPack{MTGStocksID: 61002, Name: "X", SetName: "X", SetCode: "", ProductType: "Booster", Quantity: 1, Weight: 1.0, MarketPrice: nil, CardsPerPack: 15}, db.NewPurchase{Quantity: 1, TotalPrice: -1, Fees: 0, PurchasedOn: ""}); err == nil {
		t.Fatal("want error for negative price")
	}
	packs, _ := db.ListCollection(ctx, pool)
	if len(packs) != 0 {
		t.Errorf("pack should not be added when the purchase fails, got %d", len(packs))
	}
}

func TestLogPurchase(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	ctx := context.Background()
	pack, err := db.AddPack(ctx, pool, 61003, "DSK", "Duskmourn", "DSK", "Play Booster", 3, 1.0, nil, 14)
	if err != nil {
		t.Fatalf("AddPack: %v", err)
	}

	if _, err := db.LogPurchase(ctx, pool, pack.ID, db.NewPurchase{Quantity: 3, TotalPrice: 4, Fees: 0, PurchasedOn: "2026-09-01"}, false); err != nil {
		t.Fatalf("LogPurchase (backfill): %v", err)
	}
	if _, err := db.LogPurchase(ctx, pool, pack.ID, db.NewPurchase{Quantity: 2, TotalPrice: 4.5, Fees: 0, PurchasedOn: ""}, true); err != nil {
		t.Fatalf("LogPurchase (restock): %v", err)
	}
	packs, _ := db.GetPacksByIDs(ctx, pool, []int{pack.ID})
	if packs[0].Quantity != 5 {
		t.Errorf("quantity: want 5 (3 + 2 restocked), got %d", packs[0].Quantity)
	}

	if _, err := db.LogPurchase(ctx, pool, 999999, db.NewPurchase{Quantity: 1, TotalPrice: 4, Fees: 0, PurchasedOn: ""}, true); !errors.Is(err, db.ErrPackNotFound) {
		t.Errorf("restock missing pack: want ErrPackNotFound, got %v", err)
	}
	if _, err := db.LogPurchase(ctx, pool, 999999, db.NewPurchase{Quantity: 1, TotalPrice: 4, Fees: 0, PurchasedOn: ""}, false); !errors.Is(err, db.ErrPackNotFound) {
		t.Errorf("log missing pack: want ErrPackNotFound, got %v", err)
	}
}

func TestDeletePurchase_AndCascade(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	ctx := context.Background()
	pack, p, err := db.AddPackWithPurchase(ctx, pool, db.NewPack{MTGStocksID: 61004, Name: "BLB", SetName: "Bloomburrow", SetCode: "BLB", ProductType: "Play Booster", Quantity: 1, Weight: 1.0, MarketPrice: nil, CardsPerPack: 14}, db.NewPurchase{Quantity: 1, TotalPrice: 4, Fees: 0, PurchasedOn: ""})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	_, _ = db.LogPurchase(ctx, pool, pack.ID, db.NewPurchase{Quantity: 1, TotalPrice: 4, Fees: 0, PurchasedOn: ""}, false)

	if err := db.DeletePurchase(ctx, pool, p.ID); err != nil {
		t.Fatalf("DeletePurchase: %v", err)
	}
	list, _ := db.ListPurchases(ctx, pool)
	if len(list) != 1 {
		t.Fatalf("want 1 purchase left, got %d", len(list))
	}
	packs, _ := db.GetPacksByIDs(ctx, pool, []int{pack.ID})
	if packs[0].Quantity != 1 {
		t.Errorf("deleting a purchase must not change stock, got %d", packs[0].Quantity)
	}

	// Removing the pack removes its purchases.
	if err := db.DeletePack(ctx, pool, pack.ID); err != nil {
		t.Fatalf("DeletePack: %v", err)
	}
	list, _ = db.ListPurchases(ctx, pool)
	if len(list) != 0 {
		t.Errorf("want purchases removed with their pack, got %d", len(list))
	}
}

func TestUpdatePurchase(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	ctx := context.Background()
	today := time.Now().Format(time.DateOnly)

	pack, p, err := db.AddPackWithPurchase(ctx, pool, db.NewPack{MTGStocksID: 61005, Name: "TDM", SetName: "Tarkir: Dragonstorm", SetCode: "TDM", ProductType: "Play Booster", Quantity: 30, Weight: 1.0, MarketPrice: fptr(5), CardsPerPack: 14}, db.NewPurchase{Quantity: 30, TotalPrice: 130, Fees: 0, PurchasedOn: ""})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	u, err := db.UpdatePurchase(ctx, pool, p.ID, 0, db.NewPurchase{Quantity: 36, TotalPrice: 150, Fees: 12.5, PurchasedOn: "2026-01-15"})
	if err != nil {
		t.Fatalf("UpdatePurchase: %v", err)
	}
	if u.Quantity != 36 || u.TotalPrice != 150 || u.Fees != 12.5 || u.PurchasedOn != "2026-01-15" {
		t.Errorf("unexpected update: %+v", u)
	}
	if u.CurrentPrice == nil || *u.CurrentPrice != 5 {
		t.Errorf("current price: want 5, got %v", u.CurrentPrice)
	}

	packs, _ := db.GetPacksByIDs(ctx, pool, []int{pack.ID})
	if packs[0].Quantity != 30 {
		t.Errorf("editing a purchase must not change stock, got %d", packs[0].Quantity)
	}

	if _, err := db.UpdatePurchase(ctx, pool, 999999, 0, db.NewPurchase{Quantity: 1, TotalPrice: 1, Fees: 0, PurchasedOn: today}); !errors.Is(err, db.ErrPurchaseNotFound) {
		t.Errorf("missing purchase: want ErrPurchaseNotFound, got %v", err)
	}
}

func TestAddPackWithPurchase_WithoutStock(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	ctx := context.Background()

	// Back-filling packs since opened: the pack exists with no stock.
	pack, p, err := db.AddPackWithPurchase(ctx, pool, db.NewPack{MTGStocksID: 61009, Name: "LTR", SetName: "Tales of Middle-earth", SetCode: "LTR", ProductType: "Set Booster", Quantity: 0, Weight: 1.0, MarketPrice: nil, CardsPerPack: 14}, db.NewPurchase{Quantity: 32, TotalPrice: 210.12, Fees: 0, PurchasedOn: "2023-10-06"})
	if err != nil {
		t.Fatalf("AddPackWithPurchase: %v", err)
	}
	if pack.Quantity != 0 || p.Quantity != 32 || p.TotalPrice != 210.12 {
		t.Errorf("want 0 in stock and 32 bought, got stock %d, purchase %+v", pack.Quantity, p)
	}
}

func TestPurchaseKinds(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	ctx := context.Background()
	pack, err := db.AddPack(ctx, pool, 61101, "P", "Set", "", "Play Booster", 0, 1, nil, 14)
	if err != nil {
		t.Fatal(err)
	}
	gift, err := db.AddPurchase(ctx, pool, pack.ID, db.NewPurchase{Kind: db.KindGift, Quantity: 2, TotalPrice: 12})
	if err != nil || gift.Kind != db.KindGift || gift.Language != "en" {
		t.Fatalf("gift: %+v %v", gift, err)
	}
	bought, _ := db.AddPurchase(ctx, pool, pack.ID, db.NewPurchase{Quantity: 1, TotalPrice: 5})
	if bought.Kind != db.KindPurchase {
		t.Errorf("default kind: %q", bought.Kind)
	}
	if k, err := db.PurchaseKind(ctx, pool, gift.ID); err != nil || k != db.KindGift {
		t.Errorf("PurchaseKind: %q %v", k, err)
	}
	if _, err := db.PurchaseKind(ctx, pool, 999999); !errors.Is(err, db.ErrPurchaseNotFound) {
		t.Errorf("missing: %v", err)
	}
	// Updating with no kind keeps it.
	u, err := db.UpdatePurchase(ctx, pool, gift.ID, 0, db.NewPurchase{Quantity: 2, TotalPrice: 13, PurchasedOn: "2026-12-01"})
	if err != nil || u.Kind != db.KindGift || u.PackID != pack.ID {
		t.Errorf("update: %+v %v", u, err)
	}
	if _, err := db.UpdatePurchase(ctx, pool, gift.ID, 999999, db.NewPurchase{Quantity: 2, TotalPrice: 13, PurchasedOn: "2026-12-01"}); !errors.Is(err, db.ErrPackNotFound) {
		t.Errorf("unknown pack: %v", err)
	}
	if _, err := db.AddPurchase(ctx, pool, pack.ID, db.NewPurchase{Kind: "loot", Quantity: 1}); err == nil {
		t.Error("unknown kind should fail the CHECK")
	}
}
