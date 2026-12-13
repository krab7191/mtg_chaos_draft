package db_test

import (
	"context"
	"testing"

	"mtg-chaos-draft/db"
	"mtg-chaos-draft/testhelper"
)

func fptr(v float64) *float64 { return &v }

func TestListCollection_Empty(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")

	packs, err := db.ListCollection(context.Background(), pool)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(packs) != 0 {
		t.Errorf("want 0 packs, got %d", len(packs))
	}
}

func TestAddPack_AndList(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	ctx := context.Background()

	pack, err := db.AddPack(ctx, pool, 11111, "Dominaria", "Dominaria United", "", "draft_booster", 3, 1.5, fptr(12.99), 15)
	if err != nil {
		t.Fatalf("AddPack: %v", err)
	}
	if pack.Name != "Dominaria" {
		t.Errorf("name: want %q, got %q", "Dominaria", pack.Name)
	}
	if pack.Quantity != 3 {
		t.Errorf("quantity: want 3, got %d", pack.Quantity)
	}
	if pack.MarketPrice == nil || *pack.MarketPrice != 12.99 {
		t.Errorf("market price: want 12.99, got %v", pack.MarketPrice)
	}

	packs, err := db.ListCollection(ctx, pool)
	if err != nil {
		t.Fatalf("ListCollection: %v", err)
	}
	if len(packs) != 1 || packs[0].ID != pack.ID {
		t.Errorf("want 1 pack with id %d, got %v", pack.ID, packs)
	}
}

func TestAddPack_ConflictIncrementsQuantity(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	ctx := context.Background()

	_, err := db.AddPack(ctx, pool, 22222, "Kamigawa", "Kamigawa: Neon Dynasty", "", "draft_booster", 2, 1.0, nil, 15)
	if err != nil {
		t.Fatalf("first AddPack: %v", err)
	}
	pack, err := db.AddPack(ctx, pool, 22222, "Kamigawa", "Kamigawa: Neon Dynasty", "", "draft_booster", 3, 1.0, nil, 15)
	if err != nil {
		t.Fatalf("second AddPack (conflict): %v", err)
	}
	if pack.Quantity != 5 {
		t.Errorf("quantity after conflict: want 5, got %d", pack.Quantity)
	}
}

func TestAddPack_NilPrice(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")

	pack, err := db.AddPack(context.Background(), pool, 33333, "Innistrad", "Innistrad: Crimson Vow", "", "set_booster", 1, 1.0, nil, 15)
	if err != nil {
		t.Fatalf("AddPack: %v", err)
	}
	if pack.MarketPrice != nil {
		t.Errorf("want nil market price, got %v", pack.MarketPrice)
	}
}

func TestUpdatePack_Quantity(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	ctx := context.Background()

	orig, err := db.AddPack(ctx, pool, 44444, "Strixhaven", "Strixhaven", "", "draft_booster", 4, 1.0, nil, 15)
	if err != nil {
		t.Fatalf("AddPack: %v", err)
	}
	qty := 7
	updated, err := db.UpdatePack(ctx, pool, orig.ID, &qty, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("UpdatePack: %v", err)
	}
	if updated.Quantity != 7 {
		t.Errorf("quantity: want 7, got %d", updated.Quantity)
	}
}

func TestUpdatePack_Notes(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	ctx := context.Background()

	orig, err := db.AddPack(ctx, pool, 55555, "Zendikar", "Zendikar Rising", "", "play_booster", 1, 1.0, nil, 15)
	if err != nil {
		t.Fatalf("AddPack: %v", err)
	}
	notes := "gift for friday night"
	updated, err := db.UpdatePack(ctx, pool, orig.ID, nil, nil, &notes, nil, nil, nil)
	if err != nil {
		t.Fatalf("UpdatePack: %v", err)
	}
	if updated.Notes != notes {
		t.Errorf("notes: want %q, got %q", notes, updated.Notes)
	}
}

func TestDeletePack(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	ctx := context.Background()

	pack, err := db.AddPack(ctx, pool, 66666, "Theros", "Theros Beyond Death", "", "collector_booster", 1, 1.0, nil, 15)
	if err != nil {
		t.Fatalf("AddPack: %v", err)
	}
	if err := db.DeletePack(ctx, pool, pack.ID); err != nil {
		t.Fatalf("DeletePack: %v", err)
	}
	packs, _ := db.ListCollection(ctx, pool)
	if len(packs) != 0 {
		t.Errorf("want 0 packs after delete, got %d", len(packs))
	}
}

func TestGetPacksByIDs(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	ctx := context.Background()

	p1, _ := db.AddPack(ctx, pool, 77771, "Set A", "Set A", "", "draft_booster", 1, 1.0, nil, 15)
	p2, _ := db.AddPack(ctx, pool, 77772, "Set B", "Set B", "", "draft_booster", 1, 1.0, nil, 15)
	_, _ = db.AddPack(ctx, pool, 77773, "Set C", "Set C", "", "draft_booster", 1, 1.0, nil, 15)

	packs, err := db.GetPacksByIDs(ctx, pool, []int{p1.ID, p2.ID})
	if err != nil {
		t.Fatalf("GetPacksByIDs: %v", err)
	}
	if len(packs) != 2 {
		t.Errorf("want 2 packs, got %d", len(packs))
	}
}

func TestGetPacksByIDs_Empty(t *testing.T) {
	pool := testhelper.Pool(t)
	packs, err := db.GetPacksByIDs(context.Background(), pool, []int{})
	if err != nil {
		t.Fatalf("GetPacksByIDs: %v", err)
	}
	if len(packs) != 0 {
		t.Errorf("want 0 packs, got %d", len(packs))
	}
}

func TestSetPackPrices(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	ctx := context.Background()

	pack, _ := db.AddPack(ctx, pool, 88888, "Eldraine", "Throne of Eldraine", "", "draft_booster", 1, 1.0, nil, 15)

	if err := db.SetPackPrices(ctx, pool, map[int]db.PackPrice{pack.ID: {Price: fptr(24.99)}}); err != nil {
		t.Fatalf("SetPackPrices: %v", err)
	}
	packs, _ := db.GetPacksByIDs(ctx, pool, []int{pack.ID})
	if len(packs) == 0 || packs[0].MarketPrice == nil || *packs[0].MarketPrice != 24.99 {
		t.Errorf("price not updated, got: %v", packs)
	}
	// nil clears a price (no validated price in the pack's language).
	if err := db.SetPackPrices(ctx, pool, map[int]db.PackPrice{pack.ID: {}}); err != nil {
		t.Fatalf("SetPackPrices nil: %v", err)
	}
	packs, _ = db.GetPacksByIDs(ctx, pool, []int{pack.ID})
	if packs[0].MarketPrice != nil {
		t.Errorf("price not cleared: %v", *packs[0].MarketPrice)
	}
}

func TestSetPackPrices_EmptyMap(t *testing.T) {
	pool := testhelper.Pool(t)
	if err := db.SetPackPrices(context.Background(), pool, map[int]db.PackPrice{}); err != nil {
		t.Errorf("SetPackPrices with empty map: %v", err)
	}
}

// An estimated price is flagged until a real one replaces it: a sales price,
// or one typed in. Purchases show the flag with the pack's current price.
func TestPriceEstimated(t *testing.T) {
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	ctx := context.Background()
	get := func(id int) db.CollectionPack {
		packs, err := db.GetPacksByIDs(ctx, pool, []int{id})
		if err != nil || len(packs) != 1 {
			t.Fatalf("pack %d: %v %v", id, packs, err)
		}
		return packs[0]
	}

	pack, err := db.InsertPack(ctx, pool, db.NewPack{MTGStocksID: 77701, Name: "Booster Pack", SetName: "Ixalan",
		ProductType: "Booster", Language: "fr", Quantity: 2, Weight: 1, MarketPrice: fptr(4.15), PriceEstimated: true})
	if err != nil || !pack.PriceEstimated {
		t.Fatalf("insert: %+v %v", pack, err)
	}
	// No price, nothing to flag.
	bare, _ := db.InsertPack(ctx, pool, db.NewPack{MTGStocksID: 77702, Name: "Booster Pack", SetName: "Ixalan",
		ProductType: "Booster", Language: "ja", Quantity: 1, Weight: 1, PriceEstimated: true})
	if bare.PriceEstimated {
		t.Errorf("no price is no estimate: %+v", bare)
	}

	buy, err := db.LogPurchase(ctx, pool, pack.ID, db.NewPurchase{Quantity: 2, TotalPrice: 9.63}, false)
	if err != nil || buy.CurrentPrice == nil || !buy.CurrentEstimated {
		t.Errorf("purchase shows the estimate: %+v %v", buy, err)
	}

	// A sales price replaces the estimate; an estimate with no price is none.
	_ = db.SetPackPrices(ctx, pool, map[int]db.PackPrice{pack.ID: {Price: fptr(4.5)}})
	if p := get(pack.ID); p.PriceEstimated {
		t.Errorf("sales price: %+v", p)
	}
	_ = db.SetPackPrices(ctx, pool, map[int]db.PackPrice{pack.ID: {Estimated: true}})
	if p := get(pack.ID); p.PriceEstimated || p.MarketPrice != nil {
		t.Errorf("cleared: %+v", p)
	}
	_ = db.SetPackPrices(ctx, pool, map[int]db.PackPrice{pack.ID: {Price: fptr(4.15), Estimated: true}})

	// Editing the notes keeps the estimate; typing a price ends it.
	if p, _ := db.UpdatePack(ctx, pool, pack.ID, nil, nil, sptr("x"), nil, nil, nil); !p.PriceEstimated {
		t.Errorf("notes edit: %+v", p)
	}
	if p, _ := db.UpdatePack(ctx, pool, pack.ID, nil, nil, nil, nil, fptr(5), nil); p.PriceEstimated || *p.MarketPrice != 5 {
		t.Errorf("typed price: %+v", p)
	}

	// Moving packs to another language takes that language's price and flag,
	// on every path: relabelled, split off, or merged into its row.
	moved, err := db.MovePackLanguage(ctx, pool, pack.ID, "ja", 1, db.PackPrice{Price: fptr(3.32), Estimated: true})
	if err != nil || !moved.PriceEstimated || moved.ID == pack.ID {
		t.Errorf("split off: %+v %v", moved, err)
	}
	merged, err := db.MovePackLanguage(ctx, pool, pack.ID, "ja", 1, db.PackPrice{Price: fptr(3.4)})
	if err != nil || merged.PriceEstimated || merged.ID != moved.ID || merged.Quantity != 2 {
		t.Errorf("merged, sales price: %+v %v", merged, err)
	}
	empty, _ := db.InsertPack(ctx, pool, db.NewPack{MTGStocksID: 77703, Name: "Booster Pack", SetName: "Ixalan",
		ProductType: "Booster", Quantity: 1, Weight: 1})
	relabel, err := db.MovePackLanguage(ctx, pool, empty.ID, "es", 1, db.PackPrice{Price: fptr(6), Estimated: true})
	if err != nil || relabel.ID != empty.ID || !relabel.PriceEstimated {
		t.Errorf("relabel: %+v %v", relabel, err)
	}
}

func sptr(s string) *string { return &s }
