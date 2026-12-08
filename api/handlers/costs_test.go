package handlers

import (
	"math"
	"strings"
	"testing"

	"mtg-chaos-draft/db"
)

// Card Kingdom checkouts of one item each (2026-12-07): the page shows
// exactly what you pay.
func TestDelivered_CardKingdomCheckout(t *testing.T) {
	for _, c := range []struct {
		price, want float64
		box         bool
	}{{18.99, 30.16, false}, {49.99, 63.49, false}, {279.99, 315.21, true}, {899.99, 981.71, true}} {
		if got, ok := delivered(c.price, cardKingdomName, c.box); !ok || got != c.want {
			t.Errorf("$%.2f (box %v): %v %v, the checkout said $%.2f", c.price, c.box, got, ok, c.want)
		}
	}
	// Stores without confirmed costs keep their listed price.
	if got, ok := delivered(6.49, cardTraderName, false); ok || got != 6.49 {
		t.Errorf("CardTrader: %v %v", got, ok)
	}
}

// Conspiracy: Take the Crown at Card Kingdom: $6.49 listed looked 33% under
// TCGplayer's $9.64, but delivered it's $16.73, over market: no deal.
func TestOffersWithMarket_CardKingdomDelivered(t *testing.T) {
	market := 9.64
	products := []SearchResult{{MTGStocksID: 1, SetName: "Conspiracy: Take the Crown", ProductType: "Booster Pack", ReleasedAt: "2016-08-26", MarketPrice: &market}}
	offers := []db.Offer{
		{Store: cardKingdomName, URL: "ck", MTGStocksID: 1, Title: "Conspiracy - Take the Crown Booster Pack", Price: 6.49, Available: true},
		{Store: cardTraderName, URL: "ct", MTGStocksID: 1, Title: "Conspiracy: Take the Crown Booster Pack", Price: 7.5, Available: true},
	}
	byStore := map[string]Deal{}
	for _, d := range offersWithMarket(offers, products) {
		byStore[d.Store] = d
	}
	ck := byStore[cardKingdomName]
	if ck.Delivered != 16.73 || !ck.CostsIncluded || ck.IsDeal || math.Abs(ck.Discount-(1-16.73/9.64)) > 1e-9 {
		t.Errorf("Card Kingdom: %+v", ck)
	}
	ct := byStore[cardTraderName]
	if ct.Delivered != 7.5 || ct.CostsIncluded || !ct.IsDeal {
		t.Errorf("CardTrader (listed price, 22%% under): %+v", ct)
	}
	if best := bestDeals(offers, products); best[1] == nil || best[1].Store != cardTraderName {
		t.Errorf("the cheapest deal delivered: %+v", best[1])
	}
}

// A real Card Kingdom deal says what it costs delivered, and what it lists at.
func TestAlertMessage_CardKingdomDelivered(t *testing.T) {
	d := &Deal{Offer: db.Offer{Store: cardKingdomName, Price: 4.0, URL: "u"}, MarketPrice: 9.64, Delivered: 7.47, CostsIncluded: true, Discount: 1 - 7.47/9.64}
	p := SearchResult{SetName: "Conspiracy: Take the Crown", ProductType: "Booster Pack"}
	_, body := alertMessage(watchedAlert{product: p, trend: &Trend{}, deal: d}, AlertDeal)
	if body != "$7.47 delivered at Card Kingdom ($4.00 + shipping & tax), 23% under TCG market ($9.64). u" {
		t.Errorf("message: %q", body)
	}
	if line := alertLine(watchedAlert{product: p, trend: &Trend{}, deal: d}, AlertDeal); !strings.HasPrefix(line, "$ Conspiracy: Take the Crown Booster Pack: $7.47 delivered at Card Kingdom") {
		t.Errorf("line: %q", line)
	}
}
