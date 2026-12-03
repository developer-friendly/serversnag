package storage

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/developer-friendly/serversnag/internal/db"
)

func openTest(t *testing.T) *sql.DB {
	t.Helper()
	ctx := context.Background()
	sqlDB, err := Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})
	if err := Migrate(sqlDB); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return sqlDB
}

func tables(t *testing.T, sqlDB *sql.DB) map[string]bool {
	t.Helper()
	rows, err := sqlDB.Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		got[n] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return got
}

var appTables = []string{"destinations", "watches", "pair_state", "availability_events", "deliveries", "altcha_used", "catalog", "email_sends"}

func TestMigrateUpDown(t *testing.T) {
	sqlDB := openTest(t)
	got := tables(t, sqlDB)
	for _, n := range appTables {
		if !got[n] {
			t.Fatalf("table %s missing after up", n)
		}
	}
	m, err := newMigrate(sqlDB)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Down(); err != nil {
		t.Fatalf("down: %v", err)
	}
	got = tables(t, sqlDB)
	for _, n := range appTables {
		if got[n] {
			t.Fatalf("table %s still present after down", n)
		}
	}
	if err := Migrate(sqlDB); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

func TestTimeFormatSortsChronologically(t *testing.T) {
	a := time.Date(2026, 11, 11, 9, 59, 59, 999_000_000, time.UTC)
	b := a.Add(time.Millisecond)
	fa, fb := FormatTime(a), FormatTime(b)
	if fa >= fb {
		t.Fatalf("%q should sort before %q", fa, fb)
	}
	if len(fa) != len("2006-01-02T15:04:05.000Z") {
		t.Fatalf("not fixed width: %q", fa)
	}
	back, err := ParseTime(fb)
	if err != nil || !back.Equal(b) {
		t.Fatalf("round trip: %v %v", back, err)
	}
	local := b.In(time.FixedZone("x", 7*3600))
	if FormatTime(local) != fb {
		t.Fatal("must normalize to UTC")
	}
}

func addDest(t *testing.T, q *db.Queries, id int64, status string, watches ...[2]string) {
	t.Helper()
	ctx := context.Background()
	now := FormatTime(time.Now())
	if err := q.CreateDestination(ctx, db.CreateDestinationParams{
		ID: id, Channel: "webhook", Target: "https://example.com/" + status, TargetHash: status,
		Status: status, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	for _, w := range watches {
		if err := q.InsertWatch(ctx, db.InsertWatchParams{DestinationID: id, Provider: "hetzner", ServerType: w[0], Location: w[1]}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMatchDestinations(t *testing.T) {
	sqlDB := openTest(t)
	q := db.New(sqlDB)
	ctx := context.Background()
	addDest(t, q, 1, "active", [2]string{"cax21", "fsn1"})
	addDest(t, q, 2, "active", [2]string{"cax21", "*"})
	addDest(t, q, 3, "paused", [2]string{"cax21", "fsn1"})
	addDest(t, q, 4, "disabled", [2]string{"cax21", "fsn1"})
	addDest(t, q, 5, "pending", [2]string{"cax21", "fsn1"})
	addDest(t, q, 6, "active", [2]string{"cax31", "fsn1"})
	rows, err := q.MatchDestinations(ctx, db.MatchDestinationsParams{Provider: "hetzner", ServerType: "cax21", Location: "fsn1"})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[int64]bool{}
	for _, r := range rows {
		ids[r.ID] = true
	}
	if len(ids) != 2 || !ids[1] || !ids[2] {
		t.Fatalf("got %v, want destinations 1 and 2", ids)
	}
}

func TestMoveWatches(t *testing.T) {
	sqlDB := openTest(t)
	q := db.New(sqlDB)
	ctx := context.Background()
	addDest(t, q, 1, "active", [2]string{"cax21", "fsn1"}, [2]string{"cx23", "*"})
	addDest(t, q, 2, "pending", [2]string{"cax21", "fsn1"}, [2]string{"cax31", "hel1"})
	if err := MoveWatches(ctx, sqlDB, 2, 1); err != nil {
		t.Fatal(err)
	}
	got, err := q.ListWatches(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("want union of 3 watches, got %+v", got)
	}
	left, err := q.ListWatches(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("source still has %d watches", len(left))
	}
}

func TestDeleteCascadesWatches(t *testing.T) {
	sqlDB := openTest(t)
	q := db.New(sqlDB)
	ctx := context.Background()
	addDest(t, q, 1, "active", [2]string{"cax21", "fsn1"})
	if err := q.DeleteDestination(ctx, 1); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := sqlDB.QueryRow(`SELECT COUNT(*) FROM watches`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("watches left: %d", n)
	}
}

// After a rollback, the previous binary meets a database a newer one already
// migrated. Migrations are expand-only, so it must start, not crash-loop.
func TestMigrateToleratesNewerSchema(t *testing.T) {
	sqlDB := openTest(t)
	if _, err := sqlDB.Exec(`UPDATE schema_migrations SET version = 999`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(sqlDB); !errors.Is(err, ErrSchemaAhead) {
		t.Fatalf("migrate on a newer schema: %v", err)
	}
}
