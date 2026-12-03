package storage

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"time"

	"github.com/developer-friendly/serversnag/internal/db"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/provider"
)

// StatsStore implements api.StatsStore.
type StatsStore struct{ db *sql.DB }

// NewStatsStore wraps sqlDB.
func NewStatsStore(sqlDB *sql.DB) *StatsStore { return &StatsStore{db: sqlDB} }

// TypeStats counts how often each location of a provider's type became
// orderable since since, and the median minutes it stayed orderable (closed
// windows only).
func (s *StatsStore) TypeStats(ctx context.Context, id provider.ID, serverType string, since time.Time) ([]models.LocationStats, error) {
	rows, err := db.New(s.db).ListTypeEventsSince(ctx, db.ListTypeEventsSinceParams{Provider: string(id), ServerType: serverType, Since: FormatTime(since)})
	if err != nil {
		return nil, fmt.Errorf("type events: %w", err)
	}
	type acc struct {
		times   int
		windows []float64
		openAt  time.Time
	}
	byLoc := map[string]*acc{}
	var order []string
	for _, r := range rows {
		a, ok := byLoc[r.Location]
		if !ok {
			a = &acc{}
			byLoc[r.Location] = a
			order = append(order, r.Location)
		}
		at, err := ParseTime(r.ObservedAt)
		if err != nil {
			return nil, err
		}
		switch {
		case r.Available != 0:
			a.times++
			a.openAt = at
		case !a.openAt.IsZero():
			a.windows = append(a.windows, at.Sub(a.openAt).Minutes())
			a.openAt = time.Time{}
		}
	}
	out := make([]models.LocationStats, 0, len(order))
	for _, loc := range order {
		a := byLoc[loc]
		out = append(out, models.LocationStats{Location: loc, TimesOrderable: a.times, MedianWindowMinutes: median(a.windows)})
	}
	return out, nil
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	sort.Float64s(xs)
	mid := len(xs) / 2
	if len(xs)%2 == 1 {
		return xs[mid]
	}
	return (xs[mid-1] + xs[mid]) / 2
}
