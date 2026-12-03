package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/db"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/provider"
	"github.com/developer-friendly/serversnag/internal/tsid"
)

// DispatchStore implements dispatch.Store.
type DispatchStore struct{ db *sql.DB }

// NewDispatchStore wraps sqlDB.
func NewDispatchStore(sqlDB *sql.DB) *DispatchStore { return &DispatchStore{db: sqlDB} }

// MatchDestinations returns active destinations watching the provider's pair
// (or its type in any location).
func (s *DispatchStore) MatchDestinations(ctx context.Context, id provider.ID, serverType, location string) ([]notify.Destination, error) {
	rows, err := db.New(s.db).MatchDestinations(ctx, db.MatchDestinationsParams{Provider: string(id), ServerType: serverType, Location: location})
	if err != nil {
		return nil, fmt.Errorf("match destinations: %w", err)
	}
	out := make([]notify.Destination, 0, len(rows))
	for _, r := range rows {
		out = append(out, notify.Destination{ID: r.ID, Channel: notify.Channel(r.Channel), Target: r.Target, Secret: r.Secret})
	}
	return out, nil
}

// RecordDeliveries stores a batch of delivery results.
func (s *DispatchStore) RecordDeliveries(ctx context.Context, ds []models.Delivery) (err error) {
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
	for _, d := range ds {
		id, terr := tsid.New()
		if terr != nil {
			return terr
		}
		if err = q.InsertDelivery(ctx, db.InsertDeliveryParams{
			ID: id, DestinationID: d.DestinationID, EventID: d.EventID, Channel: d.Channel,
			Status: d.Status, ErrorCode: d.ErrorCode,
			DetectedAt: FormatTime(d.DetectedAt), SentAt: FormatTime(d.SentAt),
			LatencyMs: d.SentAt.Sub(d.DetectedAt).Milliseconds(),
		}); err != nil {
			return fmt.Errorf("insert delivery: %w", err)
		}
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// RecordFailure counts one failure and returns the new count.
func (s *DispatchStore) RecordFailure(ctx context.Context, id int64, code string) (int, error) {
	n, err := db.New(s.db).RecordFailure(ctx, db.RecordFailureParams{ID: id, ErrorCode: code, Now: FormatTime(time.Now())})
	if err != nil {
		return 0, fmt.Errorf("record failure %d: %w", id, err)
	}
	return int(n), nil
}

// ResetFailures clears the failure count after a success.
func (s *DispatchStore) ResetFailures(ctx context.Context, id int64) error {
	if err := db.New(s.db).ResetFailures(ctx, id); err != nil {
		return fmt.Errorf("reset failures %d: %w", id, err)
	}
	return nil
}

// Disable stops alerts to a dead destination.
func (s *DispatchStore) Disable(ctx context.Context, id int64) error {
	if err := db.New(s.db).DisableDestination(ctx, db.DisableDestinationParams{ID: id, Now: FormatTimePtr(time.Now())}); err != nil {
		return fmt.Errorf("disable %d: %w", id, err)
	}
	return nil
}

// MarkEventDispatched closes an event in the alert outbox.
func (s *DispatchStore) MarkEventDispatched(ctx context.Context, eventID int64, now time.Time) error {
	if err := db.New(s.db).MarkEventDispatched(ctx, db.MarkEventDispatchedParams{ID: eventID, Now: FormatTimePtr(now)}); err != nil {
		return fmt.Errorf("mark event %d dispatched: %w", eventID, err)
	}
	return nil
}

// ListUndispatchedAlertEvents returns outbox events observed since since.
func (s *DispatchStore) ListUndispatchedAlertEvents(ctx context.Context, since time.Time) ([]availability.Change, error) {
	rows, err := db.New(s.db).ListUndispatchedAlertEvents(ctx, FormatTime(since))
	if err != nil {
		return nil, fmt.Errorf("list undispatched events: %w", err)
	}
	out := make([]availability.Change, 0, len(rows))
	for _, r := range rows {
		at, err := ParseTime(r.ObservedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, availability.Change{
			EventID: r.ID, Pair: availability.Pair{Provider: provider.ID(r.Provider), ServerType: r.ServerType, Location: r.Location},
			Available: r.Available != 0, At: at, Alert: true,
		})
	}
	return out, nil
}
