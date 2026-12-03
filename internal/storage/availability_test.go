package storage

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/hcloud"
	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/provider"
)

func TestAvailabilityStoreRoundTrip(t *testing.T) {
	sqlDB := openTest(t)
	st := NewAvailabilityStore(sqlDB)
	ctx := context.Background()
	now := time.Date(2026, 11, 11, 10, 0, 0, 0, time.UTC)
	p := availability.Pair{Provider: provider.Hetzner, ServerType: "cax21", Location: "fsn1"}
	cell := availability.Cell{Pair: p, Available: true, ChangedAt: now, LastAvailableAt: now, LastSeenAt: now}
	ch := availability.Change{EventID: 77, Pair: p, Available: true, At: now, Alert: true}
	if err := st.SaveChanges(ctx, []availability.Change{ch}, []availability.Cell{cell}, nil); err != nil {
		t.Fatal(err)
	}
	cells, err := st.ListPairStates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(cells) != 1 || cells[0].Pair != p || !cells[0].Available || !cells[0].LastAvailableAt.Equal(now) || !cells[0].LastFellAt.IsZero() {
		t.Fatalf("cells %+v", cells)
	}
	var alert int
	if err := sqlDB.QueryRow(`SELECT alert FROM availability_events WHERE id = 77`).Scan(&alert); err != nil || alert != 1 {
		t.Fatalf("event alert flag %d, %v", alert, err)
	}
	cell.Available = false
	cell.LastFellAt = now.Add(time.Minute)
	if err := st.SaveChanges(ctx, nil, []availability.Cell{cell}, nil); err != nil {
		t.Fatal(err)
	}
	cells, err = st.ListPairStates(ctx)
	if err != nil || len(cells) != 1 || cells[0].Available || !cells[0].LastFellAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("upsert: %+v %v", cells, err)
	}
}

func TestCatalogRoundTrip(t *testing.T) {
	st := NewAvailabilityStore(openTest(t))
	ctx := context.Background()
	if c, err := st.LoadCatalog(ctx, provider.Hetzner); err != nil || len(c.Products) != 0 {
		t.Fatalf("empty store: %+v %v", c, err)
	}
	for _, city := range []string{"Falkenstein", "Falkenstein/Vogtland"} {
		want := availability.Catalog{
			Products:  []provider.Product{{Name: "cax21", Cores: 4, MemoryGB: 8, Architecture: "arm"}},
			Locations: []provider.Location{{Name: "fsn1", City: city, Country: "DE"}},
		}
		if err := st.SaveCatalog(ctx, provider.Hetzner, want); err != nil {
			t.Fatal(err)
		}
		got, err := st.LoadCatalog(ctx, provider.Hetzner)
		if err != nil || len(got.Products) != 1 || got.Products[0] != want.Products[0] || got.Locations[0] != want.Locations[0] {
			t.Fatalf("round trip: %+v %v", got, err)
		}
	}
	// Each provider has its own.
	theirs := availability.Catalog{Products: []provider.Product{{Name: "24sk10"}}}
	if err := st.SaveCatalog(ctx, provider.OVH, theirs); err != nil {
		t.Fatal(err)
	}
	a, errA := st.LoadCatalog(ctx, provider.Hetzner)
	b, errB := st.LoadCatalog(ctx, provider.OVH)
	if errA != nil || errB != nil || a.Products[0].Name != "cax21" || b.Products[0].Name != "24sk10" {
		t.Fatalf("hetzner %+v (%v), ovh %+v (%v)", a, errA, b, errB)
	}
}

// legacyCatalogBody is the row v1.0.0 saved: Hetzner's own lists as one JSON body.
func legacyCatalogBody(t *testing.T) string {
	t.Helper()
	var st struct {
		ServerTypes []hcloud.ServerType `json:"server_types"`
	}
	var loc struct {
		Locations []hcloud.Location `json:"locations"`
	}
	for path, into := range map[string]any{"../hcloud/testdata/server_types.json": &st, "../hcloud/testdata/locations.json": &loc} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, into); err != nil {
			t.Fatal(err)
		}
	}
	body, err := json.Marshal(struct {
		Types     []hcloud.ServerType `json:"types"`
		Locations []hcloud.Location   `json:"locations"`
	}{st.ServerTypes, loc.Locations})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// The first start after the upgrade from v1.0.0: the catalogue is in the old
// table and no pair has a price. The board and replayed alerts need both
// before Hetzner answers, and on every restart after that.
func TestLegacyCatalogBridgesOnce(t *testing.T) {
	sqlDB := openTest(t)
	ctx := context.Background()
	st := NewAvailabilityStore(sqlDB)

	// Nothing to bridge on a fresh install.
	if err := st.BridgeLegacyCatalog(ctx); err != nil {
		t.Fatalf("fresh install: %v", err)
	}
	if c, err := st.LoadCatalog(ctx, provider.Hetzner); err != nil || len(c.Products) != 0 {
		t.Fatalf("fresh install: %+v %v", c, err)
	}

	// What v1.0.0 left: its catalogue row, and pairs saved by its own
	// statement. cpx11 in fsn1 is a pair Hetzner has since started to withdraw.
	stmts := v1Statements(t)
	if _, err := sqlDB.ExecContext(ctx, stmts["SaveCatalog"], legacyCatalogBody(t), "2026-12-01T10:00:00.000Z"); err != nil {
		t.Fatal(err)
	}
	for _, p := range [][2]string{{"cax21", "fsn1"}, {"cpx11", "fsn1"}, {"gone", "fsn1"}} {
		if _, err := sqlDB.ExecContext(ctx, stmts["UpsertPairState"], p[0], p[1], 1, "2026-12-01T10:00:00.000Z", nil, nil, "2026-12-01T10:00:00.000Z"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO pair_state (provider, server_type, location, available, changed_at, last_seen_at) VALUES ('ovh', 'cax31', 'fsn1', 1, '2026-12-01T10:00:00.000Z', '2026-12-01T10:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}

	if err := st.BridgeLegacyCatalog(ctx); err != nil {
		t.Fatal(err)
	}
	cat, err := st.LoadCatalog(ctx, provider.Hetzner)
	if err != nil || len(cat.Products) != 26 || len(cat.Locations) == 0 || cat.Locations[0].City != "Falkenstein" {
		t.Fatalf("bridged catalogue: %d products, locations %+v, %v", len(cat.Products), cat.Locations, err)
	}
	prices := func() map[availability.Pair]string {
		t.Helper()
		cells, err := st.ListPairStates(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := map[availability.Pair]string{}
		for _, c := range cells {
			out[c.Pair] = c.PriceMonthly
		}
		return out
	}
	want := map[availability.Pair]string{
		{Provider: provider.Hetzner, ServerType: "cax21", Location: "fsn1"}: "10.4900000000000000",
		{Provider: provider.Hetzner, ServerType: "cpx11", Location: "fsn1"}: "5.4900000000000000",
		{Provider: provider.Hetzner, ServerType: "gone", Location: "fsn1"}:  "", // not in the catalogue: no price to give
		{Provider: provider.OVH, ServerType: "cax31", Location: "fsn1"}:     "", // another provider's pair is not Hetzner's to price
	}
	got := prices()
	for p, price := range want {
		if got[p] != price {
			t.Errorf("%v: price %q after the bridge, want %q", p, got[p], price)
		}
	}

	// The prices are in the store, not only in memory: a tracker started on
	// it has them before any poll, and so has the one after it.
	for range 2 {
		tr := availability.NewTracker(st, logger.NopPtr(), provider.Hetzner)
		if err := tr.Load(ctx); err != nil {
			t.Fatal(err)
		}
		snap := tr.Snapshot(provider.Hetzner)
		if len(snap.Types) != 26 || len(snap.Cells) != 3 || snap.Cells[0].ServerType != "cax21" || snap.Cells[0].PriceMonthly != "10.4900000000000000" {
			t.Fatalf("tracker on the bridged store: %d types, cells %+v", len(snap.Types), snap.Cells)
		}
	}

	// Once is once: the old row is never read again, whatever it holds, and
	// prices saved since are not overwritten.
	if _, err := sqlDB.ExecContext(ctx, `UPDATE catalog SET body = 'not json'`); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDB.ExecContext(ctx, `UPDATE pair_state SET price_monthly = '11.00' WHERE server_type = 'cax21'`); err != nil {
		t.Fatal(err)
	}
	if err := st.BridgeLegacyCatalog(ctx); err != nil {
		t.Fatalf("second bridge: %v", err)
	}
	if got := prices()[availability.Pair{Provider: provider.Hetzner, ServerType: "cax21", Location: "fsn1"}]; got != "11.00" {
		t.Fatalf("a second bridge changed a price to %q", got)
	}
	// v1.0.0 still finds its own row after a rollback.
	var n int
	if err := sqlDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM catalog`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("legacy catalog rows: %d, %v", n, err)
	}
}
