package handlers

import (
	"compress/gzip"
	"io"
	"os"
	"testing"
)

func TestDeriveBoxType(t *testing.T) {
	box := strptr("boosterbox")
	cases := []struct {
		name  string
		typ   *string
		label string
		ok    bool
	}{
		{"Play Booster Display", box, "Play Booster Box", true},
		{"Collector Booster Display", box, "Collector Booster Box", true},
		{"Set Booster Box", nil, "Set Booster Box", true},
		{"Draft Booster Box", box, "Draft Booster Box", true},
		{"Jumpstart Booster Display", box, "Jumpstart Booster Box", true},
		{"Booster Box", box, "Booster Box", true},
		{"Collector Booster Pack Display [12 Packs]", nil, "", false}, // "booster pack display" isn't "booster display"
		{"Booster Display [24 Packs]", nil, "Booster Box", true},
		{"Collector Booster Display MasterCase", box, "", false},
		{"Play Booster Display Case", nil, "", false},
		{"Basic Booster Display (Japanese)", box, "", false},
		{"Theme Booster Display Box", nil, "", false},
		{"Commander Deck Display", nil, "", false},
		{"Play Booster Pack", nil, "", false},
		{"Collector Set Booster Display", box, "Collector Booster Box", true}, // the first kind listed wins
	}
	for _, tc := range cases {
		label, ok := deriveBoxType(msProduct{Name: tc.name, Type: tc.typ})
		if ok != tc.ok || label != tc.label {
			t.Errorf("%q: got (%q, %v), want (%q, %v)", tc.name, label, ok, tc.label, tc.ok)
		}
	}
}

// Every pack and box in the real catalog is a verified product (boxpacks.go),
// and every box's pack is one the catalog tracks. When MTGStocks adds a
// product, verify it by id (MTGStocks -> TCGplayer -> MTGJSON) and add it;
// until then a box shows no count and a pack can't take a verified one's slot.
func TestVerifiedProducts_RealCatalog(t *testing.T) {
	f, err := os.Open("testdata/mtgstocks_sealed.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	c, err := parseCatalog(raw)
	if err != nil {
		t.Fatal(err)
	}
	packs := map[int]SearchResult{}
	for _, p := range c.products {
		packs[p.MTGStocksID] = p
		if !verifiedPacks[p.MTGStocksID] {
			t.Errorf("pack %d %s %s (%q): not verified", p.MTGStocksID, p.SetName, p.ProductType, p.Name)
		}
	}
	for _, b := range c.boxes {
		if !b.Box || b.PacksPerBox == 0 {
			t.Errorf("box %d %s %s (%q): not verified", b.MTGStocksID, b.SetName, b.ProductType, b.Name)
		}
		if p, ok := packs[verifiedBoxes[b.MTGStocksID].Pack]; !ok || p.SetCode != b.SetCode {
			t.Errorf("box %d %s %s: holds pack %d, not a tracked pack of its set", b.MTGStocksID, b.SetName, b.ProductType, verifiedBoxes[b.MTGStocksID].Pack)
		}
	}
	if len(c.boxes) != len(verifiedBoxes) || len(c.products) != len(verifiedPacks) {
		t.Errorf("catalog %d boxes / %d packs, verified %d / %d: drop products MTGStocks no longer lists",
			len(c.boxes), len(c.products), len(verifiedBoxes), len(verifiedPacks))
	}
	// Spot checks against MTGJSON: MBC 24, Lorwyn Eclipsed play 30, Foundations play 36, Fallen Empires 60.
	for id, want := range map[int]int{13301: 24, 10961: 30, 7757: 36, 183: 60} {
		if verifiedBoxes[id].Packs != want {
			t.Errorf("%d: %d packs, want %d", id, verifiedBoxes[id].Packs, want)
		}
	}
	// LotR: the original Jumpstart pack, not Vol. 2 (5951), listed first.
	for _, p := range c.products {
		if p.SetCode == "LTR" && p.ProductType == "Jumpstart Booster" && p.MTGStocksID != 5065 {
			t.Errorf("LotR Jumpstart pack: %d", p.MTGStocksID)
		}
	}
	// A box holds the regular pack, not the sleeved retail one (MH2 Draft).
	if verifiedBoxes[437].Pack != 481 || verifiedPacks[481] == false {
		t.Error("MH2 draft box paired with the sleeved pack")
	}
}

// A box MTGStocks adds later has no verified count: it's still a box, with
// no pack count rather than a guessed one. A verified pack takes its slot
// over an unverified one listed first.
func TestParseCatalog_UnverifiedBox(t *testing.T) {
	c, err := parseCatalog([]byte(`[{"name": "New Set", "abbreviation": "NEW", "date": "2027-02-05", "products": [
	  {"id": 999999, "name": "Play Booster Display", "type": "boosterbox", "latestPrice": {"average": 150, "market": 140}},
	  {"id": 999998, "name": "Play Booster Pack", "type": "play_booster", "latestPrice": {"average": 5, "market": 5}}]}]`))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.boxes) != 1 || !c.boxes[0].Box || c.boxes[0].PacksPerBox != 0 || c.boxes[0].PriceDoubt != "" {
		t.Errorf("unverified box: %+v", c.boxes)
	}
	verifiedPacks[999996] = true
	t.Cleanup(func() { delete(verifiedPacks, 999996) })
	c, err = parseCatalog([]byte(`[{"name": "New Set", "abbreviation": "NEW", "date": "2027-02-05", "products": [
	  {"id": 999997, "name": "Special Booster Pack", "type": "play_booster", "latestPrice": {"average": 9, "market": 9}},
	  {"id": 999996, "name": "Play Booster Pack", "type": "play_booster", "latestPrice": {"average": 5, "market": 5}}]}]`))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.products) != 1 || c.products[0].MTGStocksID != 999996 || *c.products[0].MarketPrice != 5 {
		t.Errorf("verified pack takes the slot: %+v", c.products)
	}
}

// Every Card Kingdom and CardTrader id maps to a verified product, and no
// two of a store's ids map to one product.
func TestVerifiedStoreIDs(t *testing.T) {
	for store, ids := range map[string]map[int]int{"Card Kingdom": verifiedCardKingdom, "CardTrader": verifiedCardTrader} {
		seen := map[int]int{}
		for storeID, id := range ids {
			if _, box := verifiedBoxes[id]; !box && !verifiedPacks[id] {
				t.Errorf("%s %d -> %d: not a verified product", store, storeID, id)
			}
			if prev, ok := seen[id]; ok {
				t.Errorf("%s %d and %d both -> %d", store, prev, storeID, id)
			}
			seen[id] = storeID
		}
	}
	// MBC on CardTrader, checked against CardTrader's own export.
	if verifiedCardTrader[404499] != 13301 || verifiedCardTrader[404500] != 13300 {
		t.Error("MBC CardTrader blueprints")
	}
}
