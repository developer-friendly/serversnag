package storage

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/developer-friendly/serversnag/internal/db"
)

// MoveWatches copies from's watches onto to (duplicates collapse) and removes
// them from from, in one transaction.
func MoveWatches(ctx context.Context, sqlDB *sql.DB, from, to int64) (err error) {
	tx, err := sqlDB.BeginTx(ctx, nil)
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
	if err = q.CopyWatches(ctx, db.CopyWatchesParams{ToID: to, FromID: from}); err != nil {
		return fmt.Errorf("copy watches: %w", err)
	}
	if err = q.DeleteWatches(ctx, from); err != nil {
		return fmt.Errorf("delete source watches: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}
