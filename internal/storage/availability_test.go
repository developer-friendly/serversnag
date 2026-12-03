package storage

import (
	"context"
	"testing"
	"time"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/hcloud"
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
	if err := st.SaveChanges(ctx, []availability.Change{ch}, []availability.Cell{cell}); err != nil {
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
	if err := st.SaveChanges(ctx, nil, []availability.Cell{cell}); err != nil {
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
	if c, err := st.LoadCatalog(ctx); err != nil || len(c.Types) != 0 {
		t.Fatalf("empty store: %+v %v", c, err)
	}
	for _, city := range []string{"Falkenstein", "Falkenstein/Vogtland"} {
		want := availability.Catalog{
			Types:     []hcloud.ServerType{{Name: "cax21", Cores: 4, Architecture: "arm", Prices: []hcloud.Price{{Location: "fsn1", PriceMonthly: hcloud.PriceValue{Gross: "6.49"}}}}},
			Locations: []hcloud.Location{{Name: "fsn1", City: city, Country: "DE"}},
		}
		if err := st.SaveCatalog(ctx, want); err != nil {
			t.Fatal(err)
		}
		got, err := st.LoadCatalog(ctx)
		if err != nil || len(got.Types) != 1 || got.Types[0].Prices[0].PriceMonthly.Gross != "6.49" || got.Locations[0].City != city {
			t.Fatalf("round trip: %+v %v", got, err)
		}
	}
}
