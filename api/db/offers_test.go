package db_test

import (
	"context"
	"testing"
	"time"

	"mtg-chaos-draft/db"
	"mtg-chaos-draft/testhelper"
)

func TestReplaceStoreOffers_KeepsADailyRecord(t *testing.T) {
	ctx := context.Background()
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "store_offers", "store_offer_history")
	read := func(price float64, available bool) {
		t.Helper()
		if err := db.ReplaceStoreOffers(ctx, pool, "S", []db.Offer{{URL: "a", MTGStocksID: 7, Title: "Pack", Price: price, Available: available}}); err != nil {
			t.Fatal(err)
		}
	}
	record := func(day string) (price float64, available bool) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT price::float8, available FROM store_offer_history WHERE store = 'S' AND url = 'a' AND day = `+day).Scan(&price, &available); err != nil {
			t.Fatal(err)
		}
		return price, available
	}
	const today = `(NOW() AT TIME ZONE 'UTC')::date`

	for _, step := range []struct {
		what      string
		price     float64
		available bool
		want      float64
		inStock   bool
	}{
		{"out of stock: the listed price", 4, false, 4, false},
		{"in stock beats a cheaper price nobody could pay", 6, true, 6, true},
		{"a lower price later that day", 5, true, 5, true},
		{"a higher one doesn't raise the day's low", 9, true, 5, true},
		{"sold out at a lower price changes nothing", 3, false, 5, true},
	} {
		read(step.price, step.available)
		if p, ok := record(today); p != step.want || ok != step.inStock {
			t.Errorf("%s: got $%.2f in stock %v, want $%.2f %v", step.what, p, ok, step.want, step.inStock)
		}
	}

	// Another day gets its own row, and a listing that disappears keeps its past.
	if _, err := pool.Exec(ctx, `UPDATE store_offer_history SET day = day - 1`); err != nil {
		t.Fatal(err)
	}
	read(8, true)
	if p, _ := record(today); p != 8 {
		t.Errorf("new day: $%.2f", p)
	}
	if err := db.ReplaceStoreOffers(ctx, pool, "S", nil); err != nil {
		t.Fatal(err)
	}
	if p, _ := record(today + ` - 1`); p != 5 {
		t.Errorf("yesterday's record: $%.2f", p)
	}
}

func TestStoresLastRead(t *testing.T) {
	ctx := context.Background()
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "store_offers", "store_offer_history")
	offer := []db.Offer{{URL: "a", MTGStocksID: 7, Title: "Pack", Price: 5, Available: true}}
	for _, s := range []string{"Fresh", "Emptied"} {
		if err := db.ReplaceStoreOffers(ctx, pool, s, offer); err != nil {
			t.Fatal(err)
		}
	}
	// A read that matched nothing leaves no listings: its last recorded day counts.
	if err := db.ReplaceStoreOffers(ctx, pool, "Emptied", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE store_offer_history SET day = '2026-01-05' WHERE store = 'Emptied'`); err != nil {
		t.Fatal(err)
	}
	got, err := db.StoresLastRead(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || time.Since(got["Fresh"]) > time.Minute || !got["Emptied"].Equal(time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("last read: %v", got)
	}
}
