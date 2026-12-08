package handlers

import "math"

// StoreCosts are a store's confirmed buying costs: shipping per order for a
// usual order size, and sales tax on items and shipping together (as its
// checkout charges it).
type StoreCosts struct {
	ShippingPerOrder float64 `json:"shippingPerOrder"`
	PacksPerOrder    int     `json:"packsPerOrder"`
	TaxRate          float64 `json:"taxRate"`
	// ShippingPerBox: a booster box's shipping, an order of its own.
	ShippingPerBox float64 `json:"shippingPerBox"`
}

// storeCosts: stores whose costs have been checked at their checkout. Their
// prices are shown and compared delivered everywhere (listings, Best Deals,
// deal alerts); other stores show their listed price until confirmed.
//
// Card Kingdom: 3 packs at $19.47 checked out at $9.07 shipping + $2.14 NC
// sales tax (7.5% of items + shipping) = $30.68, $10.23 a pack (2026-11-24).
// A $279.99 box checked out at $13.23 shipping (USPS Ground Advantage, the
// cheapest) + $21.99 tax = $315.21 (2026-12-07).
var storeCosts = map[string]StoreCosts{
	// Prices are what one item costs checked out on its own: one pack came to
	// $30.16 ($18.99 + $9.07, + 7.5%), exactly (2026-12-07).
	cardKingdomName: {ShippingPerOrder: 9.07, PacksPerOrder: 1, TaxRate: 0.075, ShippingPerBox: 13.23},
}

// delivered is what one pack (or box) listed at price costs from store with
// shipping and tax, and whether those are included (false: no confirmed
// costs yet, so it's the listed price). A pack shares an order's shipping
// with the others usually bought; a box ships as an order of its own.
func delivered(price float64, store string, box bool) (float64, bool) {
	c, ok := storeCosts[store]
	if !ok {
		return price, false
	}
	shipping := c.ShippingPerOrder / float64(max(1, c.PacksPerOrder))
	if box {
		shipping = c.ShippingPerBox
	}
	return math.Round((price+shipping)*(1+c.TaxRate)*100) / 100, true
}
