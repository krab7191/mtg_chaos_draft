package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type CollectionPack struct {
	ID           int       `json:"id"`
	Name         string    `json:"name"`
	SetName      string    `json:"setName"`
	SetCode      string    `json:"setCode"`
	ProductType  string    `json:"productType"`
	MTGStocksID  *int      `json:"mtgstocksId"`
	MarketPrice  *float64  `json:"marketPrice"`
	Quantity     int       `json:"quantity"`
	Weight       float64   `json:"weight"`
	Notes        string    `json:"notes"`
	AddedAt      time.Time `json:"addedAt"`
	CardsPerPack int       `json:"cardsPerPack"`
	// Language of the packs: "en", "ja", "de", … Foreign packs are separate
	// rows from the English pack of the same product.
	Language string `json:"language"`
	// PriceEstimated: MarketPrice is an estimate from the English pack's
	// price, not a market price of its own.
	PriceEstimated bool `json:"priceEstimated"`
}

// PackPrice is a pack's market price (nil: none) and whether it's an estimate.
type PackPrice struct {
	Price     *float64
	Estimated bool
}

const packColumns = `id, name, set_name, set_code, product_type, mtgstocks_id,
	market_price, quantity, weight, COALESCE(notes, ''), added_at, cards_per_pack, language, price_estimated`

func scanPack(row interface{ Scan(...any) error }) (*CollectionPack, error) {
	p := &CollectionPack{}
	err := row.Scan(&p.ID, &p.Name, &p.SetName, &p.SetCode, &p.ProductType,
		&p.MTGStocksID, &p.MarketPrice, &p.Quantity, &p.Weight, &p.Notes, &p.AddedAt, &p.CardsPerPack, &p.Language, &p.PriceEstimated)
	return p, err
}

func ListCollection(ctx context.Context, pool *pgxpool.Pool) ([]CollectionPack, error) {
	rows, err := pool.Query(ctx, `SELECT `+packColumns+` FROM collection_packs ORDER BY set_name, product_type`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var packs []CollectionPack
	for rows.Next() {
		p, err := scanPack(rows)
		if err != nil {
			return nil, err
		}
		packs = append(packs, *p)
	}
	return packs, rows.Err()
}

// NewPack is a pack to add to the collection. An empty Language is English.
type NewPack struct {
	MTGStocksID  int
	Name         string
	SetName      string
	SetCode      string
	ProductType  string
	Language     string
	Quantity     int
	Weight       float64
	MarketPrice  *float64
	CardsPerPack int
	// PriceEstimated: MarketPrice is an estimate (see CollectionPack).
	PriceEstimated bool
}

// AddPack adds English packs to the collection (see InsertPack).
func AddPack(ctx context.Context, pool Querier, mtgstocksID int, name, setName, setCode, productType string, quantity int, weight float64, marketPrice *float64, cardsPerPack int) (*CollectionPack, error) {
	return InsertPack(ctx, pool, NewPack{MTGStocksID: mtgstocksID, Name: name, SetName: setName, SetCode: setCode,
		ProductType: productType, Quantity: quantity, Weight: weight, MarketPrice: marketPrice, CardsPerPack: cardsPerPack})
}

// InsertPack adds packs to the collection, merging the stock into the row for
// the same product and language when there is one.
func InsertPack(ctx context.Context, pool Querier, p NewPack) (*CollectionPack, error) {
	lang := p.Language
	if lang == "" {
		lang = "en"
	}
	return scanPack(pool.QueryRow(ctx, `
		INSERT INTO collection_packs (name, set_name, set_code, product_type, mtgstocks_id, quantity, weight, market_price, cards_per_pack, language, price_estimated)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11 AND $8::numeric IS NOT NULL)
		ON CONFLICT (mtgstocks_id, language) WHERE mtgstocks_id IS NOT NULL DO UPDATE SET quantity = collection_packs.quantity + EXCLUDED.quantity
		RETURNING `+packColumns,
		p.Name, p.SetName, p.SetCode, p.ProductType, p.MTGStocksID, p.Quantity, p.Weight, p.MarketPrice, p.CardsPerPack, lang, p.PriceEstimated))
}

func UpdatePack(ctx context.Context, pool *pgxpool.Pool, id int, quantity *int, weight *float64, notes *string, mtgstocksID *int, marketPrice *float64, cardsPerPack *int) (*CollectionPack, error) {
	return scanPack(pool.QueryRow(ctx, `
		UPDATE collection_packs SET
			quantity       = COALESCE($2, quantity),
			weight         = COALESCE($3, weight),
			notes          = COALESCE($4, notes),
			mtgstocks_id   = COALESCE($5, mtgstocks_id),
			market_price   = COALESCE($6, market_price),
			-- A price typed in is the user's own, not an estimate.
			price_estimated = price_estimated AND $6::numeric IS NULL,
			cards_per_pack = COALESCE($7, cards_per_pack)
		WHERE id = $1
		RETURNING `+packColumns,
		id, quantity, weight, notes, mtgstocksID, marketPrice, cardsPerPack))
}

func DeletePack(ctx context.Context, pool *pgxpool.Pool, id int) error {
	_, err := pool.Exec(ctx, `DELETE FROM collection_packs WHERE id = $1`, id)
	return err
}

// SetPackPrices sets market prices by collection pack id; a nil price clears
// it (no validated price and no estimate for the pack's language).
func SetPackPrices(ctx context.Context, pool *pgxpool.Pool, prices map[int]PackPrice) error {
	if len(prices) == 0 {
		return nil
	}
	ids := make([]int, 0, len(prices))
	vals := make([]*float64, 0, len(prices))
	est := make([]bool, 0, len(prices))
	for id, p := range prices {
		ids = append(ids, id)
		vals = append(vals, p.Price)
		est = append(est, p.Estimated && p.Price != nil)
	}
	_, err := pool.Exec(ctx, `
		UPDATE collection_packs
		SET market_price = v.price, price_estimated = v.estimated
		FROM unnest($1::int[], $2::numeric[], $3::bool[]) AS v(id, price, estimated)
		WHERE collection_packs.id = v.id
	`, ids, vals, est)
	return err
}

func GetPacksByIDs(ctx context.Context, pool *pgxpool.Pool, ids []int) ([]CollectionPack, error) {
	rows, err := pool.Query(ctx, `SELECT `+packColumns+` FROM collection_packs WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var packs []CollectionPack
	for rows.Next() {
		p, err := scanPack(rows)
		if err != nil {
			return nil, err
		}
		packs = append(packs, *p)
	}
	return packs, rows.Err()
}

// MovePackLanguage marks quantity packs of a collection row as being in
// another language, and returns the row they are in now. price is the market
// price in that language (nil when there is none).
//
// Moving the whole row (quantity equals its stock, even 0) takes its history
// along: purchases, sales and drafts now count for the new language. Moving
// part of the stock moves only those packs. Either way they join the row for
// the same product in that language when there is one, or else that row is made.
func MovePackLanguage(ctx context.Context, pool *pgxpool.Pool, id int, language string, quantity int, price PackPrice) (*CollectionPack, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	src, err := scanPack(tx.QueryRow(ctx, `SELECT `+packColumns+` FROM collection_packs WHERE id = $1 FOR UPDATE`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrPackNotFound
	}
	if err != nil {
		return nil, err
	}
	if quantity < 0 || quantity > src.Quantity {
		return nil, ErrNotEnoughStock
	}
	if language == src.Language {
		return src, nil
	}
	whole := quantity == src.Quantity
	est := price.Estimated && price.Price != nil

	var target *CollectionPack
	if src.MTGStocksID != nil {
		target, err = scanPack(tx.QueryRow(ctx, `
			SELECT `+packColumns+` FROM collection_packs
			WHERE mtgstocks_id = $1 AND language = $2 FOR UPDATE`, *src.MTGStocksID, language))
		if errors.Is(err, pgx.ErrNoRows) {
			target = nil
		} else if err != nil {
			return nil, err
		}
	}

	var out *CollectionPack
	switch {
	case target == nil && whole:
		out, err = scanPack(tx.QueryRow(ctx, `
			UPDATE collection_packs SET language = $2, market_price = $3, price_estimated = $4 WHERE id = $1
			RETURNING `+packColumns, id, language, price.Price, est))
	case target == nil:
		out, err = scanPack(tx.QueryRow(ctx, `
			INSERT INTO collection_packs (name, set_name, set_code, product_type, mtgstocks_id, quantity, weight, notes, market_price, cards_per_pack, language, price_estimated)
			SELECT name, set_name, set_code, product_type, mtgstocks_id, $2, weight, notes, $3, cards_per_pack, $4, $5
			FROM collection_packs WHERE id = $1
			RETURNING `+packColumns, id, quantity, price.Price, language, est))
	default:
		out, err = scanPack(tx.QueryRow(ctx, `
			UPDATE collection_packs SET quantity = quantity + $2, market_price = $3, price_estimated = $4 WHERE id = $1
			RETURNING `+packColumns, target.ID, quantity, price.Price, est))
	}
	if err != nil {
		return nil, err
	}

	if !whole {
		if _, err := tx.Exec(ctx, `UPDATE collection_packs SET quantity = quantity - $2 WHERE id = $1`, id, quantity); err != nil {
			return nil, err
		}
	} else if target != nil {
		// Merge the row into the target, history included.
		for _, table := range []string{"pack_purchases", "pack_disposals", "draft_picks"} {
			if _, err := tx.Exec(ctx, `UPDATE `+table+` SET pack_id = $2 WHERE pack_id = $1`, id, target.ID); err != nil {
				return nil, err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM collection_packs WHERE id = $1`, id); err != nil {
			return nil, err
		}
	}
	return out, tx.Commit(ctx)
}
