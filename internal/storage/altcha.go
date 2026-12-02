package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/developer-friendly/serversnag/internal/db"
)

// AltchaStore implements api.ReplayStore: spent challenge signatures survive
// restarts until they expire.
type AltchaStore struct{ db *sql.DB }

// NewAltchaStore wraps sqlDB.
func NewAltchaStore(sqlDB *sql.DB) *AltchaStore { return &AltchaStore{db: sqlDB} }

// MarkUsed records signature and reports whether it was unused.
func (s *AltchaStore) MarkUsed(ctx context.Context, signature string, expiresAt time.Time) (bool, error) {
	n, err := db.New(s.db).InsertAltchaUsed(ctx, db.InsertAltchaUsedParams{Signature: signature, ExpiresAt: FormatTime(expiresAt)})
	if err != nil {
		return false, fmt.Errorf("mark altcha used: %w", err)
	}
	return n == 1, nil
}
