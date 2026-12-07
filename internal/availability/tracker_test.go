package availability

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/developer-friendly/serversnag/internal/hcloud"
	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/provider"
	"github.com/developer-friendly/serversnag/internal/provider/hetzner"
)

type fakeStore struct {
	cells    []Cell
	saved    []Change
	upserts  []Cell
	history  []Record
	catalog  map[provider.ID]Catalog
	catalogs int
}

func (f *fakeStore) ListPairStates(context.Context) ([]Cell, error) { return f.cells, nil }
func (f *fakeStore) LoadCatalog(_ context.Context, id provider.ID) (Catalog, error) {
	return f.catalog[id], nil
}
func (f *fakeStore) SaveCatalog(_ context.Context, id provider.ID, c Catalog) error {
	if f.catalog == nil {
		f.catalog = map[provider.ID]Catalog{}
	}
	f.catalog[id] = c
	f.catalogs++
	return nil
}
func (f *fakeStore) SaveChanges(_ context.Context, ch []Change, cells []Cell, history []Record) error {
	f.saved = append(f.saved, ch...)
	f.upserts = append(f.upserts, cells...)
	f.history = append(f.history, history...)
	return nil
}

var t0 = time.Date(2026, 11, 11, 10, 0, 0, 0, time.UTC)

type obs map[Pair]bool

// seen builds what one poll observed from pair→available. The provider of
// the keys is ignored: Apply is told whose observation it is.
func seen(o obs) provider.Observation {
	var out provider.Observation
	products := map[string]bool{}
	for p, avail := range o {
		if !products[p.ServerType] {
			products[p.ServerType] = true
			out.Products = append(out.Products, provider.Product{Name: p.ServerType})
		}
		stock := provider.StockUnavailable
		if avail {
			stock = provider.StockAvailable
		}
		out.Offers = append(out.Offers, provider.Offer{Product: p.ServerType, Location: p.Location, Available: avail, Stock: stock})
	}
	sort.Slice(out.Products, func(i, j int) bool { return out.Products[i].Name < out.Products[j].Name })
	return out
}

func newLoaded(t *testing.T, stored ...Cell) (*Tracker, *fakeStore) {
	t.Helper()
	return newLoadedFor(t, []provider.ID{provider.Hetzner}, stored...)
}

func newLoadedFor(t *testing.T, ids []provider.ID, stored ...Cell) (*Tracker, *fakeStore) {
	t.Helper()
	fs := &fakeStore{cells: stored}
	tr := NewTracker(fs, logger.NopPtr(), ids...)
	if err := tr.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	return tr, fs
}

var cax21fsn1 = Pair{Provider: provider.Hetzner, ServerType: "cax21", Location: "fsn1"}

func TestApplyRisingEdgeAlerts(t *testing.T) {
	tr, _ := newLoaded(t, Cell{Pair: cax21fsn1, Available: false, ChangedAt: t0.Add(-time.Hour)})
	ch := tr.Apply(context.Background(), provider.Hetzner, seen(obs{cax21fsn1: true}), t0)
	if len(ch) != 1 || !ch[0].Alert || !ch[0].Available || ch[0].EventID == 0 {
		t.Fatalf("changes %+v", ch)
	}
}

func TestApplyDebounce(t *testing.T) {
	tr, _ := newLoaded(t, Cell{Pair: cax21fsn1, Available: true, ChangedAt: t0.Add(-time.Hour)})
	ctx := context.Background()
	if ch := tr.Apply(ctx, provider.Hetzner, seen(obs{cax21fsn1: false}), t0); len(ch) != 1 || ch[0].Alert {
		t.Fatalf("fall: %+v", ch)
	}
	if ch := tr.Apply(ctx, provider.Hetzner, seen(obs{cax21fsn1: true}), t0.Add(59*time.Second)); len(ch) != 1 || ch[0].Alert {
		t.Fatalf("back after 59s must not alert: %+v", ch)
	}
	fall2 := t0.Add(2 * time.Minute)
	if ch := tr.Apply(ctx, provider.Hetzner, seen(obs{cax21fsn1: false}), fall2); len(ch) != 1 {
		t.Fatalf("second fall: %+v", ch)
	}
	if ch := tr.Apply(ctx, provider.Hetzner, seen(obs{cax21fsn1: true}), fall2.Add(60*time.Second)); len(ch) != 1 || !ch[0].Alert {
		t.Fatalf("back after 60s must alert: %+v", ch)
	}
}

func TestApplyFirstSeenPairIsBaseline(t *testing.T) {
	tr, _ := newLoaded(t, Cell{Pair: Pair{Provider: provider.Hetzner, ServerType: "cx23", Location: "fsn1"}, Available: false, ChangedAt: t0})
	ch := tr.Apply(context.Background(), provider.Hetzner, seen(obs{Pair{Provider: provider.Hetzner, ServerType: "cx23", Location: "fsn1"}: false, cax21fsn1: true}), t0)
	if len(ch) != 0 {
		t.Fatalf("first-seen pair must not change or alert: %+v", ch)
	}
}

func TestLoadEmptyStoreIsBaseline(t *testing.T) {
	tr, _ := newLoaded(t)
	ch := tr.Apply(context.Background(), provider.Hetzner, seen(obs{cax21fsn1: true, {Provider: provider.Hetzner, ServerType: "cx23", Location: "nbg1"}: true}), t0)
	if len(ch) != 0 {
		t.Fatalf("fresh install must not alert: %+v", ch)
	}
	if got := len(tr.Snapshot(provider.Hetzner).Cells); got != 2 {
		t.Fatalf("snapshot cells %d", got)
	}
}

func TestApplyMissingPairKeepsState(t *testing.T) {
	other := Pair{Provider: provider.Hetzner, ServerType: "cx23", Location: "fsn1"}
	t.Run("stored unavailable comes back unavailable", func(t *testing.T) {
		tr, _ := newLoaded(t, Cell{Pair: cax21fsn1, Available: false, ChangedAt: t0}, Cell{Pair: other, Available: false, ChangedAt: t0})
		ctx := context.Background()
		if ch := tr.Apply(ctx, provider.Hetzner, seen(obs{other: false}), t0.Add(2*time.Second)); len(ch) != 0 {
			t.Fatalf("absence is not a change: %+v", ch)
		}
		if ch := tr.Apply(ctx, provider.Hetzner, seen(obs{other: false, cax21fsn1: false}), t0.Add(4*time.Second)); len(ch) != 0 {
			t.Fatalf("return unchanged: %+v", ch)
		}
	})
	t.Run("stored available comes back available", func(t *testing.T) {
		tr, _ := newLoaded(t, Cell{Pair: cax21fsn1, Available: true, ChangedAt: t0}, Cell{Pair: other, Available: false, ChangedAt: t0})
		ctx := context.Background()
		if ch := tr.Apply(ctx, provider.Hetzner, seen(obs{other: false}), t0.Add(2*time.Second)); len(ch) != 0 {
			t.Fatalf("absence is not a change: %+v", ch)
		}
		if ch := tr.Apply(ctx, provider.Hetzner, seen(obs{other: false, cax21fsn1: true}), t0.Add(4*time.Second)); len(ch) != 0 {
			t.Fatalf("no edge, no alert: %+v", ch)
		}
		if c := cellOf(tr.Snapshot(provider.Hetzner), cax21fsn1); c == nil || !c.Available {
			t.Fatalf("missing pair must keep its state: %+v", c)
		}
	})
}

func TestApplyDeprecatedExcluded(t *testing.T) {
	tr, _ := newLoaded(t, Cell{Pair: cax21fsn1, Available: false, ChangedAt: t0}, Cell{Pair: Pair{Provider: provider.Hetzner, ServerType: "cpx11", Location: "fsn1"}, Available: false, ChangedAt: t0})
	ts := []hcloud.ServerType{
		{Name: "cax21", Locations: []hcloud.TypeLocation{{Name: "fsn1", Available: true, Deprecation: &hcloud.Deprecation{Announced: "x"}}}},
		{Name: "cpx11", Deprecation: &hcloud.Deprecation{Announced: "x"}, Locations: []hcloud.TypeLocation{{Name: "fsn1", Available: true}}},
	}
	if ch := tr.Apply(context.Background(), provider.Hetzner, hetzner.FromWire(ts, nil), t0); len(ch) != 0 {
		t.Fatalf("deprecated pairs must not change: %+v", ch)
	}
	for _, c := range tr.Snapshot(provider.Hetzner).Cells {
		if c.ServerType == "cax21" || c.ServerType == "cpx11" {
			t.Fatalf("deprecated pair in snapshot: %+v", c)
		}
	}
}

func manyPairs(n int, avail bool) obs {
	o := obs{}
	for i := 0; i < n; i++ {
		o[Pair{Provider: provider.Hetzner, ServerType: "type" + string(rune('a'+i)), Location: "fsn1"}] = avail
	}
	return o
}

func storedFrom(o obs, avail bool) []Cell {
	var cs []Cell
	for p := range o {
		cs = append(cs, Cell{Pair: p, Available: avail, ChangedAt: t0.Add(-time.Hour)})
	}
	return cs
}

func TestApplyMassFlipNeedsConfirmation(t *testing.T) {
	ctx := context.Background()
	t.Run("eleven wait one poll", func(t *testing.T) {
		o := manyPairs(11, true)
		tr, _ := newLoaded(t, storedFrom(o, false)...)
		if ch := tr.Apply(ctx, provider.Hetzner, seen(o), t0); len(ch) != 0 {
			t.Fatalf("held flip returned %d changes", len(ch))
		}
		ch := tr.Apply(ctx, provider.Hetzner, seen(o), t0.Add(2*time.Second))
		if len(ch) != 11 {
			t.Fatalf("confirmed flip returned %d changes", len(ch))
		}
		for _, c := range ch {
			if !c.Alert {
				t.Fatalf("confirmed rising change must alert: %+v", c)
			}
		}
	})
	t.Run("reverted flip never returns", func(t *testing.T) {
		o := manyPairs(11, true)
		tr, _ := newLoaded(t, storedFrom(o, false)...)
		tr.Apply(ctx, provider.Hetzner, seen(o), t0)
		if ch := tr.Apply(ctx, provider.Hetzner, seen(manyPairs(11, false)), t0.Add(2*time.Second)); len(ch) != 0 {
			t.Fatalf("reverted flip returned %+v", ch)
		}
		if ch := tr.Apply(ctx, provider.Hetzner, seen(manyPairs(11, false)), t0.Add(4*time.Second)); len(ch) != 0 {
			t.Fatalf("nothing should ever return: %+v", ch)
		}
	})
	t.Run("ten return immediately", func(t *testing.T) {
		o := manyPairs(10, true)
		tr, _ := newLoaded(t, storedFrom(o, false)...)
		if ch := tr.Apply(ctx, provider.Hetzner, seen(o), t0); len(ch) != 10 {
			t.Fatalf("got %d changes, want 10", len(ch))
		}
	})
}

func TestApplyStalePairExpires(t *testing.T) {
	tr, _ := newLoaded(t, Cell{Pair: cax21fsn1, Available: false, ChangedAt: t0.Add(-time.Hour)}, Cell{Pair: Pair{Provider: provider.Hetzner, ServerType: "cx23", Location: "fsn1"}, Available: false, ChangedAt: t0})
	ctx := context.Background()
	only := obs{{Provider: provider.Hetzner, ServerType: "cx23", Location: "fsn1"}: false}
	tr.Apply(ctx, provider.Hetzner, seen(only), t0)
	if ch := tr.Apply(ctx, provider.Hetzner, seen(only), t0.Add(61*time.Minute)); len(ch) != 0 {
		t.Fatalf("expiry is not a change: %+v", ch)
	}
	if c := cellOf(tr.Snapshot(provider.Hetzner), cax21fsn1); c != nil {
		t.Fatalf("stale pair still in snapshot: %+v", c)
	}
	if ch := tr.Apply(ctx, provider.Hetzner, seen(obs{{Provider: provider.Hetzner, ServerType: "cx23", Location: "fsn1"}: false, cax21fsn1: true}), t0.Add(62*time.Minute)); len(ch) != 0 {
		t.Fatalf("reappearing stale pair is a baseline: %+v", ch)
	}
}

func TestApplyFallingEdgeSetsLastFell(t *testing.T) {
	tr, _ := newLoaded(t, Cell{Pair: cax21fsn1, Available: true, ChangedAt: t0.Add(-time.Hour)})
	tr.Apply(context.Background(), provider.Hetzner, seen(obs{cax21fsn1: false}), t0)
	c := cellOf(tr.Snapshot(provider.Hetzner), cax21fsn1)
	if c == nil || c.Available || !c.LastFellAt.Equal(t0) || !c.LastAvailableAt.Equal(t0) {
		t.Fatalf("cell after fall: %+v", c)
	}
}

func TestSnapshotLastAvailable(t *testing.T) {
	tr, _ := newLoaded(t, Cell{Pair: cax21fsn1, Available: false, ChangedAt: t0.Add(-time.Hour)})
	tr.Apply(context.Background(), provider.Hetzner, seen(obs{cax21fsn1: true}), t0)
	s := tr.Snapshot(provider.Hetzner)
	c := cellOf(s, cax21fsn1)
	if c == nil || !c.Available || !c.LastAvailableAt.Equal(t0) || !s.CheckedAt.Equal(t0) {
		t.Fatalf("snapshot %+v cell %+v", s.CheckedAt, c)
	}
}

func TestApplyPersists(t *testing.T) {
	tr, fs := newLoaded(t, Cell{Pair: cax21fsn1, Available: false, ChangedAt: t0.Add(-time.Hour)})
	ch := tr.Apply(context.Background(), provider.Hetzner, seen(obs{cax21fsn1: true}), t0)
	if len(fs.saved) != 1 || fs.saved[0].EventID != ch[0].EventID {
		t.Fatalf("saved %+v", fs.saved)
	}
	if len(fs.upserts) != 1 || !fs.upserts[0].Available {
		t.Fatalf("upserts %+v", fs.upserts)
	}
}

func TestApplyAlertEventsPersistedWithFlag(t *testing.T) {
	tr, fs := newLoaded(t, Cell{Pair: cax21fsn1, Available: true, ChangedAt: t0.Add(-time.Hour)})
	ctx := context.Background()
	tr.Apply(ctx, provider.Hetzner, seen(obs{cax21fsn1: false}), t0)
	tr.Apply(ctx, provider.Hetzner, seen(obs{cax21fsn1: true}), t0.Add(2*time.Minute))
	if len(fs.saved) != 2 || fs.saved[0].Alert || !fs.saved[1].Alert {
		t.Fatalf("saved %+v", fs.saved)
	}
}

func cellOf(s Snapshot, p Pair) *Cell {
	for i := range s.Cells {
		if s.Cells[i].Pair == p {
			return &s.Cells[i]
		}
	}
	return nil
}

// After a restart the board, the type pages and replayed alerts need the
// server types and locations before the provider answers again.
func TestLoadRestoresCatalog(t *testing.T) {
	st := &fakeStore{catalog: map[provider.ID]Catalog{provider.Hetzner: {
		Products:  []provider.Product{{Name: "cax21", Cores: 4, Architecture: "arm"}},
		Locations: []provider.Location{{Name: "fsn1", City: "Falkenstein"}},
	}}}
	tr := NewTracker(st, logger.NopPtr(), provider.Hetzner)
	if err := tr.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := tr.Snapshot(provider.Hetzner)
	if len(s.Types) != 1 || s.Types[0].Cores != 4 || len(s.Locations) != 1 || s.Locations[0].City != "Falkenstein" {
		t.Fatalf("snapshot after load: types %+v locations %+v", s.Types, s.Locations)
	}
	if !s.CheckedAt.IsZero() {
		t.Fatal("a restored catalog is not a check")
	}
	// What was loaded is what is saved: the first poll that sees the same
	// catalogue does not write it again.
	tr.Apply(context.Background(), provider.Hetzner, provider.Observation{Products: s.Types, Locations: s.Locations}, t0)
	if st.catalogs != 0 {
		t.Fatalf("an unchanged catalogue was saved %d times after a restart", st.catalogs)
	}
}

func TestCatalogSavedOnlyWhenChanged(t *testing.T) {
	st := &fakeStore{}
	tr := NewTracker(st, logger.NopPtr(), provider.Hetzner)
	ctx := context.Background()
	resp := seen(obs{cax21fsn1: false})
	tr.Apply(ctx, provider.Hetzner, resp, t0)
	tr.Apply(ctx, provider.Hetzner, resp, t0.Add(2*time.Second))
	// A pair selling out or coming back is not a change of what is sold.
	tr.Apply(ctx, provider.Hetzner, seen(obs{cax21fsn1: true}), t0.Add(3*time.Second))
	if st.catalogs != 1 {
		t.Fatalf("saved %d times for one unchanged catalog", st.catalogs)
	}
	resp.Locations = []provider.Location{{Name: "fsn1", City: "Falkenstein"}}
	tr.Apply(ctx, provider.Hetzner, resp, t0.Add(4*time.Second))
	if st.catalogs != 2 || len(st.catalog[provider.Hetzner].Locations) != 1 {
		t.Fatalf("saved %d times, locations %+v", st.catalogs, st.catalog[provider.Hetzner].Locations)
	}
}

func TestFreshFor(t *testing.T) {
	for _, tt := range []struct{ interval, want time.Duration }{
		{2 * time.Second, 90 * time.Second},
		{60 * time.Second, 180 * time.Second},
	} {
		if got := freshFor(tt.interval); got != tt.want {
			t.Errorf("freshFor(%v) = %v, want %v", tt.interval, got, tt.want)
		}
	}
}

func TestSnapshotStale(t *testing.T) {
	for _, tt := range []struct {
		name     string
		interval time.Duration // 0: never vouched for
		now      time.Duration // after t0
		want     bool
	}{
		{"never vouched", 0, time.Hour, false},
		{"inside the window", 2 * time.Second, 90 * time.Second, false},
		{"past the window", 2 * time.Second, 91 * time.Second, true},
		{"OVH inside", 60 * time.Second, 180 * time.Second, false},
		{"OVH past", 60 * time.Second, 181 * time.Second, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tr, _ := newLoaded(t)
			tr.Apply(context.Background(), provider.Hetzner, seen(obs{cax21fsn1: true}), t0)
			if tt.interval > 0 {
				tr.vouch(provider.Hetzner, tt.interval, t0)
			}
			if got := tr.Snapshot(provider.Hetzner).Stale(t0.Add(tt.now)); got != tt.want {
				t.Fatalf("stale = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSnapshotStaleIsPerProvider(t *testing.T) {
	tr, _ := newLoadedFor(t, []provider.ID{provider.Hetzner, provider.OVH})
	tr.vouch(provider.Hetzner, 2*time.Second, t0)
	tr.vouch(provider.OVH, 60*time.Second, t0.Add(60*time.Second))
	now := t0.Add(91 * time.Second)
	if !tr.Snapshot(provider.Hetzner).Stale(now) {
		t.Fatal("Hetzner unanswered for 91s must read stale")
	}
	if tr.Snapshot(provider.OVH).Stale(now) {
		t.Fatal("OVH answered 31s ago: another provider's outage must not mark it stale")
	}
}
