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
	"github.com/developer-friendly/serversnag/internal/hcloud"
	"github.com/developer-friendly/serversnag/internal/provider"
	"github.com/developer-friendly/serversnag/internal/provider/hetzner"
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
func (s *AvailabilityStore) SaveChanges(ctx context.Context, changes []availability.Change, cells []availability.Cell, history []availability.Record) (err error) {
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
	for _, r := range history {
		if err = q.InsertOfferHistory(ctx, db.InsertOfferHistoryParams{
			Provider:     string(r.Provider),
			ServerType:   r.ServerType,
			Location:     r.Location,
			Available:    boolInt(r.Available),
			Stock:        string(r.Stock),
			LeadTime:     r.LeadTime,
			PriceMonthly: r.PriceMonthly,
			ObservedAt:   FormatTime(r.At),
		}); err != nil {
			return fmt.Errorf("insert history of %s@%s: %w", r.ServerType, r.Location, err)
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

// LoadCatalog returns a provider's last saved catalogue, or a zero one before
// the first.
func (s *AvailabilityStore) LoadCatalog(ctx context.Context, id provider.ID) (availability.Catalog, error) {
	var c availability.Catalog
	body, err := db.New(s.db).GetProviderCatalog(ctx, string(id))
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	if err != nil {
		return c, fmt.Errorf("get %s catalog: %w", id, err)
	}
	if err := json.Unmarshal([]byte(body), &c); err != nil {
		return c, fmt.Errorf("decode %s catalog: %w", id, err)
	}
	return c, nil
}

// SaveCatalog replaces a provider's saved catalogue.
func (s *AvailabilityStore) SaveCatalog(ctx context.Context, id provider.ID, c availability.Catalog) error {
	return saveCatalog(ctx, db.New(s.db), id, c)
}

func saveCatalog(ctx context.Context, q *db.Queries, id provider.ID, c availability.Catalog) error {
	body, err := json.Marshal(c)
	if err != nil {
		return fmt.Errorf("encode %s catalog: %w", id, err)
	}
	if err := q.SaveProviderCatalog(ctx, db.SaveProviderCatalogParams{Provider: string(id), Body: string(body), Now: FormatTime(time.Now())}); err != nil {
		return fmt.Errorf("save %s catalog: %w", id, err)
	}
	return nil
}

// legacyCatalog is the one row the previous release saved: Hetzner's own
// server types and locations.
type legacyCatalog struct {
	Types     []hcloud.ServerType `json:"types"`
	Locations []hcloud.Location   `json:"locations"`
}

// BridgeLegacyCatalog carries the previous release's catalogue over, once:
// when Hetzner has no catalogue in the new table yet and the old table holds
// one. Products and locations go to the new table, and each stored Hetzner
// pair that has no price takes its price from the old catalogue, which is
// where prices used to live. So the first start after the upgrade serves the
// board and replays alerts before Hetzner answers. The old catalogue does not
// say what its prices are in, so until Hetzner does, a price is stored and
// served but never written out with a currency.
//
// The old row is left as it is: the previous release still reads it after a
// rollback.
func (s *AvailabilityStore) BridgeLegacyCatalog(ctx context.Context) error {
	q := db.New(s.db)
	switch _, err := q.GetProviderCatalog(ctx, string(provider.Hetzner)); {
	case err == nil:
		return nil
	case !errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("get hetzner catalog: %w", err)
	}
	body, err := q.GetCatalog(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get legacy catalog: %w", err)
	}
	var legacy legacyCatalog
	if err := json.Unmarshal([]byte(body), &legacy); err != nil {
		return fmt.Errorf("decode legacy catalog: %w", err)
	}
	obs := hetzner.FromWire(legacy.Types, legacy.Locations)

	return NewSubStore(s.db).inTx(ctx, func(q *db.Queries) error {
		if err := saveCatalog(ctx, q, provider.Hetzner, availability.Catalog{Products: obs.Products, Locations: obs.Locations}); err != nil {
			return err
		}
		// From Hetzner's own price list, not from the offers: a pair being
		// withdrawn is still on the board until the first poll, with its price.
		for _, st := range legacy.Types {
			for _, p := range st.Prices {
				if err := q.SetPairPriceIfEmpty(ctx, db.SetPairPriceIfEmptyParams{
					PriceMonthly: p.PriceMonthly.Gross, Provider: string(provider.Hetzner), ServerType: st.Name, Location: p.Location,
				}); err != nil {
					return fmt.Errorf("price %s@%s: %w", st.Name, p.Location, err)
				}
			}
		}
		return nil
	})
}
