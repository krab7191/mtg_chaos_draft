package handlers

import (
	"context"
	"math"
	"strings"

	"mtg-chaos-draft/db"

	"github.com/jackc/pgx/v5/pgxpool"
)

// foreignPacks is the same pack in another language, by the English
// product's MTGStocks id. Each entry was checked against MTGStocks' /sealed
// catalog (testdata/mtgstocks_sealed.json.gz): a product of its own, with its
// own TCGplayer market price. A pack in a language with no entry here is
// priced by languageEstimates, or not at all.
var foreignPacks = map[int]map[string]int{
	// Final Fantasy "Collector Booster Pack" → "Collector Booster Pack (Japanese)".
	8893: {"ja": 9376},
}

// languageEstimates is the share of the English pack's market price a pack in
// this language is estimated at, when it has no product of its own. From
// CardTrader, 2026-12-13: the cheapest asking price per language against the
// English one for the same booster, median over 20 sets (DGM..DSK): Japanese
// 0.79 (14 boosters), Spanish 0.98 (16). French had 2 listings, so it takes
// Spanish's. Asking prices on a mostly European market: an estimate, shown
// with an asterisk, never a market price. Languages not here stay unpriced.
var languageEstimates = map[string]float64{"ja": 0.80, "es": 1.00, "fr": 1.00}

// productLanguages: the words MTGStocks uses in a foreign product's name
// ("Collector Booster Pack (Japanese)", "German Booster Pack", "… (JP)").
// Stricter than store titles: "Traditional Foil" is a Secret Lair finish.
var productLanguages = map[string]string{
	"japanese": "ja", "jp": "ja", "jpn": "ja", "german": "de", "french": "fr", "italian": "it",
	"spanish": "es", "portuguese": "pt", "chinese": "zh", "korean": "ko", "russian": "ru",
}

// productLanguage is the language of an MTGStocks product, by its name.
func productLanguage(name string) string {
	for _, w := range strings.Fields(normTitle(name)) {
		if lang, ok := productLanguages[w]; ok {
			return lang
		}
	}
	return "en"
}

// validLanguage reports whether a pack can be marked with this language.
func validLanguage(lang string) bool {
	_, ok := languageNames[lang]
	return ok && lang != "other"
}

// packLanguages is the only languages a product's packs can be in: its own
// when the product is itself a foreign printing (Renaissance's "German Booster
// Pack": its French and Italian packs are products of their own, and it had no
// English printing). nil for an English product, whose packs can be in any.
func packLanguages(productName string) []string {
	if own := productLanguage(productName); own != "en" {
		return []string{own}
	}
	return nil
}

// languageAllowed reports whether a product's packs can be marked with lang.
func languageAllowed(productName, lang string) bool {
	only := packLanguages(productName)
	return only == nil || only[0] == lang
}

// priceSource returns the MTGStocks product whose market price is a pack's:
// its own product when that is in the pack's language (an English pack, or a
// foreign product such as "German Booster Pack"), else the verified product
// for that language; 0 when no price is validated.
func priceSource(mtgstocksID int, productName, language string) int {
	own := productLanguage(productName)
	if language == own {
		return mtgstocksID
	}
	if own == "en" {
		return foreignPacks[mtgstocksID][language]
	}
	return 0
}

// packPrice is a pack's market price in its language: its price product's
// (priceSource), else an estimate from its English product's price
// (languageEstimates), else none. lookup gives a product's price and whether
// it is known (false: keep the last price); packPrice passes that on.
func packPrice(mtgstocksID int, productName, language string, lookup func(int) (*float64, bool)) (db.PackPrice, bool) {
	if src := priceSource(mtgstocksID, productName, language); src != 0 {
		price, known := lookup(src)
		return db.PackPrice{Price: price}, known
	}
	share, ok := languageEstimates[language]
	if !ok || productLanguage(productName) != "en" {
		return db.PackPrice{}, true
	}
	price, known := lookup(mtgstocksID)
	if price == nil {
		return db.PackPrice{}, known
	}
	est := math.Round(*price*share*100) / 100
	return db.PackPrice{Price: &est, Estimated: true}, known
}

// catalogLookup is packPrice's lookup in the current catalog.
func catalogLookup(id int) (*float64, bool) { return catalogPrice(id), true }

// catalogPrice is a product's price in the current catalog; nil for product 0,
// an unpriced product or no catalog.
func catalogPrice(mtgstocksID int) *float64 {
	if mtgstocksID == 0 {
		return nil
	}
	c, err := getCatalog()
	if err != nil {
		return nil
	}
	if price, ok := c.prices[mtgstocksID]; ok && !c.listingOnly[mtgstocksID] {
		return &price
	}
	return nil
}

// collectionPrices is each collection pack's market price from the catalog's
// prices, by pack id (see packPrice). Packs whose price product isn't in the
// catalog are left out (they keep their last price); packs with no price in
// their language map to nil, which clears any price they had.
//
// A product priced only from asking prices (noSales) clears the pack's price:
// an asking price isn't what packs sell for.
func collectionPrices(packs []db.CollectionPack, prices map[int]float64, noSales map[int]bool) map[int]db.PackPrice {
	lookup := func(id int) (*float64, bool) {
		if noSales[id] {
			return nil, true
		}
		price, ok := prices[id]
		if !ok {
			return nil, false
		}
		return &price, true
	}
	out := map[int]db.PackPrice{}
	for _, p := range packs {
		if p.MTGStocksID == nil {
			continue
		}
		if price, known := packPrice(*p.MTGStocksID, p.Name, p.Language, lookup); known {
			out[p.ID] = price
		}
	}
	return out
}

// applyCatalogPrices sets every collection pack's market price from the
// catalog's prices (see collectionPrices).
func applyCatalogPrices(ctx context.Context, pool *pgxpool.Pool, prices map[int]float64, noSales map[int]bool) error {
	packs, err := db.ListCollection(ctx, pool)
	if err != nil {
		return err
	}
	return db.SetPackPrices(ctx, pool, collectionPrices(packs, prices, noSales))
}
