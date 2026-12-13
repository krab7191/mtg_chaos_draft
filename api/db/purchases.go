package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Querier is satisfied by both *pgxpool.Pool and pgx.Tx.
type Querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Purchase kinds: bought, or received as a gift.
const (
	KindPurchase = "purchase"
	KindGift     = "gift"
)

// Purchase is one buy of a pack, or a gift of one, with the pack's details for
// display. A gift's TotalPrice is what the packs were worth at market when
// received: their cost basis, not money spent.
type Purchase struct {
	ID           int      `json:"id"`
	PackID       int      `json:"packId"`
	SetName      string   `json:"setName"`
	ProductType  string   `json:"productType"`
	Language     string   `json:"language"`
	Kind         string   `json:"kind"` // KindPurchase or KindGift
	Quantity     int      `json:"quantity"`
	TotalPrice   float64  `json:"totalPrice"`   // paid for the whole purchase, fees included
	Fees         float64  `json:"fees"`         // tax & shipping within TotalPrice
	UnitPrice    float64  `json:"unitPrice"`    // totalPrice / quantity
	CurrentPrice *float64 `json:"currentPrice"` // market per pack now
	// CurrentEstimated: CurrentPrice is an estimate (see CollectionPack).
	CurrentEstimated bool      `json:"currentEstimated"`
	PurchasedOn      string    `json:"purchasedOn"` // YYYY-MM-DD
	CreatedAt        time.Time `json:"createdAt"`
}

// NewPurchase is a purchase or gift to record. TotalPrice is what was paid for
// all Quantity packs, fees (tax & shipping) included; for a gift, their market
// value. An empty PurchasedOn means today; an empty Kind, a purchase.
type NewPurchase struct {
	Kind        string
	Quantity    int
	TotalPrice  float64
	Fees        float64
	PurchasedOn string
}

func (p NewPurchase) kind() string {
	if p.Kind == "" {
		return KindPurchase
	}
	return p.Kind
}

// ErrPackNotFound is returned when a purchase references a pack that doesn't exist.
var ErrPackNotFound = errors.New("pack not found")

// ErrPurchaseNotFound is returned when updating a purchase that doesn't exist.
var ErrPurchaseNotFound = errors.New("purchase not found")

const purchaseSelect = `
	SELECT pp.id, pp.pack_id, cp.set_name, cp.product_type, cp.language, pp.kind, pp.quantity,
	       pp.total_price, pp.fees, pp.total_price / pp.quantity, cp.market_price, cp.price_estimated,
	       to_char(pp.purchased_on, 'YYYY-MM-DD'), pp.created_at`

func scanPurchase(row interface{ Scan(...any) error }) (*Purchase, error) {
	p := &Purchase{}
	err := row.Scan(&p.ID, &p.PackID, &p.SetName, &p.ProductType, &p.Language, &p.Kind, &p.Quantity,
		&p.TotalPrice, &p.Fees, &p.UnitPrice, &p.CurrentPrice, &p.CurrentEstimated, &p.PurchasedOn, &p.CreatedAt)
	return p, err
}

// AddPurchase records a purchase or gift of a pack.
func AddPurchase(ctx context.Context, q Querier, packID int, b NewPurchase) (*Purchase, error) {
	p, err := scanPurchase(q.QueryRow(ctx, `
		WITH pp AS (
			INSERT INTO pack_purchases (pack_id, quantity, total_price, fees, purchased_on, kind)
			VALUES ($1, $2, $3, $4, COALESCE(NULLIF($5, '')::date, CURRENT_DATE), $6)
			RETURNING *
		)`+purchaseSelect+`
		FROM pp JOIN collection_packs cp ON cp.id = pp.pack_id`,
		packID, b.Quantity, b.TotalPrice, b.Fees, b.PurchasedOn, b.kind()))
	if isForeignKeyViolation(err) {
		return nil, ErrPackNotFound
	}
	return p, err
}

// AddPackWithPurchase adds pack to the collection (pack.Quantity is the stock
// to add, merging like InsertPack) and records the purchase, atomically. A
// stock quantity of 0 still creates the pack, for back-filling packs since opened.
func AddPackWithPurchase(ctx context.Context, pool *pgxpool.Pool, pack NewPack, b NewPurchase) (*CollectionPack, *Purchase, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	added, err := InsertPack(ctx, tx, pack)
	if err != nil {
		return nil, nil, err
	}
	purchase, err := AddPurchase(ctx, tx, added.ID, b)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	return added, purchase, nil
}

// LogPurchase records a purchase or gift of a pack already in the collection.
// With addToStock the packs are also added to its quantity; without it the
// purchase is only logged (e.g. back-filling packs that are already counted).
func LogPurchase(ctx context.Context, pool *pgxpool.Pool, packID int, b NewPurchase, addToStock bool) (*Purchase, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if addToStock {
		tag, err := tx.Exec(ctx, `UPDATE collection_packs SET quantity = quantity + $2 WHERE id = $1`, packID, b.Quantity)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() == 0 {
			return nil, ErrPackNotFound
		}
	}
	purchase, err := AddPurchase(ctx, tx, packID, b)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return purchase, nil
}

// ListPurchases returns every purchase, newest first.
func ListPurchases(ctx context.Context, pool *pgxpool.Pool) ([]Purchase, error) {
	rows, err := pool.Query(ctx, purchaseSelect+`
		FROM pack_purchases pp JOIN collection_packs cp ON cp.id = pp.pack_id
		ORDER BY pp.purchased_on DESC, pp.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Purchase
	for rows.Next() {
		p, err := scanPurchase(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// UpdatePurchase corrects a purchase's quantity, total, fees and date, and its
// kind unless b.Kind is empty. A packID other than 0 moves it to that pack,
// e.g. the Japanese row of a product once its packs were found to be Japanese.
// Stock is left alone, as with DeletePurchase.
func UpdatePurchase(ctx context.Context, pool *pgxpool.Pool, id, packID int, b NewPurchase) (*Purchase, error) {
	p, err := scanPurchase(pool.QueryRow(ctx, `
		WITH pp AS (
			UPDATE pack_purchases SET
				quantity     = $2,
				total_price  = $3,
				fees         = $4,
				purchased_on = $5::date,
				kind         = COALESCE(NULLIF($6, ''), kind),
				pack_id      = COALESCE(NULLIF($7, 0), pack_id)
			WHERE id = $1
			RETURNING *
		)`+purchaseSelect+`
		FROM pp JOIN collection_packs cp ON cp.id = pp.pack_id`,
		id, b.Quantity, b.TotalPrice, b.Fees, b.PurchasedOn, b.Kind, packID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrPurchaseNotFound
	}
	if isForeignKeyViolation(err) {
		return nil, ErrPackNotFound
	}
	return p, err
}

// PurchaseKind returns whether a purchase was bought or a gift.
func PurchaseKind(ctx context.Context, pool *pgxpool.Pool, id int) (string, error) {
	var kind string
	err := pool.QueryRow(ctx, `SELECT kind FROM pack_purchases WHERE id = $1`, id).Scan(&kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrPurchaseNotFound
	}
	return kind, err
}

// DeletePurchase removes a purchase record. Stock is left alone: the packs may
// already have been opened.
func DeletePurchase(ctx context.Context, pool *pgxpool.Pool, id int) error {
	_, err := pool.Exec(ctx, `DELETE FROM pack_purchases WHERE id = $1`, id)
	return err
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}
