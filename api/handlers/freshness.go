package handlers

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"mtg-chaos-draft/db"

	"github.com/jackc/pgx/v5/pgxpool"
)

// A phone alert when prices stop coming in. MTGStocks and the stores are read
// every few hours; an outage used to show only as old prices on the pages.

const (
	// staleAfter: no successful read for this long is an outage, not a blip.
	staleAfter = 24 * time.Hour
	// staleSettingKey holds the sources the phone was last told are down.
	staleSettingKey = "stale_sources"
	mtgstocksName   = "MTGStocks"
)

// source is one place prices come from.
type source struct {
	name   string
	readAt time.Time
}

// priceSources lists what the server reads and when each was last read.
// A store never read yet is left out: there's nothing to go stale.
func priceSources(ctx context.Context, pool *pgxpool.Pool) ([]source, error) {
	var out []source
	if c, err := getCatalog(); err == nil {
		out = append(out, source{mtgstocksName, c.fetchedAt})
	}
	read, err := db.StoresLastRead(ctx, pool)
	if err != nil {
		return nil, err
	}
	for _, s := range activeStores() {
		if at, ok := read[s]; ok {
			out = append(out, source{s, at})
		}
	}
	return out, nil
}

// staleMessage words what changed since the phone was last told (known), and
// returns the sources that are down now. An empty title means nothing to send.
func staleMessage(sources []source, known []string, now time.Time) (title, body string, down []string) {
	down = []string{}
	var lines, back []string
	news := false
	for _, s := range sources {
		wasDown := slices.Contains(known, s.name)
		age := now.Sub(s.readAt)
		switch {
		case age >= staleAfter:
			down = append(down, s.name)
			lines = append(lines, fmt.Sprintf("%s: last read %s ago", s.name, ageText(age)))
			news = news || !wasDown
		case wasDown:
			back = append(back, s.name)
		}
	}
	switch {
	case news:
		title = "Prices stopped updating"
		if len(down) > 1 && len(down) == len(sources) {
			lines = append(lines, "Nothing is getting through: check the home connection (WireGuard) first.")
		}
	case len(back) > 0:
		title = "Prices are updating again"
	default:
		return "", "", down
	}
	if len(back) > 0 {
		lines = append([]string{"Back: " + strings.Join(back, ", ")}, lines...)
	}
	return title, strings.Join(lines, "\n"), down
}

// ageText: "30 hours", then "3 days".
func ageText(d time.Duration) string {
	if d < 48*time.Hour {
		return fmt.Sprintf("%d hours", int(d.Hours()))
	}
	return fmt.Sprintf("%d days", int(d.Hours()/24))
}

// NotifyStale tells the phone once when a source stops updating and once when
// it's back. A failed send is tried again at the next check.
func NotifyStale(ctx context.Context, pool *pgxpool.Pool) error {
	if !notificationsOn() {
		return nil
	}
	sources, err := priceSources(ctx, pool)
	if err != nil {
		return err
	}
	var known []string
	if _, err := db.GetSetting(ctx, pool, staleSettingKey, &known); err != nil {
		return err
	}
	title, body, down := staleMessage(sources, known, time.Now())
	if title != "" {
		if err := sendNotification(ctx, title, body); err != nil {
			return err
		}
		log.Printf("price alerts: told the phone %q", title)
	}
	if slices.Equal(down, known) {
		return nil
	}
	return db.SetSetting(ctx, pool, staleSettingKey, down)
}
