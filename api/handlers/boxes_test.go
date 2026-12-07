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

// Every booster box in the real catalog has a verified pack count. When
// MTGStocks adds a box, look its count up in MTGJSON's SetList.json
// (sealedProduct, category booster_box: the main pack line, not box
// toppers) and add it to verifiedBoxPacks; until then it shows no count.
func TestVerifiedBoxPacks_RealCatalog(t *testing.T) {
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
	for _, b := range c.boxes {
		if !b.Box {
			t.Errorf("%d %s %s: not marked as a box", b.MTGStocksID, b.SetName, b.ProductType)
		}
		if b.PacksPerBox == 0 {
			t.Errorf("%d %s %s (%q): no verified pack count", b.MTGStocksID, b.SetName, b.ProductType, b.Name)
		}
	}
	if len(c.boxes) != len(verifiedBoxPacks) {
		t.Errorf("%d boxes in the catalog, %d verified counts: drop counts for boxes MTGStocks no longer lists", len(c.boxes), len(verifiedBoxPacks))
	}
	// Spot checks against MTGJSON: MBC 24, Lorwyn Eclipsed play 30, Foundations play 36, Fallen Empires 60.
	for id, want := range map[int]int{13301: 24, 10961: 30, 7757: 36, 183: 60} {
		if verifiedBoxPacks[id] != want {
			t.Errorf("%d: %d packs, want %d", id, verifiedBoxPacks[id], want)
		}
	}
}

// A box MTGStocks adds later has no verified count: it's still a box, with
// no pack count rather than a guessed one.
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
}
