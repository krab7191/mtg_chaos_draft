package handlers

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mtg-chaos-draft/db"
	"mtg-chaos-draft/testhelper"
)

func resetContents(t *testing.T) {
	t.Helper()
	clear := func() {
		setContents(nil, map[string]cardPrice{}, map[string]string{})
		contentsMu.Lock()
		contentsRun.started, contentsRun.ended, contentsRun.err = time.Time{}, time.Time{}, nil
		contentsMu.Unlock()
	}
	clear()
	t.Cleanup(clear)
}

func getContents(t *testing.T, h *TrendsHandler, id string) (int, Breakdown, string) {
	t.Helper()
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/packs/"+id+"/contents", nil)
	req.SetPathValue("mtgstocksId", id)
	withMockClient(200, fakeSetsJSON, func() { h.Contents(rr, req) })
	var b Breakdown
	_ = json.Unmarshal(rr.Body.Bytes(), &b)
	return rr.Code, b, rr.Body.String()
}

func TestContents(t *testing.T) {
	ctx := evDB(t)
	pool := testhelper.Pool(t)
	resetContents(t)
	h := newTestTrendsHandler(t)

	// Before the first card-price load after a restart, during it, after a
	// failed one, and after one that found nothing: each says so.
	if code, _, body := getContents(t, h, "1"); code != 404 || !strings.Contains(body, "startup price refresh, which is still running") {
		t.Errorf("before loading: %d %s", code, body)
	}
	markContentsRun(true, nil)
	if _, _, body := getContents(t, h, "1"); !strings.Contains(body, "card prices are loading (started ") {
		t.Errorf("loading: %s", body)
	}
	markContentsRun(false, errors.New("mtgjson AllPricesToday.json.gz: status 503"))
	if _, _, body := getContents(t, h, "1"); !strings.Contains(body, "failed to load at ") ||
		!strings.Contains(body, "status 503") || !strings.Contains(body, "retrying every 30m0s") {
		t.Errorf("failed: %s", body)
	}
	markContentsRun(true, nil)
	markContentsRun(false, nil)
	if _, _, body := getContents(t, h, "1"); !strings.Contains(body, "loaded no packs") {
		t.Errorf("empty: %s", body)
	}

	fakeMTGJSON(t)
	withMockClient(200, fakeSetsJSON, func() {
		if err := RefreshEV(ctx, pool); err != nil {
			t.Fatal(err)
		}
	})
	// TST draft (id 1, market $4.50) at the latest prices: main slot 3/4 x $2
	// + 1/4 x $4 = $2.50, foil slot $12 (etched) = $14.50.
	code, b, body := getContents(t, h, "1")
	if code != 200 || math.Abs(b.Value-14.5) > 1e-9 || b.Price != 4.5 || b.Cards != 2 {
		t.Fatalf("draft: %d %s", code, body)
	}
	if len(b.Slots) != 2 || b.Slots[0].Name != "shiny" || math.Abs(b.Slots[0].Value-12) > 1e-9 {
		t.Errorf("slots: %+v", b.Slots)
	}
	if len(b.Top) != 3 || b.Top[0].Name != "Shiny Card" || !b.Top[0].Foil || b.Top[0].Chance != 1 ||
		b.Top[1].Name != "Alpha Card" || math.Abs(b.Top[1].Chance-0.75) > 1e-9 {
		t.Errorf("top: %+v", b.Top)
	}
	// The collector pack ($8.00) holds two $12 foils.
	if _, c, _ := getContents(t, h, "2"); c.Value != 24 || math.Abs(c.Ratio-8.0/24) > 1e-9 {
		t.Errorf("collector: %+v", c)
	}
	// A set without pull rates, a bad id, a product that isn't a pack.
	if code, _, body := getContents(t, h, "4"); code != 404 || !strings.Contains(body, "no pull-rate data") {
		t.Errorf("no data: %d %s", code, body)
	}
	if code, _, _ := getContents(t, h, "x"); code != 400 {
		t.Errorf("bad id: %d", code)
	}
	if code, _, _ := getContents(t, h, "999"); code != 404 {
		t.Errorf("unknown: %d", code)
	}

	// Listings carry the contents value.
	listing := []db.Offer{{Store: "S", URL: "u", MTGStocksID: 1, Title: "Test Set Draft Booster Pack", Price: 8, Available: true}}
	deals := offersWithMarket(listing, mustCatalog(t).products)
	if len(deals) != 1 || deals[0].Contents != 14.5 {
		t.Errorf("listing: %+v", deals)
	}
	for sheet, want := range map[string]string{"foilRareMythic": "foil rare mythic", "alaraPremiumRareMythic": "premium rare mythic",
		"premiumCommon": "premium common"} {
		if got := slotName(sheet); got != want {
			t.Errorf("slot name %s: %q", sheet, got)
		}
	}
}

func mustCatalog(t *testing.T) *catalog {
	t.Helper()
	c, err := parseCatalog([]byte(fakeSetsJSON))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestContents_NoCatalog(t *testing.T) {
	trendsDB(t)
	h := newTestTrendsHandler(t)
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/packs/1/contents", nil)
	req.SetPathValue("mtgstocksId", "1")
	withMockClient(403, "", func() { h.Contents(rr, req) })
	if rr.Code != http.StatusBadGateway {
		t.Errorf("no catalog: %d", rr.Code)
	}
}

// The ratio is price over contents; worthless contents give no ratio.
func TestContents_RatioLimits(t *testing.T) {
	evDB(t)
	resetContents(t)
	var b mjBooster
	_ = json.Unmarshal([]byte(`{"boostersTotalWeight":1,"boosters":[{"weight":1,"contents":{"a":1}}],
		"sheets":{"a":{"totalWeight":1,"cards":{"u":1}}}}`), &b)
	h := newTestTrendsHandler(t)
	setContents([]evPack{{id: 1, booster: b}}, map[string]cardPrice{"u": {normal: 1.5}}, nil) // pack 1: market $4.50
	if _, got, body := getContents(t, h, "1"); got.Ratio != 3 {
		t.Errorf("3×: %s", body)
	}
	setContents([]evPack{{id: 1, booster: b}}, map[string]cardPrice{}, nil)
	if _, got, body := getContents(t, h, "1"); got.Value != 0 || got.Ratio != 0 {
		t.Errorf("worthless contents: %s", body)
	}
}
