package handlers

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"mtg-chaos-draft/db"
	"mtg-chaos-draft/testhelper"
)

func TestStaleMessage(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	src := func(name string, hours int) source {
		return source{name, now.Add(-time.Duration(hours) * time.Hour)}
	}
	for _, c := range []struct {
		what        string
		sources     []source
		known       []string
		title, body string
		down        []string
	}{
		{"all fresh", []source{src("MTGStocks", 1), src("Card Kingdom", 23)}, nil, "", "", []string{}},
		{"one down", []source{src("MTGStocks", 1), src("Card Kingdom", 24)}, nil,
			"Prices stopped updating", "Card Kingdom: last read 24 hours ago", []string{"Card Kingdom"}},
		{"everything down points at the tunnel", []source{src("MTGStocks", 30), src("Card Kingdom", 99)}, nil,
			"Prices stopped updating", "MTGStocks: last read 30 hours ago\nCard Kingdom: last read 4 days ago\n" +
				"Nothing is getting through: check the home connection (WireGuard) first.", []string{"MTGStocks", "Card Kingdom"}},
		{"already told", []source{src("MTGStocks", 1), src("Card Kingdom", 50)}, []string{"Card Kingdom"}, "", "", []string{"Card Kingdom"}},
		{"back", []source{src("MTGStocks", 1), src("Card Kingdom", 1)}, []string{"MTGStocks", "Card Kingdom"},
			"Prices are updating again", "Back: MTGStocks, Card Kingdom", []string{}},
		{"one back, one still down", []source{src("MTGStocks", 1), src("Card Kingdom", 48)}, []string{"MTGStocks", "Card Kingdom"},
			"Prices are updating again", "Back: MTGStocks\nCard Kingdom: last read 2 days ago", []string{"Card Kingdom"}},
		{"one back while another goes down", []source{src("MTGStocks", 1), src("Card Kingdom", 25)}, []string{"MTGStocks"},
			"Prices stopped updating", "Back: MTGStocks\nCard Kingdom: last read 25 hours ago", []string{"Card Kingdom"}},
		{"a store no longer read is forgotten", []source{src("MTGStocks", 1)}, []string{"Old Store"}, "", "", []string{}},
	} {
		title, body, down := staleMessage(c.sources, c.known, now)
		if title != c.title || body != c.body || !slices.Equal(down, c.down) {
			t.Errorf("%s:\n got %q %q %v\nwant %q %q %v", c.what, title, body, down, c.title, c.body, c.down)
		}
	}
}

// The Dec 2026 outage: every read fails for days. The phone hears once, isn't
// told again, and hears when prices are back.
func TestNotifyStale_OutageAndRecovery(t *testing.T) {
	ctx := trendsDB(t)
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "app_settings")
	origStores, origURL := activeStoresOverride, cardKingdomURL
	activeStoresOverride, cardKingdomURL = []string{"Card Kingdom", "Never Read"}, "" // read nothing for real
	t.Cleanup(func() { activeStoresOverride, cardKingdomURL = origStores, origURL })
	if err := db.ReplaceStoreOffers(ctx, pool, "Card Kingdom", []db.Offer{{URL: "a", MTGStocksID: 1, Title: "x", Price: 5, Available: true}}); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		var err error
		withMockClient(200, fakeSetsJSON, func() { err = NotifyStale(ctx, pool) })
		if err != nil {
			t.Fatal(err)
		}
	}
	readAt := func(expr string) {
		t.Helper()
		for _, q := range []string{`UPDATE store_offers SET seen_at = ` + expr, `UPDATE store_offer_history SET day = (` + expr + `)::date`} {
			if _, err := pool.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
	}

	readAt(`NOW() - INTERVAL '4 days'`)
	check() // phone alerts off: nothing recorded either
	ntfy := newFakeNtfy(t)

	ntfy.status = http.StatusInternalServerError
	var err error
	withMockClient(200, fakeSetsJSON, func() { err = NotifyStale(ctx, pool) })
	if err == nil {
		t.Error("a failed send should be reported")
	}
	ntfy.status = http.StatusOK
	check() // tried again
	check() // and not repeated
	if ntfy.count() != 2 || ntfy.got[1].Get("Title") != "Prices stopped updating" || ntfy.bodies[1] != "Card Kingdom: last read 4 days ago" {
		t.Fatalf("outage: %d sent, %q", ntfy.count(), ntfy.bodies)
	}

	readAt(`NOW()`)
	withMockClient(200, fakeSetsJSON, func() { RefreshMarketplaces(ctx, pool) }) // the server's own two-hourly run
	check()
	if ntfy.count() != 3 || ntfy.got[2].Get("Title") != "Prices are updating again" || !strings.Contains(ntfy.bodies[2], "Back: Card Kingdom") {
		t.Fatalf("recovery: %d sent, %q", ntfy.count(), ntfy.bodies)
	}
}

func TestNotifyStale_DatabaseDown(t *testing.T) {
	ctx, cancel := context.WithCancel(trendsDB(t))
	pool := testhelper.Pool(t)
	newFakeNtfy(t)
	cancel()
	withMockClient(200, fakeSetsJSON, func() {
		if err := NotifyStale(ctx, pool); err == nil {
			t.Error("want the database error")
		}
	})
}
