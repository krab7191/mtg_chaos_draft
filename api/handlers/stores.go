package handlers

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"mtg-chaos-draft/db"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Store listings: online stores' single booster packs, read from feeds the
// stores publish (Shopify's public product JSON), matched to MTGStocks
// products, and compared with TCGplayer's market price to spot deals.
//
// Stores rate-limit quick clients hard (Collector Store refuses a second
// page even 30s after the first), so a store is read one page at a time,
// storePageDelay apart, once a day in the background. A refused page is
// retried once after storeRetryDelay; any other failure stops that store's
// run and keeps its last complete listing until the next day.

// shopifyStore is a store on Shopify and the collection holding its Magic products.
type shopifyStore struct {
	Name       string
	Domain     string // e.g. www.collectorstore.com
	Collection string // e.g. games-magic-the-gathering
}

// shopifyStores read daily. Collector Store and Galactic Toys refuse the
// server (403), even through the home proxy, so they're search links only:
// {Name: "Collector Store", Domain: "www.collectorstore.com", Collection: "games-magic-the-gathering"},
// {Name: "Galactic Toys", Domain: "galactictoys.com", Collection: "magic-sealed-booster-packs"},
var shopifyStores []shopifyStore

var (
	storePageDelay  = 2 * time.Minute
	storeRetryDelay = 10 * time.Minute
	storeMaxPages   = 20
	// Store requests go through MTGSTOCKS_PROXY (the home connection over
	// WireGuard) when set, like MTGStocks: some stores refuse data-center
	// addresses. If the tunnel is down they fail fast and keep the last listing.
	storeClient = newProxiedClient(os.Getenv("MTGSTOCKS_PROXY"), 60*time.Second)
	// storeBaseURL overrides https://<domain> in tests.
	storeBaseURL = func(domain string) string { return "https://" + domain }
)

// dealDiscount: a listing this far under TCGplayer's market price is a deal.
const dealDiscount = 0.15

// suspiciousDiscount: an English listing this far under market is flagged
// for checking instead of called a deal.
const suspiciousDiscount = 0.6

// maxOfferAge: listings not refreshed for this long aren't shown (a store
// that keeps failing, or one no longer read, mustn't leave old prices up).
const maxOfferAge = 48 * time.Hour

// activeStoresOverride replaces activeStores in tests.
var activeStoresOverride []string

// activeStores are the stores the app currently reads.
func activeStores() []string {
	if activeStoresOverride != nil {
		return activeStoresOverride
	}
	var out []string
	for _, s := range shopifyStores {
		out = append(out, s.Name)
	}
	if cardKingdomURL != "" {
		out = append(out, cardKingdomName)
	}
	if cardTraderToken != "" {
		out = append(out, cardTraderName)
	}
	return out
}

// maxOverMarket: listings priced above this many times the market price
// aren't shown (wrong matches, joke prices).
const maxOverMarket = 2.0

// ── Shopify feed ──────────────────────────────────────────────

type shopifyProduct struct {
	Title    string `json:"title"`
	Handle   string `json:"handle"`
	Variants []struct {
		ID        int64  `json:"id"`
		Title     string `json:"title"`
		Price     string `json:"price"`
		Available bool   `json:"available"`
	} `json:"variants"`
}

// fetchShopify reads a store's whole collection, page by page.
func fetchShopify(ctx context.Context, s shopifyStore) ([]shopifyProduct, error) {
	var all []shopifyProduct
	for page := 1; page <= storeMaxPages; page++ {
		if page > 1 {
			select {
			case <-time.After(storePageDelay):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		url := fmt.Sprintf("%s/collections/%s/products.json?limit=250&page=%d", storeBaseURL(s.Domain), s.Collection, page)
		body, status, err := getStorePage(ctx, url)
		if err == nil && status == http.StatusTooManyRequests {
			select { // refused: wait a good while, then one more try
			case <-time.After(storeRetryDelay):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			body, status, err = getStorePage(ctx, url)
		}
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("%s page %d: status %d", s.Name, page, status)
		}
		var data struct {
			Products []shopifyProduct `json:"products"`
		}
		if err := json.Unmarshal(body, &data); err != nil {
			return nil, fmt.Errorf("%s page %d: %w", s.Name, page, err)
		}
		all = append(all, data.Products...)
		if len(data.Products) < 250 {
			return all, nil
		}
	}
	return all, nil
}

func getStorePage(ctx context.Context, url string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; pack-price-check)")
	req.Header.Set("Accept", "application/json")
	resp, err := storeClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	return body, resp.StatusCode, err
}

// shopifyOffers turns a store's products into pack listings it can match.
func shopifyOffers(s shopifyStore, products []shopifyProduct, idx *packIndex) []db.Offer {
	var out []db.Offer
	for _, p := range products {
		for _, v := range p.Variants {
			title := p.Title
			multi := len(p.Variants) > 1
			if multi {
				title += " - " + v.Title
			}
			pack, ok := idx.match(title)
			if !ok {
				continue
			}
			price, err := strconv.ParseFloat(v.Price, 64)
			if err != nil || price <= 0 {
				continue
			}
			url := storeBaseURL(s.Domain) + "/products/" + p.Handle
			if multi {
				url += fmt.Sprintf("?variant=%d", v.ID)
			}
			out = append(out, db.Offer{Store: s.Name, URL: url, MTGStocksID: pack.MTGStocksID, Title: title, Price: price, Available: v.Available, Language: languageOf(title)})
		}
	}
	return out
}

// ── Matching titles to packs ──────────────────────────────────

// languages by the words stores use for them; English when none appears.
// Foreign packs are fine for chaos drafts, so they're kept and labelled.
var languageWords = map[string]string{
	"japanese": "ja", "jpn": "ja", "jp": "ja",
	"german": "de", "deutsch": "de",
	"french": "fr", "francais": "fr",
	"italian": "it", "italiano": "it",
	"spanish": "es", "espanol": "es",
	"portuguese": "pt",
	"chinese":    "zh", "simplified": "zh", "traditional": "zh",
	"korean":  "ko",
	"russian": "ru",
	"foreign": "other",
}

// languageOf returns a listing title's pack language ("en" by default).
func languageOf(title string) string {
	for _, w := range strings.Fields(normTitle(title)) {
		if lang, ok := languageWords[w]; ok {
			return lang
		}
	}
	return "en"
}

// packWords may appear in a single pack's title besides the set name.
var packWords = map[string]bool{
	"booster": true, "pack": true, "draft": true, "set": true, "play": true, "collector": true, "collectors": true,
	"single": true, "sealed": true, "factory": true, "new": true, "english": true, "non": true, "edition": true,
	"1": true, "1pack": true, "one": true, "default": true, "title": true, "magic": true, "the": true, "gathering": true,
	"mtg": true, "and": true, "of": true,
	// Real pack names seen at stores: "3rd Edition Revised", Mirrodin Besieged's
	// Mirran/Phyrexian faction packs, "Ravnica: City of Guilds".
	"3rd": true, "faction": true, "mirran": true, "phyrexian": true, "city": true, "guilds": true,
}

// boxWord: a listing for a box (display) of packs rather than one pack.
var boxWord = regexp.MustCompile(`\b(box|display)\b`)

// boxNoise: what a box title adds to a pack's: the word box, and its pack
// count ("36 Packs", "30 Boosters", "(30 ct)"), which says nothing about
// which box it is. Not a bare number before "Booster": that's a set's name
// ("Masters 25 Booster Box", "Magic 2010 Booster Box").
var boxNoise = regexp.MustCompile(`\b(box|display)\b|\b\d+\s*(packs?|boosters|ct|count)\b`)

// notAPack: listings that aren't one sealed booster pack (or, with the box
// words taken out, one sealed booster box).
var notAPack = regexp.MustCompile(`\b(box|boxes|display|case|bundle|blister|lot|lots|theme|starter|tournament|prerelease|fat|gift|deck|decks|empty|opened|repack|repacked|resealed|wrapper|proxy|art|sample|jumpstart|commander|omega|collection|mystery|sleeve|sleeves|premium|foil|vip|anniversary|demo|intro|welcome|arena|sampler|player|promo|promos|tutorial|trial|kit|kits|convention)\b|\bspecial edition\b|\b(six|6) card\b|\bset of\b|\bpack of\b|\b\d+\s*x\b|\bx\s*\d+\b|\b\d+\s*(packs|boosters)\b|\(\d+\)`)

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// normTitle lowercases, spells "&" as "and", drops apostrophes and turns other
// punctuation into spaces, padded so " word " matches whole words.
func normTitle(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, "&", " and ")
	s = strings.NewReplacer("'", "", "’", "").Replace(s)
	return " " + strings.TrimSpace(nonAlnum.ReplaceAllString(s, " ")) + " "
}

// parenthetical matches a trailing " m10 " style code left from "(M10)".
var parenthetical = regexp.MustCompile(` m\d+ $`)

// coreSetYear: "2010 Core Set" is MTGStocks' "Magic 2010".
var coreSetYear = regexp.MustCompile(` (20\d\d) core set `)

// setKey normalizes a set name the same way titles are normalized.
func setKey(name string) string { return ordinals.Replace(normTitle(name)) }

// ordinals: spell "4th Edition" and "Fourth Edition" alike, on both sides.
var ordinals = strings.NewReplacer(" 4th ", " fourth ", " 5th ", " fifth ", " 6th ", " sixth ", " 7th ", " seventh ", " 8th ", " eighth ", " 9th ", " ninth ", " 10th ", " tenth ")

type setPacks struct {
	keys []string // normalized names: "shards of alara", ...
	// "booster", "draft", "set", "play", "collector"; boxes of them as
	// "booster box", "collector box", ...
	byKind map[string]SearchResult
}

// boxKindOf is the kind of pack a catalog box holds ("" if it isn't a box).
func boxKindOf(productType string) string {
	if productType == "Booster Box" {
		return "booster"
	}
	if t, ok := strings.CutSuffix(productType, " Box"); ok {
		return packKindOf(t)
	}
	return ""
}

// kindKey is a pack kind's key in setPacks.byKind, as a pack or as a box.
func kindKey(kind string, box bool) string {
	if box {
		return kind + " box"
	}
	return kind
}

// packIndex finds the catalog pack a store title names.
type packIndex struct {
	sets []*setPacks
	byID map[int]SearchResult // every product, for stores matched by id
}

// product is the tracked product a verified store id maps to.
func (idx *packIndex) product(storeIDs map[int]int, storeID int) (SearchResult, bool) {
	id, ok := storeIDs[storeID]
	if !ok {
		return SearchResult{}, false
	}
	p, ok := idx.byID[id]
	return p, ok
}

func packKindOf(productType string) string {
	switch productType {
	case "Booster Pack":
		return "booster"
	case "Draft Booster":
		return "draft"
	case "Set Booster":
		return "set"
	case "Play Booster":
		return "play"
	case "Collector Booster":
		return "collector"
	}
	return ""
}

func newPackIndex(products []SearchResult) *packIndex {
	bySet := map[string]*setPacks{}
	for _, p := range products {
		kind := packKindOf(p.ProductType)
		if box := boxKindOf(p.ProductType); box != "" {
			kind = kindKey(box, true)
		}
		if kind == "" || isJumpstart(p.SetName, p.ProductType) {
			continue
		}
		sp := bySet[p.SetName]
		if sp == nil {
			name := setKey(p.SetName)
			sp = &setPacks{keys: []string{name}, byKind: map[string]SearchResult{}}
			for _, alt := range []string{
				strings.TrimSuffix(name, " edition ") + " ",         // "Revised Edition" → "Revised"
				strings.Replace(name, " classic ", " ", 1),          // "Classic Sixth Edition" → "Sixth Edition"
				strings.Replace(name, " universes beyond ", " ", 1), // "Universes Beyond: Fallout" → "Fallout"
				parenthetical.ReplaceAllString(name, " "),           // "Magic 2010 (M10)" → "Magic 2010"
			} {
				if strings.TrimSpace(alt) != "" && !slices.Contains(sp.keys, alt) {
					sp.keys = append(sp.keys, alt)
				}
			}
			bySet[p.SetName] = sp
		}
		sp.byKind[kind] = p
	}
	// Stores often drop a subtitle: "Duskmourn" for "Duskmourn: House of
	// Horror". Use the part before the colon too, unless another set has
	// that name or the same short name ("Theros" vs "Theros: Beyond Death").
	full, short := map[string]bool{}, map[string][]*setPacks{}
	for name, sp := range bySet {
		full[sp.keys[0]] = true
		if i := strings.Index(name, ":"); i > 0 {
			k := setKey(name[:i])
			short[k] = append(short[k], sp)
		}
	}
	for k, sps := range short {
		if len(sps) == 1 && !full[k] {
			sps[0].keys = append(sps[0].keys, k)
		}
	}
	idx := &packIndex{byID: map[int]SearchResult{}}
	for _, p := range products {
		idx.byID[p.MTGStocksID] = p
	}
	for _, sp := range bySet {
		idx.sets = append(idx.sets, sp)
	}
	// Fixed order, so ties never depend on map order.
	sort.Slice(idx.sets, func(i, j int) bool { return idx.sets[i].keys[0] < idx.sets[j].keys[0] })
	return idx
}

// match returns the pack a listing title names, if it clearly names one
// single booster pack of a known set, or the booster box of one (then the
// result has Box set).
func (idx *packIndex) match(title string) (SearchResult, bool) {
	t := coreSetYear.ReplaceAllString(setKey(title), " magic $1 ")
	t = strings.ReplaceAll(t, " spiderman ", " spider man ") // "Marvel's Spiderman"
	// A booster box: matched like its pack, then looked up as the box.
	box := boxWord.MatchString(t)
	if box {
		t = boxNoise.ReplaceAllString(t, " ")
	}
	if notAPack.MatchString(t) || !strings.Contains(t, " booster ") && !strings.Contains(t, " pack ") {
		return SearchResult{}, false
	}
	t = strings.NewReplacer(" magic the gathering ", " ", " mtg ", " ").Replace(t)

	// The longest set name in the title wins: "Alara Reborn" over "Alara".
	var best *setPacks
	bestKey := ""
	for _, sp := range idx.sets {
		for _, k := range sp.keys {
			if len(k) > len(bestKey) && strings.Contains(t, k) {
				best, bestKey = sp, k
			}
		}
	}
	if best == nil {
		return SearchResult{}, false
	}
	rest := strings.Replace(t, bestKey, " ", 1) // what's left says the pack kind

	has := func(w string) bool { return strings.Contains(rest, " "+w+" ") }
	var kind string
	switch {
	case has("collector") || has("collectors"):
		kind = "collector"
	case has("set") && has("booster"):
		kind = "set"
	case has("play"):
		kind = "play"
	case has("draft"):
		kind = "draft"
	default:
		// A plain "Booster Pack": the set's only ordinary booster.
		var plain []string
		for _, k := range []string{"booster", "draft", "play"} {
			if _, ok := best.byKind[kindKey(k, box)]; ok {
				plain = append(plain, k)
			}
		}
		if len(plain) != 1 {
			return SearchResult{}, false
		}
		if _, hasSet := best.byKind[kindKey("set", box)]; hasSet && plain[0] == "draft" {
			return SearchResult{}, false // draft or set booster? can't tell
		}
		kind = plain[0]
	}
	// Whatever else the title says must be ordinary pack words: an unexpected
	// word ("Demo Game", "Sampler", "Two Player") means some other product.
	for _, w := range strings.Fields(rest) {
		if !packWords[w] && languageWords[w] == "" {
			return SearchResult{}, false
		}
	}
	p, ok := best.byKind[kindKey(kind, box)]
	if !ok && kind == "draft" {
		// Older sets' draft boosters are plain "Booster Pack"s in MTGStocks.
		p, ok = best.byKind[kindKey("booster", box)]
	}
	return p, ok
}

// ── Card Kingdom ──────────────────────────────────────────────

// Card Kingdom publishes its whole sealed catalog (price, stock, page) as one
// JSON file, so it's a single request a day.
const cardKingdomName = "Card Kingdom"

var cardKingdomURL = "https://api.cardkingdom.com/api/sealed_pricelist"

type ckItem struct {
	ID          int    `json:"id"`
	URL         string `json:"url"`
	Name        string `json:"name"`
	PriceRetail string `json:"price_retail"`
	QtyRetail   int    `json:"qty_retail"`
}

func fetchCardKingdom(ctx context.Context, idx *packIndex) ([]db.Offer, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cardKingdomURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; pack-price-check)")
	resp, err := storeClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("%s: status %d", cardKingdomName, resp.StatusCode)
	}
	var data struct {
		Meta struct {
			BaseURL string `json:"base_url"`
		} `json:"meta"`
		Data []ckItem `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(&data); err != nil {
		return nil, 0, fmt.Errorf("%s: %w", cardKingdomName, err)
	}
	base := data.Meta.BaseURL
	if base == "" {
		base = "https://www.cardkingdom.com/"
	}
	var out []db.Offer
	for _, it := range data.Data {
		pack, ok := idx.product(verifiedCardKingdom, it.ID)
		if !ok {
			continue
		}
		price, err := strconv.ParseFloat(it.PriceRetail, 64)
		if err != nil || price <= 0 {
			continue
		}
		out = append(out, db.Offer{Store: cardKingdomName, URL: base + it.URL, MTGStocksID: pack.MTGStocksID,
			Title: it.Name, Price: price, Available: it.QtyRetail > 0, Language: languageOf(it.Name)})
	}
	return out, len(data.Data), nil
}

// ── Daily refresh ─────────────────────────────────────────────

// RefreshStoreOffers re-reads the Shopify stores (daily: they rate-limit
// hard). A store that fails keeps its last complete listing.
func RefreshStoreOffers(ctx context.Context, pool *pgxpool.Pool) {
	refreshStores(ctx, pool, true, false)
}

// RefreshMarketplaces re-reads Card Kingdom and CardTrader, whose prices
// move within hours, then checks alerts so new deals reach the phone soon,
// and that prices are still coming in.
func RefreshMarketplaces(ctx context.Context, pool *pgxpool.Pool) {
	refreshStores(ctx, pool, false, true)
	if err := NotifyStale(ctx, pool); err != nil {
		log.Printf("price alerts: checking for old prices: %v", err)
	}
	if _, err := NotifyAlerts(ctx, pool); err != nil {
		log.Printf("price alerts: %v", err)
	}
}

func refreshStores(ctx context.Context, pool *pgxpool.Pool, shopify, marketplaces bool) {
	// Stores no longer read leave no listings behind.
	if err := db.DeleteOffersExcept(ctx, pool, activeStores()); err != nil {
		log.Printf("store listings: clearing old stores: %v", err)
	}
	c, err := getCatalog()
	if err != nil {
		log.Printf("store listings: no catalog: %v", err)
		return
	}
	idx := newPackIndex(c.sealed())
	save := func(store string, offers []db.Offer, from int) {
		if err := db.ReplaceStoreOffers(ctx, pool, store, offers); err != nil {
			log.Printf("store listings: saving %s: %v", store, err)
			return
		}
		log.Printf("store listings: %s: %d packs matched from %d products", store, len(offers), from)
	}
	for _, s := range shopifyStores {
		if !shopify {
			break
		}
		products, err := fetchShopify(ctx, s)
		if err != nil {
			log.Printf("store listings: %v (keeping the last listing)", err)
			continue
		}
		save(s.Name, shopifyOffers(s, products, idx), len(products))
	}
	if !marketplaces {
		return
	}
	if cardKingdomURL != "" {
		if offers, n, err := fetchCardKingdom(ctx, idx); err != nil {
			log.Printf("store listings: %v (keeping the last listing)", err)
		} else {
			save(cardKingdomName, offers, n)
		}
	}
	if cardTraderToken != "" {
		if offers, n, err := fetchCardTrader(ctx, pool, c, idx); err != nil {
			log.Printf("store listings: %v (keeping the last listing)", err)
		} else {
			save(cardTraderName, offers, n)
		}
	}
}

// ── API ───────────────────────────────────────────────────────

// Deal is a store listing with how it compares to the market price.
type Deal struct {
	db.Offer
	SetName     string  `json:"setName"`
	ProductType string  `json:"productType"`
	ReleasedAt  string  `json:"releasedAt"`
	MarketPrice float64 `json:"marketPrice"`
	// Delivered is what one pack costs with the store's confirmed shipping
	// and tax (see storeCosts); the listed price when not confirmed yet
	// (CostsIncluded false). Deals and discounts are worked out on it.
	Delivered     float64 `json:"delivered"`
	CostsIncluded bool    `json:"costsIncluded,omitempty"`
	// PacksPerBox is set for a booster box listing.
	PacksPerBox int `json:"packsPerBox,omitempty"`
	// Discount of the delivered price below market: 0.2 = 20% under;
	// negative = above market.
	Discount float64 `json:"discount"`
	IsDeal   bool    `json:"isDeal"`
	// TCGURL is the pack's TCGplayer page, where known.
	TCGURL string `json:"tcgUrl,omitempty"`
	// Contents is the value of the cards inside (0 if unknown).
	Contents float64 `json:"contents,omitempty"`
	// Suspicious: an English listing so far under market that it's more
	// likely a mistake than a deal; worth checking by hand.
	Suspicious bool `json:"suspicious,omitempty"`
	// Stock is how many packs of its set and pack type are in the collection.
	Stock int `json:"stock,omitempty"`
}

// offersWithMarket joins listings with market prices, best discount first.
func offersWithMarket(offers []db.Offer, products []SearchResult) []Deal {
	now := time.Now().UTC()
	today := now.Format(time.DateOnly)
	active := map[string]bool{}
	for _, s := range activeStores() {
		active[s] = true
	}
	idx := newPackIndex(products)
	byID := map[int]SearchResult{}
	for _, p := range products {
		byID[p.MTGStocksID] = p
	}
	out := []Deal{}
	for _, o := range offers {
		// Only stores still read, and only listings refreshed recently.
		if !active[o.Store] || (!o.SeenAt.IsZero() && now.Sub(o.SeenAt) > maxOfferAge) {
			continue
		}
		p, ok := byID[o.MTGStocksID]
		// No market price, or only asking prices (no recent sales): there's
		// nothing real to compare with, so the listing isn't shown.
		if !ok || p.MarketPrice == nil || *p.MarketPrice <= 0 || p.NoSales || p.PriceDoubt != "" {
			continue
		}
		// Re-check stored listings of title-matched stores against today's
		// matcher, so a matcher fix hides bad matches saved earlier (e.g. a
		// demo booster) at once. Card Kingdom and CardTrader are matched by
		// their own product ids (storeids.go) when read.
		if o.Store != cardKingdomName && o.Store != cardTraderName {
			if m, ok := idx.match(o.Title); !ok || m.MTGStocksID != o.MTGStocksID {
				continue
			}
		}
		// Not released yet: its "market" price is preorder hype. Not shown.
		if p.ReleasedAt > today {
			continue
		}
		d := Deal{Offer: o, SetName: p.SetName, ProductType: p.ProductType, ReleasedAt: p.ReleasedAt, MarketPrice: *p.MarketPrice, TCGURL: tcgLink(o.MTGStocksID)}
		d.Delivered, d.CostsIncluded = delivered(o.Price, o.Store, p.Box)
		d.PacksPerBox = p.PacksPerBox
		d.Discount = 1 - d.Delivered / *p.MarketPrice
		// More than maxOverMarket× the market price is almost always a wrong
		// match (a box or a different product) or a joke price. Not shown.
		if o.Price > maxOverMarket**p.MarketPrice {
			continue
		}
		if v := packValue(o.MTGStocksID); v > 0 {
			d.Contents = v
		}
		// An English pack 60%+ under market is more likely a mislisting (or a
		// market price that's off) than a bargain: shown, flagged, not a deal.
		d.Suspicious = cmp.Or(o.Language, "en") == "en" && d.Discount >= suspiciousDiscount
		d.IsDeal = o.Available && d.Discount >= dealDiscount && !d.Suspicious
		out = append(out, d)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Discount > out[j].Discount })
	return out
}

// bestDeals is each product's cheapest in-stock listing that counts as a deal.
// Listings come sorted by discount, and one product's listings share a market
// price, so its first deal is its cheapest delivered.
func bestDeals(offers []db.Offer, products []SearchResult) map[int]*Deal {
	out := map[int]*Deal{}
	all := offersWithMarket(offers, products)
	for i := range all {
		d := &all[i]
		if _, seen := out[d.MTGStocksID]; d.IsDeal && !seen {
			out[d.MTGStocksID] = d
		}
	}
	return out
}

// StoreOffers lists store listings of single packs with their discount.
func (h *TrendsHandler) StoreOffers(w http.ResponseWriter, r *http.Request) {
	c, err := getCatalog()
	if err != nil {
		http.Error(w, "couldn't reach MTGStocks — try again shortly", http.StatusBadGateway)
		return
	}
	offers, err := db.ListStoreOffers(r.Context(), h.pool)
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	watches, err := db.ListWatches(r.Context(), h.pool)
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	collection, err := db.ListCollection(r.Context(), h.pool)
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	listed := offersWithMarket(offers, c.sealed())
	stock, products := newStockIndex(collection), map[int]SearchResult{}
	for _, p := range c.sealed() {
		products[p.MTGStocksID] = p
	}
	for i := range listed {
		listed[i].Stock = stock.of(products[listed[i].MTGStocksID])
	}
	resp := struct {
		Offers       []Deal                `json:"offers"`
		Stores       []string              `json:"stores"`
		Watched      []int                 `json:"watched"`
		DealDiscount float64               `json:"dealDiscount"`
		Confirmed    map[string]StoreCosts `json:"confirmed"`
	}{Offers: listed, Stores: []string{}, Watched: []int{}, DealDiscount: dealDiscount, Confirmed: storeCosts}
	for id := range watches {
		resp.Watched = append(resp.Watched, id)
	}
	sort.Ints(resp.Watched)
	for _, s := range shopifyStores {
		resp.Stores = append(resp.Stores, s.Name)
	}
	if cardKingdomURL != "" {
		resp.Stores = append(resp.Stores, cardKingdomName)
	}
	if cardTraderToken != "" {
		resp.Stores = append(resp.Stores, cardTraderName)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// ── Alert languages ───────────────────────────────────────────

// The admin's language filter, kept on the server so phone deal alerts follow
// it (filters otherwise live in the browser). Unset or null = every language.
const alertLanguagesKey = "alertLanguages"

func alertLanguages(ctx context.Context, pool *pgxpool.Pool) (map[string]bool, error) {
	var langs []string
	if _, err := db.GetSetting(ctx, pool, alertLanguagesKey, &langs); err != nil || langs == nil {
		return nil, err // unset leaves langs nil: every language
	}
	m := map[string]bool{}
	for _, l := range langs {
		m[l] = true
	}
	return m, nil
}

// inLanguages keeps offers in the given languages (all when langs is nil).
func inLanguages(offers []db.Offer, langs map[string]bool) []db.Offer {
	if langs == nil {
		return offers
	}
	out := make([]db.Offer, 0, len(offers))
	for _, o := range offers {
		if langs[cmp.Or(o.Language, "en")] {
			out = append(out, o)
		}
	}
	return out
}

// AlertLanguages reads (GET) or sets (PUT {"languages": [...] | null}) the
// languages deal alerts cover.
func (h *TrendsHandler) AlertLanguages(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPut {
		var body struct {
			Languages []string `json:"languages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Languages) > 20 {
			http.Error(w, "invalid body", http.StatusBadRequest)
			return
		}
		if err := db.SetSetting(r.Context(), h.pool, alertLanguagesKey, body.Languages); err != nil {
			http.Error(w, "db error", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var langs []string
	if _, err := db.GetSetting(r.Context(), h.pool, alertLanguagesKey, &langs); err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"languages": langs})
}
