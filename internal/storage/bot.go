package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/developer-friendly/serversnag/internal/db"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/provider"
)

// BotStore implements bot.BotStore.
type BotStore struct{ db *sql.DB }

// NewBotStore wraps sqlDB.
func NewBotStore(sqlDB *sql.DB) *BotStore { return &BotStore{db: sqlDB} }

// ActivateTelegram binds chatID to the pending destination for verifyHash.
// When the chat already has a subscription, the pending watches merge into
// it and the pending row is deleted. watched lists the providers the surviving
// destination watches, each once.
func (s *BotStore) ActivateTelegram(ctx context.Context, verifyHash string, chatID int64, now time.Time) (id int64, watched []provider.ID, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, fmt.Errorf("begin: %w", err)
	}
	defer func() {
		if err != nil {
			if rerr := tx.Rollback(); rerr != nil {
				err = fmt.Errorf("%w (rollback: %w)", err, rerr)
			}
		}
	}()
	q := db.New(tx)
	pending, err := q.GetPendingByVerifyHash(ctx, db.GetPendingByVerifyHashParams{VerifyTokenHash: &verifyHash, Channel: string(notify.ChannelTelegram), Now: FormatTimePtr(now)})
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil, models.ErrNotFound
	}
	if err != nil {
		return 0, nil, fmt.Errorf("pending by verify hash: %w", err)
	}
	target := strconv.FormatInt(chatID, 10)
	hash := notify.TargetHash(notify.ChannelTelegram, target)
	existing, err := q.GetActiveDestinationByTarget(ctx, db.GetActiveDestinationByTargetParams{Channel: string(notify.ChannelTelegram), TargetHash: hash})
	switch {
	case err == nil:
		if merr := mergeInto(ctx, q, pending.ID, existing.ID); merr != nil {
			return 0, nil, merr
		}
		id = existing.ID
	case errors.Is(err, sql.ErrNoRows):
		if aerr := q.ActivateDestination(ctx, db.ActivateDestinationParams{ID: pending.ID, Target: target, TargetHash: hash, Now: FormatTimePtr(now)}); aerr != nil {
			return 0, nil, fmt.Errorf("activate: %w", aerr)
		}
		id = pending.ID
	default:
		return 0, nil, fmt.Errorf("existing by target: %w", err)
	}
	rows, err := q.ListWatches(ctx, id)
	if err != nil {
		return 0, nil, fmt.Errorf("list watches: %w", err)
	}
	for _, w := range rows {
		if p := provider.ID(w.Provider); !slices.Contains(watched, p) {
			watched = append(watched, p)
		}
	}
	if err = tx.Commit(); err != nil {
		return 0, nil, fmt.Errorf("commit: %w", err)
	}
	return id, watched, nil
}

// mergeInto moves from's watches onto to and deletes from.
func mergeInto(ctx context.Context, q *db.Queries, from, to int64) error {
	if err := q.CopyWatches(ctx, db.CopyWatchesParams{ToID: to, FromID: from}); err != nil {
		return fmt.Errorf("copy watches: %w", err)
	}
	if err := q.DeleteDestination(ctx, from); err != nil {
		return fmt.Errorf("delete merged destination: %w", err)
	}
	return nil
}

// DeleteByTelegramChat removes every destination bound to the chat.
func (s *BotStore) DeleteByTelegramChat(ctx context.Context, chatID int64) (int, error) {
	n, err := db.New(s.db).DeleteByTelegramChat(ctx, strconv.FormatInt(chatID, 10))
	if err != nil {
		return 0, fmt.Errorf("delete telegram chat: %w", err)
	}
	return int(n), nil
}
