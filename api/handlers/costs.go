package handlers

import "math"

// StoreCosts are a store's confirmed buying costs: shipping per order for a
// usual order size, and sales tax on items and shipping together (as its
// checkout charges it).
type StoreCosts struct {
	ShippingPerOrder float64 `json:"shippingPerOrder"`
	PacksPerOrder    int     `json:"packsPerOrder"`
	TaxRate          float64 `json:"taxRate"`
}

// storeCosts: stores whose costs have been checked at their checkout. Their
// prices are shown and compared delivered everywhere (listings, Best Deals,
// deal alerts); other stores show their listed price until confirmed.
//
// Card Kingdom: 3 packs at $19.47 checked out at $9.07 shipping + $2.14 NC
// sales tax (7.5% of items + shipping) = $30.68, $10.23 a pack (2026-11-24).
var storeCosts = map[string]StoreCosts{
	cardKingdomName: {ShippingPerOrder: 9.07, PacksPerOrder: 3, TaxRate: 0.075},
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
	share := float64(max(1, c.PacksPerOrder))
	if box {
		share = 1
	}
	return math.Round((price+c.ShippingPerOrder/share)*(1+c.TaxRate)*100) / 100, true
}
