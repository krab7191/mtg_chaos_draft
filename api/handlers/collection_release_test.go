package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"mtg-chaos-draft/db"
	"mtg-chaos-draft/testhelper"
)

// The collection list carries each pack's release date from the catalog, for
// sorting by release; a pack the catalog doesn't know, or one added by hand
// (no MTGStocks id), has none, and an unreachable catalog leaves all undated.
func TestCollectionList_ReleaseDates(t *testing.T) {
	ctx := context.Background()
	pool := testhelper.Pool(t)
	testhelper.Truncate(t, pool, "collection_packs")
	resetProductsCache()
	t.Cleanup(resetProductsCache)
	for _, id := range []int{1, 4, 999} {
		if _, err := db.AddPack(ctx, pool, id, "p", "s", "", "Booster Pack", 1, 1, nil, 15); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO collection_packs (name, set_name, set_code, product_type, quantity, weight, cards_per_pack) VALUES ('hand', 'Hand Set', '', 'Booster Pack', 1, 1, 15)`); err != nil {
		t.Fatal(err)
	}
	list := func() map[string]string {
		rr := httptest.NewRecorder()
		NewCollectionHandler(pool).List(rr, httptest.NewRequest(http.MethodGet, "/api/collection", nil))
		var got []struct {
			MTGStocksID *int   `json:"mtgstocksId"`
			Name        string `json:"name"`
			ReleasedAt  string `json:"releasedAt"`
		}
		if err := json.NewDecoder(rr.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, p := range got {
			key := p.Name
			if p.MTGStocksID != nil {
				key = map[int]string{1: "tst", 4: "ans", 999: "unknown"}[*p.MTGStocksID]
			}
			out[key] = p.ReleasedAt
		}
		return out
	}
	var got map[string]string
	withMockClient(200, fakeSetsJSON, func() { got = list() })
	if got["tst"] != "2023-01-01" || got["ans"] != "2022-06-01" || got["unknown"] != "" || got["hand"] != "" || len(got) != 4 {
		t.Errorf("release dates: %v", got)
	}
	resetProductsCache()
	withMockClient(500, "", func() { got = list() })
	if len(got) != 4 || got["tst"] != "" {
		t.Errorf("without a catalog: %v", got)
	}
}
