package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"sync"
	"time"

	"mtg-chaos-draft/db"

	"github.com/jackc/pgx/v5/pgxpool"
)

// The MTGStocks sealed catalog backs search, cheapest packs and pricing.
// Sources, in order: memory (refreshed live at most hourly), a live fetch,
// then the last good copy in Postgres. Postgres is also seeded by admin
// uploads, so things keep working while MTGStocks refuses our server.

// catalogLiveInterval is how long to wait between live fetch attempts,
// successful or not, so a blocked server doesn't hammer MTGStocks.
const catalogLiveInterval = time.Hour

// maxCatalogUpload bounds an uploaded /sealed snapshot (~1MB today).
const maxCatalogUpload = 32 << 20

type catalog struct {
	products []SearchResult  // one per set + pack type, for search
	boxes    []SearchResult  // one per set + box type, for price trends
	prices   map[int]float64 // every priced product by MTGStocks id
	// listingOnly: products priced from the average asking price because
	// there's no market price (no recent sales), e.g. ultra-rare test products.
	listingOnly map[int]bool
	// released is every product's set release date by MTGStocks id, also
	// products search leaves out (one per set + pack type): the Japanese or
	// minimal-packaging collector pack a collection row can be linked to.
	released  map[int]string
	fetchedAt time.Time
	source    string // "live" or "upload"
}

// sealed is every single pack and booster box: what store listings match.
func (c *catalog) sealed() []SearchResult {
	return append(slices.Clip(c.products), c.boxes...)
}

var (
	catalogMu       sync.Mutex
	currentCatalog  *catalog
	lastLiveAttempt time.Time
	// catalogPool persists the catalog; nil disables persistence (unit tests).
	catalogPool *pgxpool.Pool
)

// getCatalog returns the freshest catalog available, or an error when there
// is none at all.
func getCatalog() (*catalog, error) {
	catalogMu.Lock()
	defer catalogMu.Unlock()

	if currentCatalog != nil && time.Since(lastLiveAttempt) < catalogLiveInterval {
		return currentCatalog, nil
	}
	lastLiveAttempt = time.Now()

	live, err := fetchLiveCatalog()
	if err == nil {
		currentCatalog = live
		fmt.Printf("mtgstocks: loaded %d sealed products\n", len(live.products))
		return live, nil
	}
	fmt.Printf("mtgstocks: catalog refresh failed: %v\n", err)

	if currentCatalog == nil {
		if saved, loadErr := loadSavedCatalog(); loadErr == nil {
			currentCatalog = saved
			fmt.Printf("mtgstocks: using saved %s catalog from %s\n", saved.source, saved.fetchedAt.Format(time.RFC3339))
		} else if !errors.Is(loadErr, db.ErrNoCatalog) {
			fmt.Printf("mtgstocks: loading saved catalog: %v\n", loadErr)
		}
	}
	if currentCatalog != nil {
		return currentCatalog, nil
	}
	return nil, err
}

// getMTGStocksProducts returns the search catalog.
func getMTGStocksProducts() ([]SearchResult, error) {
	c, err := getCatalog()
	if err != nil {
		return nil, err
	}
	return c.products, nil
}

// cachedSealedPrice is the catalog's market price for a product, for when a
// live per-product lookup fails: nil when it has only asking prices; known is
// false when the catalog doesn't have the product.
func cachedSealedPrice(mtgstocksID int) (price *float64, known bool) {
	c, err := getCatalog()
	if err != nil {
		return nil, false
	}
	p, ok := c.prices[mtgstocksID]
	if !ok {
		return nil, false
	}
	if c.listingOnly[mtgstocksID] {
		return nil, true
	}
	return &p, true
}

func fetchLiveCatalog() (*catalog, error) {
	body, status, err := proxyMTGStocks("https://api.mtgstocks.com/sealed")
	if err != nil {
		return nil, fmt.Errorf("mtgstocks fetch: %w", err)
	}
	if status != http.StatusOK {
		snippet := body
		if len(snippet) > 200 {
			snippet = snippet[:200]
		}
		return nil, fmt.Errorf("mtgstocks returned %d: %s", status, snippet)
	}
	c, err := parseCatalog(body)
	if err != nil {
		return nil, err
	}
	c.fetchedAt, c.source = time.Now(), "live"
	saveCatalog(body, c)
	return c, nil
}

func loadSavedCatalog() (*catalog, error) {
	if catalogPool == nil {
		return nil, db.ErrNoCatalog
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	saved, err := db.LoadCatalog(ctx, catalogPool)
	if err != nil {
		return nil, err
	}
	c, err := parseCatalog(saved.Body)
	if err != nil {
		return nil, fmt.Errorf("saved catalog: %w", err)
	}
	c.fetchedAt, c.source = saved.FetchedAt, saved.Source
	return c, nil
}

// saveCatalog persists a good catalog; failures are logged, not fatal.
func saveCatalog(raw []byte, c *catalog) {
	if catalogPool == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.SaveCatalog(ctx, catalogPool, db.SavedCatalog{Body: raw, FetchedAt: c.fetchedAt, Source: c.source}); err != nil {
		log.Printf("mtgstocks: saving catalog: %v", err)
	}
}

// missingReleaseDates fills in release dates MTGStocks leaves out, by set
// code. Without one a product can't be placed in Trends' year window or get
// its new-set and floor signals.
var missingReleaseDates = map[string]string{
	// Mystery Booster: Commander Edition: Gen Con debut 2026-07-30 was a small
	// convention batch; "available at MagicCon: Atlanta on November 13–15"
	// (Wizards, magic.wizards.com/en/news/feature/whats-inside-mystery-booster-commander-edition).
	"MBC": "2026-11-13",
	// Mystery Booster 2: NOT VERIFIED against Wizards. Wizards gives no single
	// release date (announced at Gen Con 2024-08-02, orders from 2024-08-19,
	// first sold at MagicCon Las Vegas); this is the announcement date.
	"MB2": "2024-08-02",
}

// officialReleaseDates replaces MTGStocks' date where it differs from
// Wizards' official release date, by MTGStocks set code. Wizards' Release
// Notes ("official release date") come first; sets older than release notes
// use Gatherer (gatherer.wizards.com/sets), Wizards' own record, which MTGStocks
// matches for every other pre-2004 set. (Gatherer's dates for modern sets are
// when cards went into Gatherer, not the release: not used for those.)
var officialReleaseDates = map[string]string{
	"MSH": "2026-06-26", // Marvel Super Heroes: magic.wizards.com/en/products ("June 26, 2026"); MTGStocks 2026-06-04
	"FIN": "2025-06-13", // Final Fantasy: magic.wizards.com/en/products ("June 13, 2025"); MTGStocks 2025-06-26
	"UNF": "2022-10-07", // Unfinity: magic.wizards.com/en/news/announcements/unfinity-coming-october-7; MTGStocks has the cancelled 2022-04-01
	"AFR": "2021-07-23", // Release Notes: "official release date, Friday, July 23, 2021"; MTGStocks has prerelease 2021-07-16
	"MH2": "2021-06-18", // Release Notes: "official release date, Friday, June 18, 2021"; MTGStocks 2021-06-11
	// Mystery Booster retail ("WPN version ... starting March 13, 2020"):
	// magic.wizards.com/en/news/announcements/mystery-booster-revealed-2019-11-11; MTGStocks 2019-11-07 is the convention edition's.
	"RMB1": "2020-03-13",
	"RNA":  "2019-01-25", // Release Notes: "official release date: Friday, January 25, 2019"; MTGStocks has prerelease 2019-01-19
	"MRD":  "2003-10-02", // Gatherer; MTGStocks 2003-10-03
	"TMP":  "1997-10-14", // Gatherer; MTGStocks 1997-10-13
	"MIR":  "1996-10-08", // Gatherer; MTGStocks 1996-10-07
}

// parseCatalog turns a raw MTGStocks /sealed response into a catalog.
func parseCatalog(raw []byte) (*catalog, error) {
	var sets []msSet
	if err := json.Unmarshal(raw, &sets); err != nil {
		return nil, fmt.Errorf("mtgstocks decode: %w", err)
	}
	for i := range sets {
		if d, ok := officialReleaseDates[sets[i].Abbreviation]; ok {
			sets[i].Date = d
		}
		if sets[i].Date == "" {
			sets[i].Date = missingReleaseDates[sets[i].Abbreviation]
		}
	}

	c := &catalog{prices: make(map[int]float64), listingOnly: make(map[int]bool), released: make(map[int]string)}
	type seenKey struct{ setCode, productType string }
	seen := make(map[seenKey]int) // slot -> index in c.products

	addProduct := func(s msSet, p msProduct) {
		productType, ok := deriveProductType(p)
		if !ok {
			return
		}
		key := seenKey{s.Abbreviation, productType}
		at, taken := seen[key]
		// A slot holds one product: the first, unless a later one is the
		// verified product for it (verifiedPacks), e.g. LotR's original
		// Jumpstart pack over the Vol. 2 pack listed before it.
		if taken && (!verifiedPacks[p.ID] || verifiedPacks[c.products[at].MTGStocksID]) {
			return
		}
		result := SearchResult{
			MTGStocksID: p.ID,
			Name:        p.Name,
			SetName:     s.Name,
			SetCode:     s.Abbreviation,
			ReleasedAt:  s.Date,
			ProductType: productType,
		}
		if price, ok := c.prices[p.ID]; ok {
			result.MarketPrice = &price
			result.NoSales = c.listingOnly[p.ID]
		}
		if taken {
			c.products[at] = result
			return
		}
		seen[key] = len(c.products)
		c.products = append(c.products, result)
	}

	for _, s := range sets {
		for _, p := range s.Products {
			if s.Date != "" {
				c.released[p.ID] = s.Date
			}
			if p.LatestPrice != nil {
				if price, ok := pickPrice(p.LatestPrice.Low, p.LatestPrice.Market, p.LatestPrice.Average); ok {
					c.prices[p.ID] = price
					if m := p.LatestPrice.Market; m == nil || *m <= 0 {
						c.listingOnly[p.ID] = true
					}
				}
			}
		}
		// Pass 1: explicitly-typed products win deduplication
		for _, p := range s.Products {
			if p.Type == nil {
				continue
			}
			if _, ok := knownPackTypes[*p.Type]; !ok {
				continue
			}
			addProduct(s, p)
		}
		// Pass 2: null/unknown-typed products only fill slots not already taken
		for _, p := range s.Products {
			if p.Type != nil {
				if _, ok := knownPackTypes[*p.Type]; ok {
					continue
				}
			}
			addProduct(s, p)
		}

		// Booster boxes, one per set and kind. With several of one kind (a
		// Special Edition or Vol. 2 display next to the regular box), the
		// one with a verified pack count is the set's box; else the first.
		pick := map[string]msProduct{}
		var order []string
		for _, p := range s.Products {
			label, ok := deriveBoxType(p)
			if !ok {
				continue
			}
			prev, seen := pick[label]
			if !seen {
				order = append(order, label)
			}
			if !seen || (verifiedBoxes[p.ID].Packs > 0 && verifiedBoxes[prev.ID].Packs == 0) {
				pick[label] = p
			}
		}
		for _, label := range order {
			p := pick[label]
			box := SearchResult{
				MTGStocksID: p.ID, Name: p.Name, SetName: s.Name, SetCode: s.Abbreviation,
				ReleasedAt: s.Date, ProductType: label, Box: true, PacksPerBox: verifiedBoxes[p.ID].Packs,
			}
			if price, ok := c.prices[p.ID]; ok {
				box.MarketPrice = &price
				box.NoSales = c.listingOnly[p.ID] // e.g. Planeshift "at" a $2,350 asking price
			}
			c.boxes = append(c.boxes, box)
		}
	}
	flagPriceDoubts(c)
	return c, nil
}

// A box normally costs 0.5–1.5× its packs bought singly (median 0.82 over
// 245 boxes); outside these bounds (~2% of boxes) one of the two prices is
// very likely wrong, e.g. MTGStocks' Tempest box at 16.5× its packs, or a
// Special Edition box matched to regular packs. Sealed vintage boxes run up to ~2.8×, so the high bound
// is loose.
const (
	boxPackRatioLow  = 0.4
	boxPackRatioHigh = 2.5
)

// flagPriceDoubts marks boxes and packs whose prices disagree, so nothing is
// recommended or alerted on numbers that don't add up.
func flagPriceDoubts(c *catalog) {
	packs := map[int]int{} // MTGStocks id -> index in c.products
	for i, p := range c.products {
		packs[p.MTGStocksID] = i
	}
	for bi := range c.boxes {
		box := &c.boxes[bi]
		pi, ok := packs[verifiedBoxes[box.MTGStocksID].Pack] // the pack MTGJSON says it holds
		if !ok || box.MarketPrice == nil || c.products[pi].MarketPrice == nil || box.PacksPerBox == 0 {
			continue
		}
		pack := &c.products[pi]
		perPack := *box.MarketPrice / float64(box.PacksPerBox)
		ratio := perPack / *pack.MarketPrice
		switch {
		case ratio > boxPackRatioHigh:
			box.PriceDoubt = fmt.Sprintf("box price ($%.0f) is %.1f× its %d packs ($%.2f each): it may be priced as a case or a different product",
				*box.MarketPrice, ratio, box.PacksPerBox, *pack.MarketPrice)
			pack.PriceDoubt = fmt.Sprintf("its box's price ($%.0f) is %.1f× this pack's for %d packs: one of the two is likely wrong",
				*box.MarketPrice, ratio, box.PacksPerBox)
		case ratio < boxPackRatioLow:
			box.PriceDoubt = fmt.Sprintf("box price ($%.0f, $%.2f a pack) is only %.0f%% of its single pack's ($%.2f): one of the two is likely wrong",
				*box.MarketPrice, perPack, ratio*100, *pack.MarketPrice)
			pack.PriceDoubt = fmt.Sprintf("this pack ($%.2f) costs %.1f× its box's per-pack price ($%.2f): one of the two is likely wrong",
				*pack.MarketPrice, 1/ratio, perPack)
		}
	}
}

// CatalogHandler lets admins see and seed the saved MTGStocks catalog.
type CatalogHandler struct {
	pool *pgxpool.Pool
}

// UseCatalogStore persists the catalog to pool and falls back to it.
func UseCatalogStore(pool *pgxpool.Pool) {
	catalogMu.Lock()
	catalogPool = pool
	catalogMu.Unlock()
}

// NewCatalogHandler also enables the catalog store (see UseCatalogStore).
func NewCatalogHandler(pool *pgxpool.Pool) *CatalogHandler {
	UseCatalogStore(pool)
	return &CatalogHandler{pool: pool}
}

type catalogStatus struct {
	Available bool       `json:"available"`
	FetchedAt *time.Time `json:"fetchedAt"`
	Source    string     `json:"source"`
	Products  int        `json:"products"`
}

func statusOf(c *catalog) catalogStatus {
	if c == nil {
		return catalogStatus{}
	}
	t := c.fetchedAt
	return catalogStatus{Available: true, FetchedAt: &t, Source: c.source, Products: len(c.products)}
}

// Status reports where the catalog came from and how old it is.
func (h *CatalogHandler) Status(w http.ResponseWriter, _ *http.Request) {
	c, _ := getCatalog()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(statusOf(c))
}

// Upload stores an admin-provided MTGStocks /sealed snapshot and applies its
// prices to the collection.
func (h *CatalogHandler) Upload(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCatalogUpload))
	if err != nil {
		http.Error(w, "catalog file too large", http.StatusRequestEntityTooLarge)
		return
	}
	c, err := parseCatalog(raw)
	if err != nil || len(c.products) == 0 {
		http.Error(w, "not an MTGStocks sealed catalog — upload the JSON from api.mtgstocks.com/sealed", http.StatusBadRequest)
		return
	}
	c.fetchedAt, c.source = time.Now(), "upload"

	if err := db.SaveCatalog(r.Context(), h.pool, db.SavedCatalog{Body: raw, FetchedAt: c.fetchedAt, Source: c.source}); err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	catalogMu.Lock()
	currentCatalog = c
	catalogMu.Unlock()

	if err := applyCatalogPrices(r.Context(), h.pool, c.prices, c.listingOnly); err != nil {
		log.Printf("catalog upload: updating collection prices: %v", err)
	}
	log.Printf("catalog upload: %d sealed products", len(c.products))

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(statusOf(c))
}
