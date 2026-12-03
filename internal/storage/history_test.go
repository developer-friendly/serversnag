package storage

import (
	"context"
	"database/sql"
	"io/fs"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/provider"
)

type historyRow struct {
	Provider, ServerType, Location string
	Available                      int
	Stock, LeadTime, Price, At     string
}

func historyRows(t *testing.T, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}) []historyRow {
	t.Helper()
	rows, err := q.QueryContext(context.Background(), `SELECT provider, server_type, location, available, stock, lead_time, price_monthly, observed_at FROM offer_history ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	}()
	var out []historyRow
	for rows.Next() {
		var r historyRow
		if err := rows.Scan(&r.Provider, &r.ServerType, &r.Location, &r.Available, &r.Stock, &r.LeadTime, &r.Price, &r.At); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSaveChangesWritesHistory(t *testing.T) {
	sqlDB := openTest(t)
	at := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	ks := availability.Pair{Provider: provider.OVH, ServerType: "24sk10", Location: "gra"}
	history := []availability.Record{
		{Pair: ks, Available: true, Stock: provider.StockLow, LeadTime: "24H", PriceMonthly: "12.29", At: at},
		{Pair: ks, Stock: availability.StockWithdrawn, At: at.Add(time.Minute)},
	}
	if err := NewAvailabilityStore(sqlDB).SaveChanges(context.Background(), nil, nil, history); err != nil {
		t.Fatal(err)
	}
	want := []historyRow{
		{"ovh", "24sk10", "gra", 1, "low", "24H", "12.29", "2026-12-03T10:00:00.000Z"},
		{"ovh", "24sk10", "gra", 0, "withdrawn", "", "", "2026-12-03T10:01:00.000Z"},
	}
	got := historyRows(t, sqlDB)
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("rows %+v, want %+v", got, want)
	}
}

// The upgrade gives every pair already stored its first line, so a history
// never starts at a pair's next change with nothing before it.
func TestMigrationSeedsHistory(t *testing.T) {
	ctx := context.Background()
	sqlDB, err := Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})
	names, err := fs.Glob(migrationsFS, "migrations/00000[1-4]_*")
	if err != nil {
		t.Fatal(err)
	}
	before := fstest.MapFS{}
	for _, n := range names {
		body, err := fs.ReadFile(migrationsFS, n)
		if err != nil {
			t.Fatal(err)
		}
		before["m/"+filepath.Base(n)] = &fstest.MapFile{Data: body}
	}
	if err := migrateFrom(sqlDB, before, "m"); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO pair_state (provider, server_type, location, available, changed_at, last_seen_at, stock, lead_time, price_monthly) VALUES
		('hetzner', 'cax21', 'fsn1', 1, '2026-11-24T13:56:58.276Z', '2026-11-24T13:56:58.276Z', 'available', '', '7.99'),
		('ovh', '24sk10', 'gra', 0, '2026-11-24T13:56:58.276Z', '2026-11-24T13:56:58.276Z', 'unavailable', '72H', '12.29')`); err != nil {
		t.Fatal(err)
	}
	start := time.Now().Add(-time.Second)
	if err := Migrate(sqlDB); err != nil {
		t.Fatal(err)
	}
	got := historyRows(t, sqlDB)
	if len(got) != 2 {
		t.Fatalf("seeded %+v, want one line per stored pair", got)
	}
	for _, r := range got {
		// Stored times are compared as strings: the seed must be in the one
		// layout, not merely parseable.
		at, err := ParseTime(r.At)
		if err != nil || FormatTime(at) != r.At || at.Before(start) || at.After(time.Now().Add(time.Second)) {
			t.Fatalf("seed time %q (%v)", r.At, err)
		}
	}
	got[0].At, got[1].At = "", ""
	want := []historyRow{{"hetzner", "cax21", "fsn1", 1, "available", "", "7.99", ""}, {"ovh", "24sk10", "gra", 0, "unavailable", "72H", "12.29", ""}}
	if got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("seeded %+v, want %+v", got, want)
	}
}

func TestPruneHistoryBefore(t *testing.T) {
	sqlDB := openTest(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	p := availability.Pair{Provider: provider.Hetzner, ServerType: "cax21", Location: "fsn1"}
	if err := NewAvailabilityStore(sqlDB).SaveChanges(ctx, nil, nil, []availability.Record{
		{Pair: p, Available: true, At: at.Add(-time.Second)}, {Pair: p, At: at},
	}); err != nil {
		t.Fatal(err)
	}
	n, err := NewJobsStore(sqlDB).PruneHistoryBefore(ctx, at)
	if err != nil || n != 1 {
		t.Fatalf("pruned %d (%v), want the one line older than the cutoff", n, err)
	}
	if got := historyRows(t, sqlDB); len(got) != 1 || got[0].At != "2026-12-03T10:00:00.000Z" {
		t.Fatalf("left %+v", got)
	}
}
