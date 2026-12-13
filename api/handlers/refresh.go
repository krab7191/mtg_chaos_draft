package handlers

import (
	"context"
	"log"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// RefreshPrices applies the current catalog's prices (live, or the saved
// copy when MTGStocks is unreachable) to every pack with an mtgstocks_id.
func RefreshPrices(ctx context.Context, pool *pgxpool.Pool) {
	c, err := getCatalog()
	if err != nil {
		log.Printf("price refresh: fetch failed: %v", err)
		return
	}
	prices := c.prices

	if err := applyCatalogPrices(ctx, pool, prices, c.listingOnly); err != nil {
		log.Printf("price refresh: db update failed: %v", err)
		return
	}

	log.Printf("price refresh: updated prices for up to %d products (%s catalog from %s)",
		len(prices), c.source, c.fetchedAt.Format("2006-01-02 15:04"))

	recordDailyPrices(ctx, pool, c)
	RefreshStoreOffers(ctx, pool) // before alerts, so today's deals count
	if _, err := NotifyAlerts(ctx, pool); err != nil {
		log.Printf("price alerts: %v", err)
	}
	if err := MaybeRunBacktest(ctx, pool); err != nil {
		log.Printf("backtest: %v", err)
	}
	if evEnabled {
		runEV(ctx, pool)
	}
}

var (
	evRetryDelay = 30 * time.Minute // a failed card-price load is retried this often
	evRetries    = 6                // ... this many times, then waits for the next daily refresh
	evRetrying   atomic.Bool
	refreshEV    = RefreshEV
)

// runEV loads card prices and pack EVs (RefreshEV), recording how it went for
// the contents page, and retries a failure in the background: otherwise a
// failure leaves pack contents empty until the next day's refresh.
func runEV(ctx context.Context, pool *pgxpool.Pool) {
	if evOnce(ctx, pool) == nil || !evRetrying.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer evRetrying.Store(false)
		for range evRetries {
			select {
			case <-time.After(evRetryDelay):
			case <-ctx.Done():
				return
			}
			if evOnce(ctx, pool) == nil {
				return
			}
		}
	}()
}

func evOnce(ctx context.Context, pool *pgxpool.Pool) error {
	markContentsRun(true, nil)
	err := refreshEV(ctx, pool)
	markContentsRun(false, err)
	if err != nil {
		log.Printf("pack EV: %v", err)
	}
	return err
}
