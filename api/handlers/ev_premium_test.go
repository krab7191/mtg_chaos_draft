package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"mtg-chaos-draft/db"
	"mtg-chaos-draft/testhelper"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Shards of Alara's Premium Foil Booster Pack (MTGStocks 544) gets MTGJSON's
// "premium" booster, from the real files: MTGStocks' catalog and ALA.json
// (testdata/mtgjson_ala.json.gz, booster section and card names, 2026-12-13).
func TestPremiumFoilBooster_RealData(t *testing.T) {
	c, _ := loadRealCatalog(t)
	targets := evTargets(c)
	if got := targets["ala"]["premium"].MTGStocksID; got != 544 {
		t.Fatalf("ALA premium target: %d (%+v)", got, targets["ala"])
	}
	for code, kinds := range targets {
		if _, ok := kinds["premium"]; ok && code != "ala" {
			t.Errorf("only ALA has a premium foil pack on MTGStocks, also %s", code)
		}
	}

	ctx := evDB(t)
	pool := testhelper.Pool(t)
	raw, err := os.ReadFile("testdata/mtgjson_ala.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ALA.json.gz" {
			http.NotFound(w, r)
			return
		}
		asked.Add(1)
		_, _ = w.Write(raw)
	}))
	t.Cleanup(srv.Close)
	origBase, origDelay := mtgjsonBase, evFetchDelay
	mtgjsonBase, evFetchDelay = srv.URL, 0
	t.Cleanup(func() { mtgjsonBase, evFetchDelay = origBase, origDelay })

	// Stored before premium boosters were kept: fetched again, once.
	if err := db.SaveBoosters(ctx, pool, "ala", []byte(`{"draft":{"boosters":[],"boostersTotalWeight":1}}`), []byte(`{"x":"y"}`)); err != nil {
		t.Fatal(err)
	}
	_, _ = pool.Exec(ctx, `UPDATE mtgjson_boosters SET fetched_at = $1`, premiumSince.Add(-24*time.Hour))
	ala := map[string]map[string]SearchResult{"ala": targets["ala"]}
	boosters, names, err := refreshBoosters(ctx, pool, ala, premiumSince.Add(time.Hour))
	if err != nil || asked.Load() != 1 {
		t.Fatalf("refetch: %v, %d requests", err, asked.Load())
	}
	if _, _, err := refreshBoosters(ctx, pool, ala, premiumSince.Add(time.Hour)); err != nil || asked.Load() != 1 {
		t.Errorf("fetched again: %v, %d requests", err, asked.Load())
	}

	packs := assignBoosters(ala, boosters)
	var premium *evPack
	for i := range packs {
		if packs[i].id == 544 {
			premium = &packs[i]
		}
	}
	if premium == nil {
		t.Fatalf("no premium pack among %d", len(packs))
	}
	// 15 cards, all foil, every one named (the block's three sets).
	cards, unnamedCards := 0.0, 0
	eachSheet(premium.booster, func(sheet string, sh mjSheet, n float64) {
		cards += n
		if !sh.Foil {
			t.Errorf("%s isn't foil", sheet)
		}
		for uuid := range sh.Cards {
			if names[uuid] == "" {
				unnamedCards++
			}
		}
	})
	if cards != 15 {
		t.Errorf("premium pack: %v cards", cards)
	}
	// The rest are Conflux and Alara Reborn cards, named from those sets'
	// files (not served here).
	if got := otherSources("ala", boosters["ala"]); len(got) != 2 || got[0] != "ARB" || got[1] != "CON" {
		t.Errorf("other sources: %v", got)
	}
	if unnamedCards != 290 {
		t.Errorf("cards to name from ARB and CON: %d", unnamedCards)
	}
}

func TestRunEV_RetriesAFailure(t *testing.T) {
	resetContents(t)
	origFn, origDelay, origN := refreshEV, evRetryDelay, evRetries
	t.Cleanup(func() { refreshEV, evRetryDelay, evRetries = origFn, origDelay, origN })
	evRetryDelay, evRetries = time.Millisecond, 3

	var calls atomic.Int32
	waitIdle := func() {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for evRetrying.Load() {
			if time.Now().After(deadline) {
				t.Fatal("retry still running")
			}
			time.Sleep(time.Millisecond)
		}
	}

	// Fails twice, then loads: retried until it does.
	refreshEV = func(context.Context, *pgxpool.Pool) error {
		if calls.Add(1) <= 2 {
			return errors.New("mtgjson: status 503")
		}
		return nil
	}
	runEV(context.Background(), nil)
	waitIdle()
	if calls.Load() != 3 || contentsRun.err != nil || contentsRun.ended.IsZero() {
		t.Errorf("calls %d, run %+v", calls.Load(), contentsRun)
	}

	// Always failing: the first try plus evRetries, then it waits for tomorrow.
	calls.Store(0)
	refreshEV = func(context.Context, *pgxpool.Pool) error { calls.Add(1); return errors.New("down") }
	runEV(context.Background(), nil)
	waitIdle()
	if calls.Load() != 4 || contentsRun.err == nil {
		t.Errorf("calls %d, run %+v", calls.Load(), contentsRun)
	}

	// A cancelled context stops the retries.
	calls.Store(0)
	evRetryDelay = time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	runEV(ctx, nil)
	cancel()
	waitIdle()
	if calls.Load() != 1 {
		t.Errorf("after cancel: %d calls", calls.Load())
	}
}
