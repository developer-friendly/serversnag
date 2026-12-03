package storage

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/developer-friendly/serversnag/internal/db"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/provider"
	"github.com/developer-friendly/serversnag/internal/tsid"
)

// SubStore implements api.SubStore.
type SubStore struct{ db *sql.DB }

// NewSubStore wraps sqlDB.
func NewSubStore(sqlDB *sql.DB) *SubStore { return &SubStore{db: sqlDB} }

// inTx runs fn in one transaction.
func (s *SubStore) inTx(ctx context.Context, fn func(q *db.Queries) error) (err error) {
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
	if ferr := fn(db.New(tx)); ferr != nil {
		return ferr
	}
	if cerr := tx.Commit(); cerr != nil {
		return fmt.Errorf("commit: %w", cerr)
	}
	return nil
}

func insertWatches(ctx context.Context, q *db.Queries, id int64, ws []models.Watch) error {
	for _, w := range ws {
		if err := q.InsertWatch(ctx, db.InsertWatchParams{DestinationID: id, Provider: cmp.Or(w.Provider, string(provider.Hetzner)), ServerType: w.ServerType, Location: w.Location}); err != nil {
			return fmt.Errorf("insert watch: %w", err)
		}
	}
	return nil
}

// CreatePending stores an unverified destination with its watches.
func (s *SubStore) CreatePending(ctx context.Context, ch notify.Channel, target, targetHash, verifyHash string, expires time.Time, ws []models.Watch) (int64, error) {
	id, err := tsid.New()
	if err != nil {
		return 0, err
	}
	now := FormatTime(time.Now())
	exp := FormatTime(expires)
	err = s.inTx(ctx, func(q *db.Queries) error {
		if err := q.CreateDestination(ctx, db.CreateDestinationParams{
			ID: id, Channel: string(ch), Target: target, TargetHash: targetHash, Status: "pending",
			VerifyTokenHash: &verifyHash, VerifyExpiresAt: &exp, CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			return fmt.Errorf("create pending: %w", err)
		}
		return insertWatches(ctx, q, id, ws)
	})
	return id, err
}

// CreateActive stores a verified destination. A target that is already
// subscribed gets its own destination: the caller proved nothing about owning
// the existing one, so nothing of it is touched or revealed.
func (s *SubStore) CreateActive(ctx context.Context, ch notify.Channel, target, targetHash, secret string, ws []models.Watch) (int64, error) {
	id, err := tsid.New()
	if err != nil {
		return 0, err
	}
	now := FormatTime(time.Now())
	err = s.inTx(ctx, func(q *db.Queries) error {
		if cerr := q.CreateDestination(ctx, db.CreateDestinationParams{
			ID: id, Channel: string(ch), Target: target, TargetHash: targetHash, Secret: secret, Status: "active",
			CreatedAt: now, UpdatedAt: now, VerifiedAt: &now,
		}); cerr != nil {
			return fmt.Errorf("create active: %w", cerr)
		}
		return insertWatches(ctx, q, id, ws)
	})
	return id, err
}

// CountForTarget counts the live destinations that share target's party: for
// webhooks and self-hosted ntfy the registrable domain (notify.HostKey), for
// every other target the exact target.
func (s *SubStore) CountForTarget(ctx context.Context, ch notify.Channel, target string) (int, error) {
	q := db.New(s.db)
	key := notify.HostKey(ch, target)
	if key == "" {
		n, err := q.CountActiveByTarget(ctx, db.CountActiveByTargetParams{Channel: string(ch), TargetHash: notify.TargetHash(ch, target)})
		if err != nil {
			return 0, fmt.Errorf("count by target: %w", err)
		}
		return int(n), nil
	}
	rows, err := q.ListHostedDestinations(ctx)
	if err != nil {
		return 0, fmt.Errorf("list hosted destinations: %w", err)
	}
	n := 0
	for _, r := range rows {
		if notify.HostKey(notify.Channel(r.Channel), r.Target) == key {
			n++
		}
	}
	return n, nil
}

// ConfirmEmail activates the pending destination for verifyHash, merging into
// an existing subscription for the same address.
func (s *SubStore) ConfirmEmail(ctx context.Context, verifyHash string, now time.Time) (id int64, err error) {
	err = s.inTx(ctx, func(q *db.Queries) error {
		p, perr := q.GetPendingByVerifyHash(ctx, db.GetPendingByVerifyHashParams{VerifyTokenHash: &verifyHash, Channel: string(notify.ChannelEmail), Now: FormatTimePtr(now)})
		if errors.Is(perr, sql.ErrNoRows) {
			return models.ErrNotFound
		}
		if perr != nil {
			return fmt.Errorf("pending by verify hash: %w", perr)
		}
		existing, gerr := q.GetActiveDestinationByTarget(ctx, db.GetActiveDestinationByTargetParams{Channel: p.Channel, TargetHash: p.TargetHash})
		switch {
		case gerr == nil:
			id = existing.ID
			return mergeInto(ctx, q, p.ID, existing.ID)
		case !errors.Is(gerr, sql.ErrNoRows):
			return fmt.Errorf("existing by target: %w", gerr)
		}
		id = p.ID
		return q.ActivateDestination(ctx, db.ActivateDestinationParams{ID: p.ID, Target: p.Target, TargetHash: p.TargetHash, Now: FormatTimePtr(now)})
	})
	return id, err
}

// Get loads a destination with its watches.
func (s *SubStore) Get(ctx context.Context, id int64) (models.Subscription, error) {
	q := db.New(s.db)
	d, err := q.GetDestination(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return models.Subscription{}, models.ErrNotFound
	}
	if err != nil {
		return models.Subscription{}, fmt.Errorf("get destination: %w", err)
	}
	rows, err := q.ListWatches(ctx, id)
	if err != nil {
		return models.Subscription{}, fmt.Errorf("list watches: %w", err)
	}
	sub := models.Subscription{ID: d.ID, Channel: d.Channel, Target: d.Target, Secret: d.Secret, Status: d.Status, Watches: make([]models.Watch, 0, len(rows))}
	for _, r := range rows {
		sub.Watches = append(sub.Watches, models.Watch{Provider: r.Provider, ServerType: r.ServerType, Location: r.Location})
	}
	return sub, nil
}

// ReplaceWatches swaps a destination's watches.
func (s *SubStore) ReplaceWatches(ctx context.Context, id int64, ws []models.Watch) error {
	return s.inTx(ctx, func(q *db.Queries) error {
		if err := q.DeleteWatches(ctx, id); err != nil {
			return fmt.Errorf("delete watches: %w", err)
		}
		return insertWatches(ctx, q, id, ws)
	})
}

// SetPaused pauses or resumes alerts. Resuming starts fresh: a destination
// the dispatcher disabled gets its failure count back to zero.
func (s *SubStore) SetPaused(ctx context.Context, id int64, paused bool) error {
	q, now := db.New(s.db), FormatTime(time.Now())
	if !paused {
		if err := q.ResumeDestination(ctx, db.ResumeDestinationParams{ID: id, Now: now}); err != nil {
			return fmt.Errorf("resume: %w", err)
		}
		return nil
	}
	if err := q.SetDestinationStatus(ctx, db.SetDestinationStatusParams{ID: id, Status: "paused", Now: now}); err != nil {
		return fmt.Errorf("pause: %w", err)
	}
	return nil
}

// Delete hard-deletes the destination and its watches.
func (s *SubStore) Delete(ctx context.Context, id int64) error {
	return s.inTx(ctx, func(q *db.Queries) error {
		if _, err := q.GetDestination(ctx, id); errors.Is(err, sql.ErrNoRows) {
			return models.ErrNotFound
		} else if err != nil {
			return fmt.Errorf("get destination: %w", err)
		}
		return q.DeleteDestination(ctx, id)
	})
}

const emailLimitWindow = 24 * time.Hour

// ReserveEmailSend records one confirmation email to the address behind key
// and reports whether it fits: at most perAddress per address and dailyCap in
// all within the last 24 hours. Persisted, so a restart does not reset it.
func (s *SubStore) ReserveEmailSend(ctx context.Context, key string, now time.Time, perAddress, dailyCap int) (bool, error) {
	q := db.New(s.db)
	since := FormatTime(now.Add(-emailLimitWindow))
	if _, err := q.PruneEmailSends(ctx, since); err != nil {
		return false, fmt.Errorf("prune email sends: %w", err)
	}
	n, err := q.ReserveEmailSend(ctx, db.ReserveEmailSendParams{
		KeyHash: notify.TargetHash(notify.ChannelEmail, key), Now: FormatTime(now), Since: since, PerKey: int64(perAddress), GlobalCap: int64(dailyCap),
	})
	if err != nil {
		return false, fmt.Errorf("reserve email send: %w", err)
	}
	return n == 1, nil
}
