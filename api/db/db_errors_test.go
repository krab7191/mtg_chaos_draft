package db_test

import (
	"context"
	"os"
	"testing"
	"time"

	"mtg-chaos-draft/db"

	"github.com/jackc/pgx/v5/pgxpool"
)

// TestDB_DatabaseDown: every query function reports an error (rather than
// panicking or returning empty success) when Postgres is unavailable.
func TestDB_DatabaseDown(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	pool.Close()
	ctx := context.Background()
	price := 1.0
	qty := 1

	errOnly := func(_ any, err error) error { return err }
	errOnly3 := func(_, _ any, err error) error { return err }

	cases := map[string]func() error{
		"SaveCatalog": func() error {
			return db.SaveCatalog(ctx, pool, db.SavedCatalog{Body: []byte("[]"), FetchedAt: time.Now(), Source: "live"})
		},
		"LoadCatalog":      func() error { return errOnly(db.LoadCatalog(ctx, pool)) },
		"ListCollection":   func() error { return errOnly(db.ListCollection(ctx, pool)) },
		"AddPack":          func() error { return errOnly(db.AddPack(ctx, pool, 1, "P", "S", "", "Play Booster", 1, 1, &price, 14)) },
		"UpdatePack":       func() error { return errOnly(db.UpdatePack(ctx, pool, 1, &qty, nil, nil, nil, nil, nil)) },
		"DeletePack":       func() error { return db.DeletePack(ctx, pool, 1) },
		"SetPackPrices":    func() error { return db.SetPackPrices(ctx, pool, map[int]db.PackPrice{1: {Price: &price}}) },
		"MovePackLanguage": func() error { return errOnly(db.MovePackLanguage(ctx, pool, 1, "ja", 1, db.PackPrice{})) },
		"PurchaseKind":     func() error { _, err := db.PurchaseKind(ctx, pool, 1); return err },
		"GetPacksByIDs":    func() error { return errOnly(db.GetPacksByIDs(ctx, pool, []int{1})) },
		"RecordSale": func() error {
			return errOnly(db.RecordSale(ctx, pool, 1, db.Sale{Quantity: 1, Proceeds: 1, Fees: 0, SoldOn: "2026-01-01"}))
		},
		"UpdateSale": func() error {
			return errOnly(db.UpdateSale(ctx, pool, 1, db.Sale{Quantity: 1, Proceeds: 1, Fees: 0, SoldOn: "2026-01-01"}))
		},
		"DeleteSale":        func() error { return db.DeleteSale(ctx, pool, 1) },
		"SetDraftCollected": func() error { return errOnly(db.SetDraftCollected(ctx, pool, 1, 10)) },
		"ListDisposals":     func() error { return errOnly(db.ListDisposals(ctx, pool)) },
		"DeleteDraft":       func() error { return db.DeleteDraft(ctx, pool, 1) },
		"CreateDraft":       func() error { return errOnly(db.CreateDraft(ctx, pool, 2, []db.DraftPick{{SetName: "S"}})) },
		"ListDrafts":        func() error { return errOnly(db.ListDrafts(ctx, pool)) },
		"ApproveDraft":      func() error { return db.ApproveDraft(ctx, pool, 1, 1) },
		"AddPurchase": func() error {
			return errOnly(db.AddPurchase(ctx, pool, 1, db.NewPurchase{Quantity: 1, TotalPrice: 1, Fees: 0, PurchasedOn: "2026-01-01"}))
		},
		"AddPackWithPurchase": func() error {
			return errOnly3(db.AddPackWithPurchase(ctx, pool, db.NewPack{MTGStocksID: 1, Name: "P", SetName: "S", SetCode: "", ProductType: "Play Booster", Quantity: 1, Weight: 1, MarketPrice: &price, CardsPerPack: 14}, db.NewPurchase{Quantity: 1, TotalPrice: 1, Fees: 0, PurchasedOn: "2026-01-01"}))
		},
		"LogPurchase": func() error {
			return errOnly(db.LogPurchase(ctx, pool, 1, db.NewPurchase{Quantity: 1, TotalPrice: 1, Fees: 0, PurchasedOn: "2026-01-01"}, true))
		},
		"ListPurchases": func() error { return errOnly(db.ListPurchases(ctx, pool)) },
		"UpdatePurchase": func() error {
			return errOnly(db.UpdatePurchase(ctx, pool, 1, 0, db.NewPurchase{Quantity: 1, TotalPrice: 1, Fees: 0, PurchasedOn: "2026-01-01"}))
		},
		"DeletePurchase":        func() error { return db.DeletePurchase(ctx, pool, 1) },
		"CreateSession":         func() error { return db.CreateSession(ctx, pool, "s", 1, time.Now()) },
		"GetSession":            func() error { return errOnly(db.GetSession(ctx, pool, "s")) },
		"DeleteSession":         func() error { return db.DeleteSession(ctx, pool, "s") },
		"DeleteExpiredSessions": func() error { return db.DeleteExpiredSessions(ctx, pool) },
		"ReplaceStoreOffers":    func() error { return db.ReplaceStoreOffers(ctx, pool, "S", nil) },
		"ListStoreOffers":       func() error { return errOnly(db.ListStoreOffers(ctx, pool)) },
		"StoresLastRead":        func() error { return errOnly(db.StoresLastRead(ctx, pool)) },
		"ProductLinks":          func() error { return errOnly(db.ProductLinks(ctx, pool)) },
		"CardTraderScanned":     func() error { return errOnly(db.CardTraderScanned(ctx, pool)) },
		"SaveCardTraderExpansion": func() error {
			return db.SaveCardTraderExpansion(ctx, pool, 1, []db.CTBlueprint{{BlueprintID: 1, MTGStocksID: 1, Name: "B"}})
		},
		"CardTraderBlueprints": func() error { return errOnly(db.CardTraderBlueprints(ctx, pool)) },
		"SaveBoosters":         func() error { return db.SaveBoosters(ctx, pool, "x", []byte("{}"), nil) },
		"LoadBoosters":         func() error { return errOnly(db.LoadBoosters(ctx, pool)) },
		"RecordEV": func() error {
			return db.RecordEV(ctx, pool, map[time.Time]map[int]float64{time.Now(): {1: 1}})
		},
		"EVDays":               func() error { return errOnly(db.EVDays(ctx, pool)) },
		"GetSetting":           func() error { var v []string; return errOnly(db.GetSetting(ctx, pool, "k", &v)) },
		"SetSetting":           func() error { return db.SetSetting(ctx, pool, "k", []string{"en"}) },
		"LatestEV":             func() error { return errOnly(db.LatestEV(ctx, pool, []int{1}, 14)) },
		"GetWeightSettings":    func() error { return errOnly(db.GetWeightSettings(ctx, pool)) },
		"UpdateWeightSettings": func() error { return errOnly(db.UpdateWeightSettings(ctx, pool, &db.WeightSettings{})) },
		"GetOrCreateUser":      func() error { return errOnly(db.GetOrCreateUser(ctx, pool, "g", "e@x", "N", "")) },
		"GetUserByID":          func() error { return errOnly(db.GetUserByID(ctx, pool, 1)) },
		"SetUserRole":          func() error { return db.SetUserRole(ctx, pool, 1, "admin") },
		"RecordPrices":         func() error { return db.RecordPrices(ctx, pool, time.Now(), map[int]float64{1: 1}) },
		"StoreHistory":         func() error { return db.StoreHistory(ctx, pool, 1, []db.PricePoint{{Day: time.Now(), Price: 1}}) },
		"BackfilledIDs":        func() error { return errOnly(db.BackfilledIDs(ctx, pool)) },
		"PriceHistory":         func() error { return errOnly(db.PriceHistory(ctx, pool, []int{1}, time.Now())) },
		"SetWatch":             func() error { return db.SetWatch(ctx, pool, db.Watch{MTGStocksID: 1}) },
		"DeleteWatch":          func() error { return db.DeleteWatch(ctx, pool, 1) },
		"ListWatches":          func() error { return errOnly(db.ListWatches(ctx, pool)) },
		"WatchMany":            func() error { return db.WatchMany(ctx, pool, []int{1}) },
		"SetNotified":          func() error { return db.SetNotified(ctx, pool, 1, nil) },
		"RulesByStatus":        func() error { return errOnly(db.RulesByStatus(ctx, pool, "active")) },
		"SetActiveRule":        func() error { return db.SetActiveRule(ctx, pool, "regular", []byte(`{}`), nil) },
		"ProposeRule":          func() error { return errOnly(db.ProposeRule(ctx, pool, "regular", []byte(`{}`), nil)) },
		"DecideProposal":       func() error { return errOnly(db.DecideProposal(ctx, pool, 1, true)) },
		"RecordBacktest":       func() error { return db.RecordBacktest(ctx, pool, []byte(`{}`)) },
		"LastBacktest":         func() error { _, _, err := db.LastBacktest(ctx, pool); return err },
		"UnwatchMany":          func() error { return db.UnwatchMany(ctx, pool, []int{1}) },
	}
	for name, call := range cases {
		t.Run(name, func(t *testing.T) {
			if err := call(); err == nil {
				t.Error("want error from a closed pool, got nil")
			}
		})
	}
}
