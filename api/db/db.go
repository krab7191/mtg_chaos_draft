package db

import (
	"context"
	"embed"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Startup waits up to pingAttempts × pingRetryDelay for Postgres.
var (
	pingAttempts   = 10
	pingRetryDelay = 3 * time.Second
)

func New(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}

	if err := waitForDB(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	if err := runMigrations(ctx, pool); err != nil {
		pool.Close()
		return nil, fmt.Errorf("run migrations: %w", err)
	}
	return pool, nil
}

// waitForDB pings until Postgres answers, pingAttempts times pingRetryDelay
// apart (useful when it is still starting).
func waitForDB(ctx context.Context, pool *pgxpool.Pool) error {
	for i := 1; ; i++ {
		err := pool.Ping(ctx)
		if err == nil {
			return nil
		}
		if i == pingAttempts {
			return fmt.Errorf("ping db after retries: %w", err)
		}
		fmt.Printf("waiting for database... (%d/%d)\n", i, pingAttempts)
		select {
		case <-time.After(pingRetryDelay):
		case <-ctx.Done():
			return fmt.Errorf("ping db: %w", ctx.Err())
		}
	}
}

func runMigrations(ctx context.Context, pool *pgxpool.Pool) error {
	if _, err := pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			filename   TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)
	`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return err
	}
	rows, err := pool.Query(ctx, `SELECT filename FROM schema_migrations`)
	if err != nil {
		return fmt.Errorf("check migrations: %w", err)
	}
	done, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("check migrations: %w", err)
	}
	for _, entry := range entries {
		if !slices.Contains(done, entry.Name()) {
			if err := applyMigration(ctx, pool, entry.Name()); err != nil {
				return err
			}
		}
	}
	return nil
}

func applyMigration(ctx context.Context, pool *pgxpool.Pool, name string) error {
	sql, err := migrations.ReadFile("migrations/" + name)
	if err != nil {
		return err
	}
	if _, err := pool.Exec(ctx, string(sql)); err != nil {
		return fmt.Errorf("migration %s: %w", name, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO schema_migrations (filename) VALUES ($1)`, name); err != nil {
		return fmt.Errorf("record migration %s: %w", name, err)
	}
	fmt.Printf("applied migration %s\n", name)
	return nil
}
