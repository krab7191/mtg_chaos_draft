package handlers

import (
	"math"
	"testing"
	"time"

	"mtg-chaos-draft/db"
)

func boxCatalog() []SearchResult {
	m := func(v float64) *float64 { return &v }
	return []SearchResult{
		{MTGStocksID: 1, SetName: "Test Set", ProductType: "Draft Booster", ReleasedAt: "2020-01-01", MarketPrice: m(5)},
		{MTGStocksID: 2, SetName: "Test Set", ProductType: "Collector Booster", ReleasedAt: "2020-01-01", MarketPrice: m(25)},
		{MTGStocksID: 10, SetName: "Test Set", ProductType: "Draft Booster Box", Box: true, PacksPerBox: 36, ReleasedAt: "2020-01-01", MarketPrice: m(150)},
		{MTGStocksID: 11, SetName: "Test Set", ProductType: "Collector Booster Box", Box: true, PacksPerBox: 12, ReleasedAt: "2020-01-01", MarketPrice: m(400)},
		{MTGStocksID: 20, SetName: "Masters 25", ProductType: "Booster Pack", ReleasedAt: "2018-03-16", MarketPrice: m(12)},
		{MTGStocksID: 21, SetName: "Masters 25", ProductType: "Booster Box", Box: true, PacksPerBox: 24, ReleasedAt: "2018-03-16", MarketPrice: m(300)},
		{MTGStocksID: 30, SetName: "Other Set", ProductType: "Play Booster", ReleasedAt: "2024-01-01", MarketPrice: m(5)},
	}
}

// Box titles match the set's box of that kind; pack titles still match packs.
func TestMatch_Boxes(t *testing.T) {
	idx := newPackIndex(boxCatalog())
	for title, want := range map[string]int{
		"Test Set Draft Booster Box":                10,
		"Test Set Collector Booster Box (12 Packs)": 11,
		"Test Set Booster Display 36 Boosters":      10, // the set's only ordinary box
		"Test Set Collector Booster Box 12 ct":      11,
		"Masters 25 Booster Box":                    21, // "25 Booster" is the set's name, not a count
		"Test Set Draft Booster Pack":               1,
		"Masters 25 Booster Pack":                   20,
		"Other Set Play Booster":                    30,
		"Test Set Draft Booster Box Case":           0, // several boxes
		"Test Set Commander Booster Box":            0,
		"Test Set Draft Booster Box Bundle":         0,
		"Other Set Play Booster Box":                0, // no box in the catalog
	} {
		p, ok := idx.match(title)
		if got := map[bool]int{true: p.MTGStocksID}[ok]; got != want {
			t.Errorf("%q: %d, want %d", title, got, want)
		}
	}
}

// A box ships as its own order: Card Kingdom's whole $9.07 shipping, then
// 7.5% tax. Walmart's $382.95 Reality Fracture collector box at Card Kingdom
// prices would be $421.42 delivered.
func TestDelivered_Box(t *testing.T) {
	if got, ok := delivered(382.95, cardKingdomName, true); !ok || got != 421.42 {
		t.Errorf("box: %v %v", got, ok)
	}
	if got, ok := delivered(382.95, cardTraderName, true); ok || got != 382.95 {
		t.Errorf("unconfirmed store: %v %v", got, ok)
	}
}

func TestOffersWithMarket_Box(t *testing.T) {
	offers := []db.Offer{{Store: cardKingdomName, URL: "u", MTGStocksID: 11, Title: "Test Set Collector Booster Box", Price: 320, Available: true, SeenAt: time.Now()}}
	got := offersWithMarket(offers, boxCatalog())
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	d := got[0]
	// ($320 + $9.07) × 1.075 = $353.75: 11.6% under the $400 box: no deal (15%).
	if d.PacksPerBox != 12 || d.Delivered != 353.75 || !d.CostsIncluded || math.Abs(d.Discount-(1-353.75/400)) > 1e-9 || d.IsDeal {
		t.Errorf("%+v", d)
	}
	offers[0].Price = 300 // $332.25: 16.9% under: a deal
	if d := offersWithMarket(offers, boxCatalog())[0]; !d.IsDeal || d.Delivered != 332.25 {
		t.Errorf("%+v", d)
	}
}
