package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/developer-friendly/serversnag/internal/db"
	"github.com/developer-friendly/serversnag/internal/jobs"
)

// JobsStore implements jobs.Store.
type JobsStore struct{ db *sql.DB }

// NewJobsStore wraps sqlDB.
func NewJobsStore(sqlDB *sql.DB) *JobsStore { return &JobsStore{db: sqlDB} }

// PruneDeliveriesBefore deletes delivery records older than cutoff.
func (s *JobsStore) PruneDeliveriesBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return db.New(s.db).PruneDeliveriesBefore(ctx, FormatTime(cutoff))
}

// DeleteUnverifiedBefore deletes pending destinations created before cutoff.
func (s *JobsStore) DeleteUnverifiedBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return db.New(s.db).DeleteUnverifiedBefore(ctx, FormatTime(cutoff))
}

// DeleteDisabledBefore deletes destinations disabled before cutoff.
func (s *JobsStore) DeleteDisabledBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return db.New(s.db).DeleteDisabledBefore(ctx, FormatTimePtr(cutoff))
}

// PruneEventsBefore deletes availability history older than cutoff.
func (s *JobsStore) PruneEventsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return db.New(s.db).PruneEventsBefore(ctx, FormatTime(cutoff))
}

// PruneHistoryBefore deletes offer history older than cutoff.
func (s *JobsStore) PruneHistoryBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return db.New(s.db).PruneOfferHistoryBefore(ctx, FormatTime(cutoff))
}

// PruneAltchaUsed forgets expired challenge signatures.
func (s *JobsStore) PruneAltchaUsed(ctx context.Context, now time.Time) (int64, error) {
	return db.New(s.db).PruneAltchaUsed(ctx, FormatTime(now))
}

// CountDestinations groups destinations by channel and status.
func (s *JobsStore) CountDestinations(ctx context.Context) ([]jobs.DestinationCount, error) {
	rows, err := db.New(s.db).CountDestinationsByChannelStatus(ctx)
	if err != nil {
		return nil, fmt.Errorf("count destinations: %w", err)
	}
	out := make([]jobs.DestinationCount, 0, len(rows))
	for _, r := range rows {
		out = append(out, jobs.DestinationCount{Channel: r.Channel, Status: r.Status, N: r.N})
	}
	return out, nil
}
