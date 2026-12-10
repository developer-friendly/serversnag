package availability

import (
	"context"
	"testing"
	"time"

	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/provider"
)

// other is a second provider next to Hetzner.
const other provider.ID = "other"

var both = []provider.ID{provider.Hetzner, other}

func otherPair(typ, loc string) Pair { return Pair{Provider: other, ServerType: typ, Location: loc} }

func offer(typ, loc string, stock provider.Stock) provider.Observation {
	return provider.Observation{
		Products: []provider.Product{{Name: typ}},
		Offers: []provider.Offer{{
			Product: typ, Location: loc, Stock: stock,
			Available: stock == provider.StockAvailable || stock == provider.StockLow,
		}},
	}
}

// A slow or noisy provider must never cost another its board.
func TestProvidersDoNotShareState(t *testing.T) {
	ctx := context.Background()
	flip := manyPairs(11, true)
	tr, _ := newLoadedFor(t, both, storedFrom(flip, false)...)

	a := seen(flip)
	a.Locations = []provider.Location{{Name: "fsn1", City: "Falkenstein"}}
	if ch := tr.Apply(ctx, provider.Hetzner, a, t0); len(ch) != 0 {
		t.Fatalf("an 11-pair flip must be held, got %d changes", len(ch))
	}

	b := offer("plan1", "gra", provider.StockAvailable)
	b.Locations = []provider.Location{{Name: "gra", City: "Gravelines"}}
	if ch := tr.Apply(ctx, other, b, t0.Add(time.Second)); len(ch) != 0 {
		t.Fatalf("a first sight is a baseline: %+v", ch)
	}

	sa, sb := tr.Snapshot(provider.Hetzner), tr.Snapshot(other)
	if !sa.CheckedAt.Equal(t0) || len(sa.Types) != 11 || len(sa.Cells) != 11 || len(sa.Locations) != 1 || sa.Locations[0].Name != "fsn1" {
		t.Fatalf("hetzner after the other polled: checked %v, %d types, %d cells, locations %+v", sa.CheckedAt, len(sa.Types), len(sa.Cells), sa.Locations)
	}
	if !sb.CheckedAt.Equal(t0.Add(time.Second)) || len(sb.Types) != 1 || len(sb.Cells) != 1 || sb.Cells[0].Pair != otherPair("plan1", "gra") || sb.Locations[0].Name != "gra" {
		t.Fatalf("the other provider's snapshot: %+v", sb)
	}

	// The flip held before the other provider polled still confirms.
	ch := tr.Apply(ctx, provider.Hetzner, a, t0.Add(2*time.Second))
	if len(ch) != 11 {
		t.Fatalf("the held flip confirmed %d of 11 pairs after another provider polled in between", len(ch))
	}
}

// One provider's poll must not expire pairs of a provider that has not
// polled yet since the restart.
func TestStaleSweepIsPerProvider(t *testing.T) {
	ctx := context.Background()
	tr, _ := newLoadedFor(t, both, Cell{Pair: cax21fsn1, Available: false, ChangedAt: t0.Add(-time.Hour)})
	b := offer("plan1", "gra", provider.StockAvailable)
	tr.Apply(ctx, other, b, t0)
	tr.Apply(ctx, other, b, t0.Add(61*time.Minute))
	if c := cellOf(tr.Snapshot(provider.Hetzner), cax21fsn1); c == nil {
		t.Fatal("another provider's poll expired a pair it does not own")
	}
	// Hetzner answers at last: the pair it had saved as sold out is back, and that alerts.
	ch := tr.Apply(ctx, provider.Hetzner, seen(obs{cax21fsn1: true}), t0.Add(62*time.Minute))
	if len(ch) != 1 || !ch[0].Alert {
		t.Fatalf("restock after a long first poll: %+v", ch)
	}
	// And Hetzner's own sweep leaves the other provider alone.
	tr.Apply(ctx, provider.Hetzner, seen(obs{cax21fsn1: true}), t0.Add(3*time.Hour))
	if got := len(tr.Snapshot(other).Cells); got != 1 {
		t.Fatalf("hetzner's poll left the other provider %d cells, want 1", got)
	}
}

// Two providers must not both hold one (type, location): the store keys a
// pair by those two alone. The one whose row is stored keeps it.
func TestCollisionRefused(t *testing.T) {
	ctx := context.Background()
	same := Pair{Provider: provider.Hetzner, ServerType: "same", Location: "loc"}
	theirs := otherPair("same", "loc")
	stored := Cell{Pair: theirs, Available: false, ChangedAt: t0.Add(-time.Hour)}
	claim := offer("same", "loc", provider.StockAvailable)

	refused := func(t *testing.T, tr *Tracker, fs *fakeStore, at time.Time) {
		t.Helper()
		if ch := tr.Apply(ctx, provider.Hetzner, claim, at); len(ch) != 0 {
			t.Fatalf("a refused pair changed: %+v", ch)
		}
		if c := cellOf(tr.Snapshot(provider.Hetzner), same); c != nil {
			t.Fatalf("hetzner took a pair another provider's row holds: %+v", c)
		}
		for _, c := range fs.upserts {
			if c.Pair == same {
				t.Fatalf("the refused pair was saved: %+v", c)
			}
		}
	}

	t.Run("the stored owner keeps it whoever polls first", func(t *testing.T) {
		tr, fs := newLoadedFor(t, both, stored)
		refused(t, tr, fs, t0)
		if ch := tr.Apply(ctx, other, claim, t0.Add(time.Second)); len(ch) != 1 || ch[0].Pair != theirs || !ch[0].Alert {
			t.Fatalf("the owner's restock: %+v", ch)
		}
	})
	t.Run("after the owner's cell went stale", func(t *testing.T) {
		tr, fs := newLoadedFor(t, both, stored)
		elsewhere := offer("plan1", "gra", provider.StockAvailable)
		tr.Apply(ctx, other, elsewhere, t0)
		tr.Apply(ctx, other, elsewhere, t0.Add(61*time.Minute))
		if c := cellOf(tr.Snapshot(other), theirs); c != nil {
			t.Fatalf("the owner's unseen pair should have expired: %+v", c)
		}
		refused(t, tr, fs, t0.Add(62*time.Minute))
	})
	t.Run("when the owner is not enabled here", func(t *testing.T) {
		tr, fs := newLoadedFor(t, []provider.ID{provider.Hetzner}, stored)
		refused(t, tr, fs, t0)
	})
	t.Run("with nothing stored, the first to offer it", func(t *testing.T) {
		tr, fs := newLoadedFor(t, both)
		tr.Apply(ctx, other, claim, t0)
		refused(t, tr, fs, t0.Add(time.Second))
		if c := cellOf(tr.Snapshot(other), theirs); c == nil || !c.Available {
			t.Fatalf("the first provider's pair: %+v", c)
		}
	})
}

func TestCellsOfUnregisteredProviderNotLoaded(t *testing.T) {
	tr, _ := newLoadedFor(t, []provider.ID{provider.Hetzner},
		Cell{Pair: cax21fsn1, Available: true, ChangedAt: t0},
		Cell{Pair: otherPair("plan1", "gra"), Available: true, ChangedAt: t0})
	if got := tr.Snapshot(provider.Hetzner).Cells; len(got) != 1 || got[0].Pair != cax21fsn1 {
		t.Fatalf("hetzner cells %+v", got)
	}
	if got := tr.Snapshot(other); len(got.Cells) != 0 || len(got.Types) != 0 {
		t.Fatalf("a provider that is not enabled has a board: %+v", got)
	}
}

// "The provider did not say" is not "sold out".
func TestUnknownKeepsState(t *testing.T) {
	ctx := context.Background()
	for _, was := range []bool{true, false} {
		tr, _ := newLoaded(t, Cell{Pair: cax21fsn1, Available: was, ChangedAt: t0.Add(-time.Hour)})
		if ch := tr.Apply(ctx, provider.Hetzner, offer("cax21", "fsn1", provider.StockUnknown), t0); len(ch) != 0 {
			t.Fatalf("available=%v then unknown changed: %+v", was, ch)
		}
		c := cellOf(tr.Snapshot(provider.Hetzner), cax21fsn1)
		if c == nil || c.Available != was || c.Stock != provider.StockUnknown {
			t.Fatalf("available=%v then unknown: %+v", was, c)
		}
	}
}

// A pair that sells out while the provider reports nothing must not stay
// "available" for ever, or its next real restock would alert nobody.
func TestUnknownTooLongFalls(t *testing.T) {
	ctx := context.Background()
	tr, _ := newLoaded(t, Cell{Pair: cax21fsn1, Available: true, ChangedAt: t0.Add(-time.Hour), LastAvailableAt: t0.Add(-time.Minute)})
	unknown := offer("cax21", "fsn1", provider.StockUnknown)
	for _, after := range []time.Duration{0, 30 * time.Minute, 60 * time.Minute} {
		if ch := tr.Apply(ctx, provider.Hetzner, unknown, t0.Add(after)); len(ch) != 0 {
			t.Fatalf("unknown for %v changed: %+v", after, ch)
		}
	}
	ch := tr.Apply(ctx, provider.Hetzner, unknown, t0.Add(61*time.Minute))
	if len(ch) != 1 || ch[0].Available || ch[0].Alert {
		t.Fatalf("unknown for over an hour must fall without alerting: %+v", ch)
	}
	c := cellOf(tr.Snapshot(provider.Hetzner), cax21fsn1)
	if c == nil || c.Available || !c.LastAvailableAt.Equal(t0.Add(-time.Minute)) {
		t.Fatalf("after the fall: %+v (last available must stay the last time it was known)", c)
	}
	ch = tr.Apply(ctx, provider.Hetzner, offer("cax21", "fsn1", provider.StockAvailable), t0.Add(62*time.Minute))
	if len(ch) != 1 || !ch[0].Available || !ch[0].Alert {
		t.Fatalf("the restock after it must alert: %+v", ch)
	}
}

// A known answer in between starts the hour again.
func TestUnknownClockRestartsOnKnown(t *testing.T) {
	ctx := context.Background()
	tr, _ := newLoaded(t, Cell{Pair: cax21fsn1, Available: true, ChangedAt: t0.Add(-time.Hour)})
	unknown, known := offer("cax21", "fsn1", provider.StockUnknown), offer("cax21", "fsn1", provider.StockAvailable)
	tr.Apply(ctx, provider.Hetzner, unknown, t0)
	tr.Apply(ctx, provider.Hetzner, known, t0.Add(40*time.Minute))
	tr.Apply(ctx, provider.Hetzner, unknown, t0.Add(41*time.Minute))
	if ch := tr.Apply(ctx, provider.Hetzner, unknown, t0.Add(100*time.Minute)); len(ch) != 0 {
		t.Fatalf("59 minutes of unknown since the last known answer fell: %+v", ch)
	}
}

func TestStockChangeIsNotAnEvent(t *testing.T) {
	ctx := context.Background()
	tr, fs := newLoaded(t, Cell{Pair: cax21fsn1, Available: true, ChangedAt: t0.Add(-time.Hour), Stock: provider.StockAvailable, PriceMonthly: "10.49"})
	o := offer("cax21", "fsn1", provider.StockLow)
	o.Offers[0].LeadTime, o.Offers[0].PriceMonthly = "24H", "11.00"
	if ch := tr.Apply(ctx, provider.Hetzner, o, t0); len(ch) != 0 || len(fs.saved) != 0 {
		t.Fatalf("a stock, lead time or price change is not an event: %+v", ch)
	}
	c := cellOf(tr.Snapshot(provider.Hetzner), cax21fsn1)
	if c == nil || c.Stock != provider.StockLow || c.LeadTime != "24H" || c.PriceMonthly != "11.00" || !c.ChangedAt.Equal(t0.Add(-time.Hour)) {
		t.Fatalf("cell after the change: %+v", c)
	}
	if len(fs.upserts) != 1 || fs.upserts[0].Stock != provider.StockLow || fs.upserts[0].PriceMonthly != "11.00" {
		t.Fatalf("the change must be saved once: %+v", fs.upserts)
	}
	// The same offer again writes nothing.
	tr.Apply(ctx, provider.Hetzner, o, t0.Add(2*time.Second))
	if len(fs.upserts) != 1 {
		t.Fatalf("an unchanged pair was saved again: %d saves", len(fs.upserts))
	}
}

// A cell must never read "sold out, stock available": while a mass flip is
// held, the stock stays with the state it belongs to.
func TestHeldFlipKeepsStock(t *testing.T) {
	ctx := context.Background()
	flip := manyPairs(11, true)
	stored := storedFrom(flip, false)
	for i := range stored {
		stored[i].Stock = provider.StockUnavailable
	}
	tr, _ := newLoaded(t, stored...)
	tr.Apply(ctx, provider.Hetzner, seen(flip), t0)
	for _, c := range tr.Snapshot(provider.Hetzner).Cells {
		if c.Available || c.Stock != provider.StockUnavailable {
			t.Fatalf("held flip: %+v", c)
		}
	}
	tr.Apply(ctx, provider.Hetzner, seen(flip), t0.Add(2*time.Second))
	for _, c := range tr.Snapshot(provider.Hetzner).Cells {
		if !c.Available || c.Stock != provider.StockAvailable {
			t.Fatalf("confirmed flip: %+v", c)
		}
	}
}

// An adapter that has no location list to send (its refresh failed) sends
// none, and the board keeps the names it had.
func TestEmptyLocationsKeepSaved(t *testing.T) {
	st := &fakeStore{catalog: map[provider.ID]Catalog{provider.Hetzner: {
		Products:  []provider.Product{{Name: "cax21"}},
		Locations: []provider.Location{{Name: "fsn1", City: "Falkenstein"}},
	}}}
	tr := NewTracker(st, logger.NopPtr(), provider.Hetzner)
	ctx := context.Background()
	if err := tr.Load(ctx); err != nil {
		t.Fatal(err)
	}
	tr.Apply(ctx, provider.Hetzner, seen(obs{cax21fsn1: true}), t0)
	if got := tr.Snapshot(provider.Hetzner).Locations; len(got) != 1 || got[0].City != "Falkenstein" {
		t.Fatalf("locations after a poll without any: %+v", got)
	}
	if got := st.catalog[provider.Hetzner].Locations; len(got) != 1 {
		t.Fatalf("saved locations after a poll without any: %+v", got)
	}
	withNew := seen(obs{cax21fsn1: true})
	withNew.Locations = []provider.Location{{Name: "fsn1", City: "Falkenstein"}, {Name: "hel1", City: "Helsinki"}}
	tr.Apply(ctx, provider.Hetzner, withNew, t0.Add(2*time.Second))
	if got := tr.Snapshot(provider.Hetzner).Locations; len(got) != 2 {
		t.Fatalf("locations after a poll with a new list: %+v", got)
	}
}

func TestCatalogPerProvider(t *testing.T) {
	st := &fakeStore{}
	ctx := context.Background()
	tr := NewTracker(st, logger.NopPtr(), both...)
	tr.Apply(ctx, provider.Hetzner, seen(obs{cax21fsn1: true}), t0)
	tr.Apply(ctx, other, offer("plan1", "gra", provider.StockAvailable), t0)
	if len(st.catalog) != 2 || st.catalog[provider.Hetzner].Products[0].Name != "cax21" || st.catalog[other].Products[0].Name != "plan1" {
		t.Fatalf("saved catalogues: %+v", st.catalog)
	}
	again := NewTracker(st, logger.NopPtr(), both...)
	if err := again.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if a, b := again.Snapshot(provider.Hetzner).Types, again.Snapshot(other).Types; len(a) != 1 || a[0].Name != "cax21" || len(b) != 1 || b[0].Name != "plan1" {
		t.Fatalf("after a restart: hetzner %+v, other %+v", a, b)
	}
}

// What a provider's prices mean follows its observations and no one else's.
func TestPricesFollowObservation(t *testing.T) {
	ctx := context.Background()
	tr, _ := newLoadedFor(t, both)
	o := offer("plan1", "gra", provider.StockAvailable)
	o.Prices = provider.Prices{Currency: "EUR", Note: "n"}
	tr.Apply(ctx, other, o, t0)
	if got := tr.Snapshot(other).Prices; got != o.Prices {
		t.Fatalf("after the first observation: %+v", got)
	}
	tr.Apply(ctx, other, offer("plan1", "gra", provider.StockAvailable), t0.Add(time.Second))
	if got := tr.Snapshot(other).Prices; got != o.Prices {
		t.Fatalf("an observation that says nothing changed them: %+v", got)
	}
	o.Prices = provider.Prices{Currency: "USD"}
	tr.Apply(ctx, other, o, t0.Add(2*time.Second))
	if got := tr.Snapshot(other).Prices; got != o.Prices {
		t.Fatalf("a new basis replaces the old one whole: %+v", got)
	}
	if got := tr.Snapshot(provider.Hetzner).Prices; got != (provider.Prices{}) {
		t.Fatalf("another provider's prices leaked: %+v", got)
	}
}

// The board has its price basis before the first poll after a restart.
func TestPricesSurviveRestart(t *testing.T) {
	ctx := context.Background()
	tr, fs := newLoadedFor(t, both)
	o := offer("plan1", "gra", provider.StockAvailable)
	o.Prices = provider.Prices{Currency: "EUR", Note: "n"}
	tr.Apply(ctx, other, o, t0)

	again := NewTracker(fs, logger.NopPtr(), both...)
	if err := again.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if got := again.Snapshot(other).Prices; got != o.Prices {
		t.Fatalf("after a restart: %+v", got)
	}
	// Nothing changed, so the next poll saves nothing.
	saves := fs.catalogs
	again.Apply(ctx, other, offer("plan1", "gra", provider.StockAvailable), t0.Add(time.Second))
	if fs.catalogs != saves {
		t.Fatalf("an unchanged catalogue was saved again (%d → %d)", saves, fs.catalogs)
	}
}
