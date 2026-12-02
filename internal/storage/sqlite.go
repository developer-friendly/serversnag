// Package storage owns the SQLite database: connection, migrations, and the
// adapters that implement each consumer's narrow Store interface.
package storage

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite" // driver registration (pure Go; works with or without cgo)
)

// pragmas are applied by modernc.org/sqlite on every new connection.
var pragmas = []string{
	"_pragma=busy_timeout(5000)",
	"_pragma=synchronous(normal)",
	"_pragma=foreign_keys(on)",
	"_pragma=temp_store(memory)",
	"_pragma=journal_mode(wal)",
	"_pragma=journal_size_limit(67108864)",
	// IMMEDIATE takes the write lock at BEGIN, so a reader-turned-writer never
	// hits SQLITE_BUSY_SNAPSHOT, which busy_timeout does not retry.
	"_txlock=immediate",
}

// Open opens (creating if needed) the database file at path and pings it.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	dsn := "file:" + path + "?" + strings.Join(pragmas, "&")
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", path, err)
	}
	if err := sqlDB.PingContext(ctx); err != nil {
		if cerr := sqlDB.Close(); cerr != nil {
			return nil, fmt.Errorf("ping sqlite %s: %w (close: %w)", path, err, cerr)
		}
		return nil, fmt.Errorf("ping sqlite %s: %w", path, err)
	}
	return sqlDB, nil
}

// TimeLayout is the one stored time format: fixed width, UTC, so string
// comparison in SQL is chronological.
const TimeLayout = "2006-01-02T15:04:05.000Z"

// FormatTime renders t for storage.
func FormatTime(t time.Time) string { return t.UTC().Format(TimeLayout) }

// ParseTime reads a stored time.
func ParseTime(s string) (time.Time, error) {
	t, err := time.Parse(TimeLayout, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse stored time %q: %w", s, err)
	}
	return t, nil
}

// FormatTimePtr renders t, or nil for the zero time ("never").
func FormatTimePtr(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	s := FormatTime(t)
	return &s
}

// ParseTimePtr reads a nullable stored time; nil is the zero time.
func ParseTimePtr(s *string) (time.Time, error) {
	if s == nil {
		return time.Time{}, nil
	}
	return ParseTime(*s)
}
