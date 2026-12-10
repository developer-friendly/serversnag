package storage

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/db"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/provider"
)

// v1Statements returns every SQL statement the v1.0.0 binary runs, by name,
// from the file generated out of that tag.
func v1Statements(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "v1.0.0-statements.sql"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, block := range strings.Split(string(b), "-- name: ")[1:] {
		head, _, _ := strings.Cut(block, "\n")
		name, _, _ := strings.Cut(head, " ")
		out[name] = "-- name: " + block
	}
	if len(out) != 38 {
		t.Fatalf("parsed %d statements of v1.0.0, want 38", len(out))
	}
	return out
}

var numbered = regexp.MustCompile(`\?(\d+)`)

// placeholders counts the arguments a statement takes.
func placeholders(stmt string) int {
	n := 0
	for _, m := range numbered.FindAllStringSubmatch(stmt, -1) {
		if i, err := strconv.Atoi(m[1]); err == nil && i > n {
			n = i
		}
	}
	if n == 0 {
		n = strings.Count(stmt, "?")
	}
	return n
}

// A rollback puts the v1.0.0 binary on the schema this one migrated. Every
// statement it runs must still be accepted, with rows of a second provider
// present.
func TestV1StatementsRunOnNewSchema(t *testing.T) {
	sqlDB := openTest(t)
	ctx := context.Background()
	q := db.New(sqlDB)
	addDest(t, q, 1, "active", [2]string{"cax21", "fsn1"})
	for _, seed := range []string{
		`INSERT INTO watches (destination_id, provider, server_type, location) VALUES (1, 'ovh', '24sk10', '*')`,
		`INSERT INTO pair_state (provider, server_type, location, available, changed_at, last_seen_at, stock, lead_time, price_monthly)
		 VALUES ('ovh', '24sk10', 'gra', 1, '2026-12-03T10:00:00.000Z', '2026-12-03T10:00:00.000Z', 'low', '24H', '12.29')`,
		`INSERT INTO availability_events (id, provider, server_type, location, available, observed_at, alert)
		 VALUES (7, 'ovh', '24sk10', 'gra', 1, '2026-12-03T10:00:00.000Z', 1)`,
		`INSERT INTO catalog (id, body, updated_at) VALUES (1, '{}', '2026-12-03T10:00:00.000Z')`,
		`INSERT INTO provider_catalog (provider, body, updated_at) VALUES ('ovh', '{}', '2026-12-03T10:00:00.000Z')`,
	} {
		if _, err := sqlDB.ExecContext(ctx, seed); err != nil {
			t.Fatalf("seed: %v\n%s", err, seed)
		}
	}

	stmts := v1Statements(t)
	names := make([]string, 0, len(stmts))
	for name := range stmts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			stmt := stmts[name]
			// Each statement runs alone and is rolled back, with 9 for every
			// argument: a fresh key for inserts, a miss for lookups. Foreign
			// keys are deferred so an insert needs no parent row.
			tx, err := sqlDB.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := tx.Rollback(); err != nil {
					t.Errorf("rollback: %v", err)
				}
			}()
			if _, err := tx.ExecContext(ctx, `PRAGMA defer_foreign_keys = ON`); err != nil {
				t.Fatal(err)
			}
			args := make([]any, placeholders(stmt))
			for i := range args {
				args[i] = 9
			}
			rows, err := tx.QueryContext(ctx, stmt, args...)
			if err != nil {
				t.Fatalf("v1.0.0 statement refused on the new schema: %v\n%s", err, stmt)
			}
			defer func() {
				if err := rows.Close(); err != nil {
					t.Errorf("close rows: %v", err)
				}
			}()
			for rows.Next() {
			}
			if err := rows.Err(); err != nil {
				t.Fatalf("v1.0.0 statement failed on the new schema: %v\n%s", err, stmt)
			}
		})
	}

	// And the two writes a rolled-back binary does all day land where the
	// new one finds them: a pair it saves and an event it records are Hetzner's.
	for _, w := range []struct {
		name string
		args []any
	}{
		{"UpsertPairState", []any{"cax21", "fsn1", 1, "2026-12-03T10:00:00.000Z", nil, nil, "2026-12-03T10:00:00.000Z"}},
		{"InsertAvailabilityEvent", []any{8, "cax21", "fsn1", 1, "2026-12-03T10:00:00.000Z", 1}},
	} {
		if _, err := sqlDB.ExecContext(ctx, stmts[w.name], w.args...); err != nil {
			t.Fatalf("%s: %v", w.name, err)
		}
	}
	cells, err := NewAvailabilityStore(sqlDB).ListPairStates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[availability.Pair]bool{}
	for _, c := range cells {
		got[c.Pair] = true
	}
	if !got[availability.Pair{Provider: provider.Hetzner, ServerType: "cax21", Location: "fsn1"}] || !got[availability.Pair{Provider: provider.OVH, ServerType: "24sk10", Location: "gra"}] || len(got) != 2 {
		t.Fatalf("pairs after a v1.0.0 write: %v", got)
	}
	events, err := NewDispatchStore(sqlDB).ListUndispatchedAlertEvents(ctx, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	owners := map[int64]provider.ID{}
	for _, e := range events {
		owners[e.EventID] = e.Provider
	}
	if owners[7] != provider.OVH || owners[8] != provider.Hetzner {
		t.Fatalf("event owners %v", owners)
	}
}

// Every watch in production was created without a provider, and the deployed
// site keeps creating them that way.
func TestWatchWithoutProviderIsHetzner(t *testing.T) {
	sqlDB := openTest(t)
	ctx := context.Background()
	addDest(t, db.New(sqlDB), 1, "active")
	if _, err := sqlDB.ExecContext(ctx, v1Statements(t)["InsertWatch"], 1, "cax21", "fsn1"); err != nil {
		t.Fatal(err)
	}
	st := NewDispatchStore(sqlDB)
	if dests, err := st.MatchDestinations(ctx, provider.Hetzner, "cax21", "fsn1"); err != nil || len(dests) != 1 || dests[0].ID != 1 {
		t.Fatalf("hetzner match: %v, %v", dests, err)
	}
	if dests, err := st.MatchDestinations(ctx, provider.OVH, "cax21", "fsn1"); err != nil || len(dests) != 0 {
		t.Fatalf("ovh match: %v, %v", dests, err)
	}
}

func TestMatchDestinationsByProvider(t *testing.T) {
	sqlDB := openTest(t)
	ctx := context.Background()
	q := db.New(sqlDB)
	addDest(t, q, 1, "active", [2]string{"cax21", "fsn1"})
	addDest(t, q, 2, "active")
	addDest(t, q, 3, "active", [2]string{"cax21", "*"})
	if err := q.InsertWatch(ctx, db.InsertWatchParams{DestinationID: 2, Provider: "ovh", ServerType: "cax21", Location: "*"}); err != nil {
		t.Fatal(err)
	}
	st := NewDispatchStore(sqlDB)
	tests := []struct {
		provider provider.ID
		location string
		want     []int64
	}{
		{provider.Hetzner, "fsn1", []int64{1, 3}},
		{provider.Hetzner, "gra", []int64{3}},
		{provider.OVH, "fsn1", []int64{2}},
		{provider.OVH, "gra", []int64{2}},
	}
	for _, tt := range tests {
		dests, err := st.MatchDestinations(ctx, tt.provider, "cax21", tt.location)
		if err != nil {
			t.Fatal(err)
		}
		var got []int64
		for _, d := range dests {
			got = append(got, d.ID)
		}
		sort.Slice(got, func(i, j int) bool { return got[i] < got[j] })
		if len(got) != len(tt.want) {
			t.Fatalf("%s cax21@%s matched %v, want %v", tt.provider, tt.location, got, tt.want)
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Fatalf("%s cax21@%s matched %v, want %v", tt.provider, tt.location, got, tt.want)
			}
		}
	}
}

func TestPairStateRoundTrips(t *testing.T) {
	sqlDB := openTest(t)
	ctx := context.Background()
	st := NewAvailabilityStore(sqlDB)
	at := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	cell := availability.Cell{
		Pair:      availability.Pair{Provider: provider.OVH, ServerType: "24sk10", Location: "gra"},
		Available: true, ChangedAt: at, LastAvailableAt: at, LastSeenAt: at,
		Stock: provider.StockLow, LeadTime: "24H", PriceMonthly: "12.29",
	}
	if err := st.SaveChanges(ctx, nil, []availability.Cell{cell}, nil); err != nil {
		t.Fatal(err)
	}
	read := func() availability.Cell {
		t.Helper()
		cells, err := st.ListPairStates(ctx)
		if err != nil || len(cells) != 1 {
			t.Fatalf("%d cells, %v", len(cells), err)
		}
		return cells[0]
	}
	if got := read(); got != cell {
		t.Fatalf("read %+v, wrote %+v", got, cell)
	}
	// A later save of the same pair replaces stock, lead time and price.
	cell.Stock, cell.LeadTime, cell.PriceMonthly = provider.StockAvailable, "", "13.00"
	if err := st.SaveChanges(ctx, nil, []availability.Cell{cell}, nil); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != cell {
		t.Fatalf("after the second save read %+v, wrote %+v", got, cell)
	}
}

func TestTypeStatsByProvider(t *testing.T) {
	sqlDB := openTest(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	st := NewAvailabilityStore(sqlDB)
	var changes []availability.Change
	for i, p := range []provider.ID{provider.Hetzner, provider.OVH, provider.OVH} {
		changes = append(changes, availability.Change{
			EventID: int64(i + 1), Pair: availability.Pair{Provider: p, ServerType: "same", Location: "loc"},
			Available: true, At: t0.Add(time.Duration(i) * time.Minute),
		})
	}
	if err := st.SaveChanges(ctx, changes, nil, nil); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[provider.ID]int{provider.Hetzner: 1, provider.OVH: 2} {
		stats, err := NewStatsStore(sqlDB).TypeStats(ctx, p, "same", t0.Add(-time.Hour))
		if err != nil || len(stats) != 1 || stats[0].TimesOrderable != want {
			t.Fatalf("%s: %+v, %v; want %d restocks", p, stats, err, want)
		}
	}
}

func migrationFile(sql string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(sql)} }

func schemaVersion(t *testing.T, sqlDB *sql.DB) (version int, dirty, any bool) {
	t.Helper()
	err := sqlDB.QueryRow(`SELECT version, dirty FROM schema_migrations`).Scan(&version, &dirty)
	if err == sql.ErrNoRows {
		return 0, false, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return version, dirty, true
}

// A migration that fails must leave a database the previous release can
// still open: v1.0.0 refuses a version marked dirty.
func TestFailedMigrationLeavesCleanVersion(t *testing.T) {
	good := `CREATE TABLE a (id INTEGER);`
	bad := `CREATE TABLE b (id INTEGER); INSERT INTO nowhere VALUES (1);`
	tests := []struct {
		name        string
		files       fstest.MapFS
		wantVersion int
		wantAny     bool
	}{
		{"second file fails", fstest.MapFS{"m/1_a.up.sql": migrationFile(good), "m/2_b.up.sql": migrationFile(bad)}, 1, true},
		{"first file fails", fstest.MapFS{"m/1_b.up.sql": migrationFile(bad)}, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sqlDB, err := Open(context.Background(), filepath.Join(t.TempDir(), "t.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := sqlDB.Close(); err != nil {
					t.Errorf("close: %v", err)
				}
			})
			if err := migrateFrom(sqlDB, tt.files, "m"); err == nil {
				t.Fatal("a failing migration reported success")
			}
			version, dirty, any := schemaVersion(t, sqlDB)
			if dirty || any != tt.wantAny || version != tt.wantVersion {
				t.Fatalf("after the failure: version %d, dirty %v, recorded %v; want %d, clean, %v", version, dirty, any, tt.wantVersion, tt.wantAny)
			}
			if tables(t, sqlDB)["b"] {
				t.Fatal("the failed file left its table behind")
			}
			// With the file fixed, the next start finishes the job.
			fixed := fstest.MapFS{"m/1_a.up.sql": migrationFile(good), "m/2_b.up.sql": migrationFile(`CREATE TABLE b (id INTEGER);`)}
			if err := migrateFrom(sqlDB, fixed, "m"); err != nil {
				t.Fatalf("retry with the file fixed: %v", err)
			}
			if version, dirty, _ := schemaVersion(t, sqlDB); version != 2 || dirty || !tables(t, sqlDB)["b"] {
				t.Fatalf("after the retry: version %d, dirty %v", version, dirty)
			}
		})
	}
}

// A destination's watches keep the provider they were made for; one made
// without is Hetzner's.
func TestWatchProviderRoundTrips(t *testing.T) {
	sqlDB := openTest(t)
	ctx := context.Background()
	subs := NewSubStore(sqlDB)
	id, err := subs.CreateActive(ctx, "webhook", "https://example.com/h", "hash", "secret", []models.Watch{
		{ServerType: "cax21", Location: "fsn1"},
		{Provider: "ovh", ServerType: "24sk10", Location: "*"},
	})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := subs.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	want := []models.Watch{{Provider: "ovh", ServerType: "24sk10", Location: "*"}, {Provider: "hetzner", ServerType: "cax21", Location: "fsn1"}}
	if len(sub.Watches) != 2 || sub.Watches[0] != want[0] || sub.Watches[1] != want[1] {
		t.Fatalf("watches %+v, want %+v", sub.Watches, want)
	}
	st := NewDispatchStore(sqlDB)
	for p, pair := range map[provider.ID][2]string{provider.Hetzner: {"cax21", "fsn1"}, provider.OVH: {"24sk10", "gra"}} {
		if dests, err := st.MatchDestinations(ctx, p, pair[0], pair[1]); err != nil || len(dests) != 1 {
			t.Fatalf("%s %v matched %d destinations, %v", p, pair, len(dests), err)
		}
	}
	// Replacing them keeps each one's provider too.
	if err := subs.ReplaceWatches(ctx, id, []models.Watch{{Provider: "ovh", ServerType: "24sk10", Location: "gra"}}); err != nil {
		t.Fatal(err)
	}
	if sub, err = subs.Get(ctx, id); err != nil || len(sub.Watches) != 1 || sub.Watches[0].Provider != "ovh" {
		t.Fatalf("after replace: %+v, %v", sub.Watches, err)
	}
}

// A catalogue keeps what its prices mean; one saved before that had a place
// loads with none.
func TestCatalogKeepsPrices(t *testing.T) {
	sqlDB := openTest(t)
	ctx := context.Background()
	st := NewAvailabilityStore(sqlDB)
	want := availability.Catalog{
		Products: []provider.Product{{Name: "24sk10"}},
		Prices:   provider.Prices{Currency: "EUR", Note: "The price includes Irish VAT."},
	}
	if err := st.SaveCatalog(ctx, provider.OVH, want); err != nil {
		t.Fatal(err)
	}
	got, err := st.LoadCatalog(ctx, provider.OVH)
	if err != nil || got.Prices != want.Prices {
		t.Fatalf("read %+v, %v", got.Prices, err)
	}
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO provider_catalog (provider, body, updated_at) VALUES ('hetzner', '{"products":[],"locations":[]}', '2026-12-01T00:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	old, err := st.LoadCatalog(ctx, provider.Hetzner)
	if err != nil || old.Prices != (provider.Prices{}) {
		t.Fatalf("a catalogue without prices read %+v, %v", old.Prices, err)
	}
}
