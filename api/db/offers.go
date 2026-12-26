package db

import (
	"cmp"
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Offer is one store listing of a single booster pack.
type Offer struct {
	Store       string  `json:"store"`
	URL         string  `json:"url"`
	MTGStocksID int     `json:"mtgstocksId"`
	Title       string  `json:"title"`
	Price       float64 `json:"price"`
	Available   bool    `json:"available"`
	// Language of the pack: "en", "ja", "de", … ("other" if unspecified).
	Language string    `json:"language"`
	SeenAt   time.Time `json:"seenAt"`
}

// ReplaceStoreOffers swaps a store's listings for a fresh complete set.
// and adds them to the daily record (store_offer_history).
func ReplaceStoreOffers(ctx context.Context, pool *pgxpool.Pool, store string, offers []Offer) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM store_offers WHERE store = $1`, store); err != nil {
		return err
	}
	batch := &pgx.Batch{}
	for _, o := range offers {
		batch.Queue(`
			INSERT INTO store_offers (store, url, mtgstocks_id, title, price, available, language, seen_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
			ON CONFLICT (store, url) DO NOTHING`, store, o.URL, o.MTGStocksID, o.Title, o.Price, o.Available, cmp.Or(o.Language, "en"))
	}
	// Several reads a day: keep the day's lowest price, an in-stock price
	// before one that couldn't be bought.
	batch.Queue(`
		INSERT INTO store_offer_history AS h (store, url, day, mtgstocks_id, language, price, available)
		SELECT store, url, (seen_at AT TIME ZONE 'UTC')::date, mtgstocks_id, language, price, available
		FROM store_offers WHERE store = $1
		ON CONFLICT (store, url, day) DO UPDATE SET
			mtgstocks_id = EXCLUDED.mtgstocks_id,
			language = EXCLUDED.language,
			price = CASE
				WHEN EXCLUDED.available = h.available THEN LEAST(h.price, EXCLUDED.price)
				WHEN EXCLUDED.available THEN EXCLUDED.price
				ELSE h.price END,
			available = h.available OR EXCLUDED.available`, store)
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ListStoreOffers returns every stored listing, cheapest first.
func ListStoreOffers(ctx context.Context, pool *pgxpool.Pool) ([]Offer, error) {
	rows, err := pool.Query(ctx, `
		SELECT store, url, mtgstocks_id, title, price::float8, available, language, seen_at
		FROM store_offers ORDER BY price, store, url`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Offer{}
	for rows.Next() {
		var o Offer
		if err := rows.Scan(&o.Store, &o.URL, &o.MTGStocksID, &o.Title, &o.Price, &o.Available, &o.Language, &o.SeenAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// StoresLastRead returns when each store's listings were last read. A store
// whose latest read matched nothing has no listings left, so its last recorded
// day counts too.
func StoresLastRead(ctx context.Context, pool *pgxpool.Pool) (map[string]time.Time, error) {
	rows, err := pool.Query(ctx, `
		SELECT store, MAX(at) FROM (
			SELECT store, seen_at AS at FROM store_offers
			UNION ALL
			SELECT store, day::timestamp AT TIME ZONE 'UTC' FROM store_offer_history
		) reads GROUP BY store`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]time.Time{}
	for rows.Next() {
		var store string
		var at time.Time
		if err := rows.Scan(&store, &at); err != nil {
			return nil, err
		}
		out[store] = at
	}
	return out, rows.Err()
}

// SetProductLink stores a product's TCGplayer page ("" when there is none).
func SetProductLink(ctx context.Context, pool *pgxpool.Pool, mtgstocksID int, tcgURL string) error {
	_, err := pool.Exec(ctx, `
		INSERT INTO product_links (mtgstocks_id, tcg_url) VALUES ($1, $2)
		ON CONFLICT (mtgstocks_id) DO UPDATE SET tcg_url = EXCLUDED.tcg_url, fetched_at = NOW()`, mtgstocksID, tcgURL)
	return err
}

// ProductLinks returns every fetched TCGplayer page by product ("" = none).
func ProductLinks(ctx context.Context, pool *pgxpool.Pool) (map[int]string, error) {
	rows, err := pool.Query(ctx, `SELECT mtgstocks_id, tcg_url FROM product_links`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]string{}
	for rows.Next() {
		var id int
		var u string
		if err := rows.Scan(&id, &u); err != nil {
			return nil, err
		}
		out[id] = u
	}
	return out, rows.Err()
}

// DeleteOffersExcept removes the listings of stores no longer read.
func DeleteOffersExcept(ctx context.Context, pool *pgxpool.Pool, stores []string) error {
	_, err := pool.Exec(ctx, `DELETE FROM store_offers WHERE NOT (store = ANY($1))`, stores)
	return err
}
