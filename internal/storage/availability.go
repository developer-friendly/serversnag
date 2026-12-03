package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/db"
	"github.com/developer-friendly/serversnag/internal/provider"
)

// AvailabilityStore implements availability.Store.
type AvailabilityStore struct{ db *sql.DB }

// NewAvailabilityStore wraps sqlDB.
func NewAvailabilityStore(sqlDB *sql.DB) *AvailabilityStore { return &AvailabilityStore{db: sqlDB} }

// ListPairStates loads every stored pair.
func (s *AvailabilityStore) ListPairStates(ctx context.Context) ([]availability.Cell, error) {
	rows, err := db.New(s.db).ListPairStates(ctx)
	if err != nil {
		return nil, fmt.Errorf("list pair states: %w", err)
	}
	out := make([]availability.Cell, 0, len(rows))
	for _, r := range rows {
		c := availability.Cell{
			Pair:      availability.Pair{Provider: provider.ID(r.Provider), ServerType: r.ServerType, Location: r.Location},
			Available: r.Available != 0,
			Stock:     provider.Stock(r.Stock), LeadTime: r.LeadTime, PriceMonthly: r.PriceMonthly,
		}
		if c.ChangedAt, err = ParseTime(r.ChangedAt); err != nil {
			return nil, err
		}
		if c.LastAvailableAt, err = ParseTimePtr(r.LastAvailableAt); err != nil {
			return nil, err
		}
		if c.LastFellAt, err = ParseTimePtr(r.LastFellAt); err != nil {
			return nil, err
		}
		if c.LastSeenAt, err = ParseTime(r.LastSeenAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// SaveChanges writes changed cells and change events in one transaction.
func (s *AvailabilityStore) SaveChanges(ctx context.Context, changes []availability.Change, cells []availability.Cell) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() {
		if err != nil {
			if rerr := tx.Rollback(); rerr != nil {
				err = fmt.Errorf("%w (rollback: %w)", err, rerr)
			}
		}
	}()
	q := db.New(tx)
	for _, c := range cells {
		if err = q.UpsertPairState(ctx, db.UpsertPairStateParams{
			Provider:        string(c.Provider),
			ServerType:      c.ServerType,
			Location:        c.Location,
			Available:       boolInt(c.Available),
			ChangedAt:       FormatTime(c.ChangedAt),
			LastAvailableAt: FormatTimePtr(c.LastAvailableAt),
			LastFellAt:      FormatTimePtr(c.LastFellAt),
			LastSeenAt:      FormatTime(c.LastSeenAt),
			Stock:           string(c.Stock),
			LeadTime:        c.LeadTime,
			PriceMonthly:    c.PriceMonthly,
		}); err != nil {
			return fmt.Errorf("upsert pair %s@%s: %w", c.ServerType, c.Location, err)
		}
	}
	for _, ch := range changes {
		if err = q.InsertAvailabilityEvent(ctx, db.InsertAvailabilityEventParams{
			ID:         ch.EventID,
			Provider:   string(ch.Provider),
			ServerType: ch.ServerType,
			Location:   ch.Location,
			Available:  boolInt(ch.Available),
			ObservedAt: FormatTime(ch.At),
			Alert:      boolInt(ch.Alert),
		}); err != nil {
			return fmt.Errorf("insert event %d: %w", ch.EventID, err)
		}
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// LoadCatalog returns the last saved catalog, or a zero one before the first.
func (s *AvailabilityStore) LoadCatalog(ctx context.Context) (availability.Catalog, error) {
	var c availability.Catalog
	body, err := db.New(s.db).GetCatalog(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	if err != nil {
		return c, fmt.Errorf("get catalog: %w", err)
	}
	if err := json.Unmarshal([]byte(body), &c); err != nil {
		return c, fmt.Errorf("decode catalog: %w", err)
	}
	return c, nil
}

// SaveCatalog replaces the saved catalog.
func (s *AvailabilityStore) SaveCatalog(ctx context.Context, c availability.Catalog) error {
	body, err := json.Marshal(c)
	if err != nil {
		return fmt.Errorf("encode catalog: %w", err)
	}
	if err := db.New(s.db).SaveCatalog(ctx, db.SaveCatalogParams{Body: string(body), Now: FormatTime(time.Now())}); err != nil {
		return fmt.Errorf("save catalog: %w", err)
	}
	return nil
}
