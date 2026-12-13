package handlers

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"mtg-chaos-draft/db"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Expected value (EV) of a pack's contents: MTGJSON's pull rates (which
// cards each slot can hold, and how often) times TCGplayer's market price of
// each card. Recomputed daily. Backtest (90 days, 2024–2026 sets): a pack
// whose EV rose over the last two weeks tended to rise over the next 3–4
// weeks (rank correlation ~+0.28; ~2% better than a pack whose EV fell). A
// pack priced under its EV predicted little. Shown as information for now.

var (
	// evEnabled: tests turn the daily EV run off (it downloads from MTGJSON).
	evEnabled    = true
	mtgjsonBase  = "https://mtgjson.com/api/v5"
	evFetchDelay = 3 * time.Second // between pull-rate downloads
	evClient     = &http.Client{Timeout: 15 * time.Minute}
)

const (
	evMomentumDays = 14 // EV change is measured over this many days
	evRecheckDays  = 7  // new sets' pull rates are refetched this often
	evNewSetDays   = 60 // ... while released within this many days (or upcoming)
)

type mjSheet struct {
	Cards       map[string]float64 `json:"cards"`
	Foil        bool               `json:"foil"`
	TotalWeight float64            `json:"totalWeight"`
}

type mjBooster struct {
	Boosters []struct {
		Contents map[string]int `json:"contents"`
		Weight   float64        `json:"weight"`
	} `json:"boosters"`
	BoostersTotalWeight float64            `json:"boostersTotalWeight"`
	Sheets              map[string]mjSheet `json:"sheets"`
	// SourceSetCodes: the sets its cards come from. Bonus sheets (special
	// guests, The List, …) draw cards printed in other sets, whose names
	// aren't in this set's file.
	SourceSetCodes []string `json:"sourceSetCodes,omitempty"`
}

// sourceNamesSince: boosters stored before this were saved without names for
// cards from other sets, so they're fetched again once.
var sourceNamesSince = time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)

// unnamed is the cards in boosters' sheets that names doesn't name.
func unnamed(boosters map[string]mjBooster, names map[string]string) map[string]bool {
	out := map[string]bool{}
	for _, b := range boosters {
		for _, sh := range b.Sheets {
			for uuid := range sh.Cards {
				if names[uuid] == "" {
					out[uuid] = true
				}
			}
		}
	}
	return out
}

// otherSources is the sets boosters draw from besides code, sorted.
func otherSources(code string, boosters map[string]mjBooster) []string {
	seen := map[string]bool{strings.ToUpper(code): true}
	var out []string
	for _, b := range boosters {
		for _, c := range b.SourceSetCodes {
			if c = strings.ToUpper(c); !seen[c] {
				seen[c] = true
				out = append(out, c)
			}
		}
	}
	sort.Strings(out)
	return out
}

// mjKinds maps MTGJSON booster types to the catalog's pack kinds.
var mjKinds = map[string]string{"play": "play", "collector": "collector", "set": "set", "draft": "draft", "default": "booster",
	"premium": "premium"}

// evKindOf is a catalog pack's kind for pull rates: packKindOf's, plus
// Shards of Alara's "Premium Foil Booster Pack" (MTGJSON's "premium" booster:
// 15 foils from the whole Alara block; the only such pack on MTGStocks). Not
// in packKindOf: store titles with "premium foil" aren't matched to packs.
func evKindOf(productType string) string {
	if productType == "Premium Foil Booster Pack" {
		return "premium"
	}
	return packKindOf(productType)
}

// premiumSince: pull rates stored before then left out "premium" boosters;
// sets with a premium pack are fetched again once.
var premiumSince = time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)

// evTargets groups the catalog's single packs by lowercase set code and kind.
func evTargets(c *catalog) map[string]map[string]SearchResult {
	out := map[string]map[string]SearchResult{}
	for _, p := range c.products {
		kind := evKindOf(p.ProductType)
		code := strings.ToLower(strings.TrimSpace(p.SetCode))
		if kind == "" || code == "" || isJumpstart(p.SetName, p.ProductType) {
			continue
		}
		if out[code] == nil {
			out[code] = map[string]SearchResult{}
		}
		out[code][kind] = p
	}
	return out
}

// fetchBoosters downloads a set's pull rates (only the booster types used)
// and its card names by uuid.
func fetchBoosters(ctx context.Context, code string) (map[string]mjBooster, map[string]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/%s.json.gz", mtgjsonBase, strings.ToUpper(code)), nil)
	if err != nil {
		return nil, nil, err
	}
	resp, err := evClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return map[string]mjBooster{}, map[string]string{}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("mtgjson %s: status %d", code, resp.StatusCode)
	}
	zr, err := gzip.NewReader(resp.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("mtgjson %s: %w", code, err)
	}
	var data struct {
		Data struct {
			Booster map[string]mjBooster `json:"booster"`
			Cards   []struct {
				UUID string `json:"uuid"`
				Name string `json:"name"`
			} `json:"cards"`
		} `json:"data"`
	}
	if err := json.NewDecoder(zr).Decode(&data); err != nil {
		return nil, nil, fmt.Errorf("mtgjson %s: %w", code, err)
	}
	out := map[string]mjBooster{}
	for t, b := range data.Data.Booster {
		if _, ok := mjKinds[t]; ok {
			out[t] = b
		}
	}
	names := make(map[string]string, len(data.Data.Cards))
	for _, c := range data.Data.Cards {
		names[c.UUID] = c.Name
	}
	return out, names, nil
}

// refreshBoosters fetches pull rates for sets that have none stored yet, and
// weekly for new or upcoming sets (MTGJSON adds them around release). A
// failed download stops fetching for today; stored data is still used.
func refreshBoosters(ctx context.Context, pool *pgxpool.Pool, targets map[string]map[string]SearchResult, now time.Time) (map[string]map[string]mjBooster, map[string]string, error) {
	stored, err := db.LoadBoosters(ctx, pool)
	if err != nil {
		return nil, nil, err
	}
	names := map[string]string{}
	codes := make([]string, 0, len(targets))
	for code := range targets {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	out := map[string]map[string]mjBooster{}
	fetched, stopped := 0, false
	for _, code := range codes {
		s, ok := stored[code]
		var b map[string]mjBooster
		var setNames map[string]string
		if ok {
			_ = json.Unmarshal(s.Boosters, &b)
			_ = json.Unmarshal(s.Names, &setNames)
		}
		newest := ""
		for _, p := range targets[code] {
			newest = max(newest, p.ReleasedAt)
		}
		recent := newest >= now.AddDate(0, 0, -evNewSetDays).Format(time.DateOnly)
		due := !ok || (now.Sub(s.FetchedAt) >= evRecheckDays*24*time.Hour && (recent || len(b) == 0)) ||
			len(b) > 0 && len(setNames) == 0 || // stored before names were kept
			len(unnamed(b, setNames)) > 0 && s.FetchedAt.Before(sourceNamesSince) || // before other sets' names were
			targets[code]["premium"].MTGStocksID != 0 && s.FetchedAt.Before(premiumSince) // before premium boosters were
		if due && !stopped {
			if fetched > 0 {
				select {
				case <-time.After(evFetchDelay):
				case <-ctx.Done():
					return nil, nil, ctx.Err()
				}
			}
			fresh, freshNames, err := fetchBoosters(ctx, code)
			if err == nil {
				fetched++
				// Names for cards from other sets, from those sets' files.
				for _, src := range otherSources(code, fresh) {
					missing := unnamed(fresh, freshNames)
					if len(missing) == 0 {
						break
					}
					select {
					case <-time.After(evFetchDelay):
					case <-ctx.Done():
						return nil, nil, ctx.Err()
					}
					var srcNames map[string]string
					if _, srcNames, err = fetchBoosters(ctx, src); err != nil {
						break
					}
					fetched++
					for uuid := range missing {
						if n := srcNames[uuid]; n != "" {
							freshNames[uuid] = n
						}
					}
				}
			}
			if err != nil {
				log.Printf("pack EV: %v (using stored pull rates; retrying tomorrow)", err)
				stopped = true
			} else {
				raw, _ := json.Marshal(fresh)
				rawNames, _ := json.Marshal(freshNames)
				if err := db.SaveBoosters(ctx, pool, code, raw, rawNames); err != nil {
					return nil, nil, err
				}
				b, setNames = fresh, freshNames
			}
		}
		out[code] = b
		for u, n := range setNames {
			names[u] = n
		}
	}
	if fetched > 0 {
		log.Printf("pack EV: fetched pull rates for %d sets", fetched)
	}
	return out, names, nil
}

// evPack is one catalog pack and the pull rates that fill it.
type evPack struct {
	id      int
	booster mjBooster
}

// assignBoosters pairs each set's booster types with its catalog packs. Older
// sets' draft boosters are the catalog's plain "Booster Pack" and vice versa.
func assignBoosters(targets map[string]map[string]SearchResult, boosters map[string]map[string]mjBooster) []evPack {
	var out []evPack
	for code, packs := range targets {
		for t, b := range boosters[code] {
			kind := mjKinds[t]
			p, ok := packs[kind]
			if !ok && kind == "draft" {
				p, ok = packs["booster"]
			}
			if !ok && kind == "booster" {
				p, ok = packs["draft"]
			}
			if ok && len(b.Boosters) > 0 && b.BoostersTotalWeight > 0 {
				out = append(out, evPack{id: p.MTGStocksID, booster: b})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out
}

// evHistoryWeeks: the first run seeds EV for the file's day and each of the
// weeks before it (from MTGJSON's 90-day file), enough for the 2-week change.
const evHistoryWeeks = 12

// pricesAt streams MTGJSON's AllPrices / AllPricesToday JSON and keeps, for
// each wanted printing, its newest non-foil and foil (or etched) TCGplayer
// price on or before each target day. Each card is reduced to those few
// values as it streams past: 90 days of history for every card would not fit
// in the server's memory. targets gets the file's date (its newest day).
func pricesAt(r io.Reader, want map[string]bool, targets func(fileDay string) []string) ([]string, map[string][]cardPrice, error) {
	dec := json.NewDecoder(bufio.NewReaderSize(r, 1<<20))
	if _, err := dec.Token(); err != nil {
		return nil, nil, fmt.Errorf("prices: %w", err)
	}
	var days []string
	for {
		t, err := dec.Token()
		if err != nil {
			return nil, nil, fmt.Errorf("prices: no data: %w", err)
		}
		key, _ := t.(string)
		if key == "data" {
			break
		}
		if key == "meta" {
			var meta struct {
				Date string `json:"date"`
			}
			if err := dec.Decode(&meta); err != nil {
				return nil, nil, fmt.Errorf("prices meta: %w", err)
			}
			days = targets(meta.Date)
			continue
		}
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return nil, nil, err
		}
	}
	if days == nil {
		days = targets(time.Now().UTC().Format(time.DateOnly))
	}
	if _, err := dec.Token(); err != nil {
		return nil, nil, err
	}
	var entry struct {
		Paper struct {
			TCG struct {
				Retail struct {
					Normal map[string]float64 `json:"normal"`
					Foil   map[string]float64 `json:"foil"`
					Etched map[string]float64 `json:"etched"`
				} `json:"retail"`
			} `json:"tcgplayer"`
		} `json:"paper"`
	}
	out := map[string][]cardPrice{}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		uuid, _ := t.(string)
		if !want[uuid] {
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return nil, nil, err
			}
			continue
		}
		entry.Paper.TCG.Retail.Normal, entry.Paper.TCG.Retail.Foil, entry.Paper.TCG.Retail.Etched = nil, nil, nil
		if err := dec.Decode(&entry); err != nil {
			return nil, nil, err
		}
		rt := entry.Paper.TCG.Retail
		ps := make([]cardPrice, len(days))
		for i, d := range days {
			ps[i] = cardPrice{normal: onOrBefore(d, rt.Normal), foil: onOrBefore(d, rt.Foil, rt.Etched)}
		}
		out[uuid] = ps
	}
	return days, out, nil
}

// onOrBefore is the newest positive price on or before day across the
// series; on the same day the first series wins (foil over etched).
func onOrBefore(day string, series ...map[string]float64) float64 {
	best, v := "", 0.0
	for _, m := range series {
		for d, p := range m {
			if d <= day && d > best && p > 0 {
				best, v = d, p
			}
		}
	}
	return v
}

// weeklyDays is fileDay and each of the `weeks` weeks before it.
func weeklyDays(fileDay string, weeks int) []string {
	d, err := time.Parse(time.DateOnly, fileDay)
	if err != nil {
		return []string{fileDay}
	}
	out := make([]string, 0, weeks+1)
	for i := 0; i <= weeks; i++ {
		out = append(out, d.AddDate(0, 0, -7*i).Format(time.DateOnly))
	}
	return out
}

// sellableMin is the least a card must be worth to count toward a pack's
// value: below it, a single doesn't really sell, so bulk commons, uncommons
// and cheap foils count as $0. A card listed around $0.85 has real value;
// one at $0.40 is bulk.
const sellableMin = 0.5

// basicLands never sell as singles, whatever they list at (full-art and foil
// printings included), so they're never priced and count as $0.
var basicLands = map[string]bool{
	"Plains": true, "Island": true, "Swamp": true, "Mountain": true, "Forest": true, "Wastes": true,
	"Snow-Covered Plains": true, "Snow-Covered Island": true, "Snow-Covered Swamp": true,
	"Snow-Covered Mountain": true, "Snow-Covered Forest": true, "Snow-Covered Wastes": true,
}

// wantedCards is the printings to price: every card the packs can hold,
// except basic lands.
func wantedCards(packs []evPack, names map[string]string) map[string]bool {
	want := map[string]bool{}
	for _, p := range packs {
		for _, sh := range p.booster.Sheets {
			for uuid := range sh.Cards {
				if !basicLands[names[uuid]] {
					want[uuid] = true
				}
			}
		}
	}
	return want
}

// sellable is what a card priced p adds to a pack's value: p if it sells as a
// single, else nothing.
func sellable(p float64) float64 {
	if p < sellableMin {
		return 0
	}
	return p
}

// packEV is a pack's expected value with the given card prices: foil slots
// priced as foil (or etched), others as non-foil, each falling back to the
// other finish when a printing has only one. Unpriced cards and cards under
// sellableMin count as $0.
func packEV(b mjBooster, price func(uuid string, foil bool) (float64, bool)) float64 {
	total := 0.0
	eachSheet(b, func(_ string, sh mjSheet, cards float64) {
		for uuid, w := range sh.Cards {
			p, ok := price(uuid, sh.Foil)
			if !ok {
				p, _ = price(uuid, !sh.Foil)
			}
			total += cards * w / sh.TotalWeight * sellable(p)
		}
	})
	return total
}

// eachSheet calls fn for every sheet a pack draws from, with how many of its
// cards an average pack holds (over the booster variants' weights). Missing
// or weightless sheets are skipped.
func eachSheet(b mjBooster, fn func(name string, sh mjSheet, cards float64)) {
	for _, v := range b.Boosters {
		vw := v.Weight / b.BoostersTotalWeight
		for name, count := range v.Contents {
			if sh, ok := b.Sheets[name]; ok && sh.TotalWeight > 0 {
				fn(name, sh, vw*float64(count))
			}
		}
	}
}

// evForDays computes every pack's EV on each target day.
func evForDays(packs []evPack, days []string, prices map[string][]cardPrice) map[time.Time]map[int]float64 {
	out := map[time.Time]map[int]float64{}
	for i, d := range days {
		day, err := time.Parse(time.DateOnly, d)
		if err != nil {
			continue
		}
		price := func(uuid string, foil bool) (float64, bool) {
			ps := prices[uuid]
			if len(ps) <= i {
				return 0, false
			}
			v := ps[i].normal
			if foil {
				v = ps[i].foil
			}
			return v, v > 0
		}
		evs := map[int]float64{}
		for _, p := range packs {
			if ev := packEV(p.booster, price); ev > 0 {
				evs[p.id] = ev
			}
		}
		if len(evs) > 0 {
			out[day] = evs
		}
	}
	return out
}

// RefreshEV updates pull rates where due and records today's pack EVs. The
// very first run reads MTGJSON's 90-day file instead and records a weekly
// history from it, so the 2-week change shows right away.
func RefreshEV(ctx context.Context, pool *pgxpool.Pool) error {
	c, err := getCatalog()
	if err != nil {
		return err
	}
	targets := evTargets(c)
	boosters, names, err := refreshBoosters(ctx, pool, targets, time.Now().UTC())
	if err != nil {
		return err
	}
	packs := assignBoosters(targets, boosters)
	want := wantedCards(packs, names)
	days, err := db.EVDays(ctx, pool)
	if err != nil {
		return err
	}
	file, weeks := "AllPricesToday.json.gz", 0
	if days == 0 {
		file, weeks = "AllPrices.json.gz", evHistoryWeeks // ~150MB once: weekly history
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, mtgjsonBase+"/"+file, nil)
	if err != nil {
		return err
	}
	resp, err := evClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("mtgjson %s: status %d", file, resp.StatusCode)
	}
	zr, err := gzip.NewReader(resp.Body)
	if err != nil {
		return fmt.Errorf("mtgjson %s: %w", file, err)
	}
	targetDays, prices, err := pricesAt(zr, want, func(fileDay string) []string { return weeklyDays(fileDay, weeks) })
	if err != nil {
		return err
	}
	byDay := evForDays(packs, targetDays, prices)
	if err := db.RecordEV(ctx, pool, byDay); err != nil {
		return err
	}
	latest := make(map[string]cardPrice, len(prices))
	for uuid, ps := range prices {
		latest[uuid] = ps[0]
	}
	setContents(packs, latest, names)
	log.Printf("pack EV: %d packs over %d days (%s)", len(packs), len(byDay), file)
	return nil
}

// EVInfo is a pack's contents value for the trends tables.
type EVInfo struct {
	Value float64 `json:"value"`
	// Change over the last evMomentumDays (0.06 = up 6%); nil without history.
	Change *float64  `json:"change,omitempty"`
	Day    time.Time `json:"day"`
}

func evInfo(e db.PackEV) *EVInfo {
	info := &EVInfo{Value: e.Value, Day: e.Day}
	if e.Before != nil && *e.Before > 0 {
		ch := e.Value / *e.Before - 1
		info.Change = &ch
	}
	return info
}
