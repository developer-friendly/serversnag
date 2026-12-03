package availability

import (
	"context"
	"testing"
	"time"

	"github.com/developer-friendly/serversnag/internal/provider"
)

// one is a poll that lists a single offer.
func one(p Pair, avail bool, stock provider.Stock, lead, price string) provider.Observation {
	return provider.Observation{
		Products: []provider.Product{{Name: p.ServerType}},
		Offers:   []provider.Offer{{Product: p.ServerType, Location: p.Location, Available: avail, Stock: stock, LeadTime: lead, PriceMonthly: price}},
	}
}

// The history holds one line per change of an offer, whatever changed, and
// nothing for a poll that says the same as the last one.
func TestHistoryRecordsEveryChange(t *testing.T) {
	ks := Pair{Provider: provider.OVH, ServerType: "24sk10", Location: "gra"}
	steps := []struct {
		name    string
		obs     provider.Observation
		want    Record // the line this poll adds; zero Pair when it adds none
		changes int
	}{
		{"first sight", one(ks, true, provider.StockAvailable, "", "12.29"), Record{Pair: ks, Available: true, Stock: provider.StockAvailable, PriceMonthly: "12.29"}, 0},
		{"same again", one(ks, true, provider.StockAvailable, "", "12.29"), Record{}, 0},
		{"stock runs low", one(ks, true, provider.StockLow, "", "12.29"), Record{Pair: ks, Available: true, Stock: provider.StockLow, PriceMonthly: "12.29"}, 0},
		{"delivery slows", one(ks, true, provider.StockAvailable, "24H", "12.29"), Record{Pair: ks, Available: true, Stock: provider.StockAvailable, LeadTime: "24H", PriceMonthly: "12.29"}, 0},
		{"price rises", one(ks, true, provider.StockAvailable, "24H", "13.52"), Record{Pair: ks, Available: true, Stock: provider.StockAvailable, LeadTime: "24H", PriceMonthly: "13.52"}, 0},
		{"sells out", one(ks, false, provider.StockUnavailable, "72H", "13.52"), Record{Pair: ks, Stock: provider.StockUnavailable, LeadTime: "72H", PriceMonthly: "13.52"}, 1},
		{"sold out still", one(ks, false, provider.StockUnavailable, "72H", "13.52"), Record{}, 0},
		{"provider stops saying", one(ks, false, provider.StockUnknown, "", "13.52"), Record{Pair: ks, Stock: provider.StockUnknown, PriceMonthly: "13.52"}, 0},
		{"back in stock", one(ks, true, provider.StockAvailable, "", "13.52"), Record{Pair: ks, Available: true, Stock: provider.StockAvailable, PriceMonthly: "13.52"}, 1},
	}
	tr, fs := newLoadedFor(t, []provider.ID{provider.OVH})
	for i, s := range steps {
		at := t0.Add(time.Duration(i) * 2 * time.Minute)
		before := len(fs.history)
		if ch := tr.Apply(context.Background(), provider.OVH, s.obs, at); len(ch) != s.changes {
			t.Fatalf("%s: %d changes, want %d", s.name, len(ch), s.changes)
		}
		added := fs.history[before:]
		if s.want.Pair == (Pair{}) {
			if len(added) != 0 {
				t.Fatalf("%s: an unchanged offer added %+v", s.name, added)
			}
			continue
		}
		s.want.At = at
		if len(added) != 1 || added[0] != s.want {
			t.Fatalf("%s: added %+v, want %+v", s.name, added, s.want)
		}
	}
}

// A pair restored from the store has its line already (the migration wrote
// it): a poll that confirms the stored state adds none.
func TestHistoryRestoredPairAddsNothing(t *testing.T) {
	tr, fs := newLoaded(t, Cell{Pair: cax21fsn1, Available: true, Stock: provider.StockAvailable, PriceMonthly: "7.99", ChangedAt: t0.Add(-time.Hour)})
	for i := range 3 {
		tr.Apply(context.Background(), provider.Hetzner, one(cax21fsn1, true, provider.StockAvailable, "", "7.99"), t0.Add(time.Duration(i)*2*time.Second))
	}
	if len(fs.history) != 0 {
		t.Fatalf("history %+v", fs.history)
	}
}

// A withdrawn offer gets one closing line, however many polls keep saying it
// is on its way out, and its stored state is left as it was.
func TestHistoryRetiredOfferClosesOnce(t *testing.T) {
	tr, fs := newLoaded(t, Cell{Pair: cax21fsn1, Available: true, ChangedAt: t0.Add(-time.Hour)})
	retired := provider.Observation{
		Products: []provider.Product{{Name: "cax21"}},
		Retired:  []provider.Ref{{Product: "cax21", Location: "fsn1"}},
	}
	for i := range 5 {
		tr.Apply(context.Background(), provider.Hetzner, retired, t0.Add(time.Duration(i)*2*time.Second))
	}
	want := Record{Pair: cax21fsn1, Stock: StockWithdrawn, At: t0}
	if len(fs.history) != 1 || fs.history[0] != want {
		t.Fatalf("history %+v, want one %+v", fs.history, want)
	}
	if len(fs.upserts) != 0 {
		t.Fatalf("a withdrawal rewrote the stored pair: %+v", fs.upserts)
	}
}

// An offer the provider stopped listing is closed when it expires, once, and
// starts again with a first line if it comes back.
func TestHistoryUnlistedOfferCloses(t *testing.T) {
	cx23 := Pair{Provider: provider.Hetzner, ServerType: "cx23", Location: "fsn1"}
	tr, fs := newLoaded(t)
	ctx := context.Background()
	tr.Apply(ctx, provider.Hetzner, seen(obs{cax21fsn1: true, cx23: false}), t0)
	tr.Apply(ctx, provider.Hetzner, seen(obs{cx23: false}), t0.Add(StaleAfter/2)) // cx23 stays listed throughout
	fs.history = nil
	gone := t0.Add(StaleAfter + time.Minute)
	tr.Apply(ctx, provider.Hetzner, seen(obs{cx23: false}), gone)
	tr.Apply(ctx, provider.Hetzner, seen(obs{cx23: false}), gone.Add(2*time.Second))
	want := Record{Pair: cax21fsn1, Stock: StockWithdrawn, At: gone}
	if len(fs.history) != 1 || fs.history[0] != want {
		t.Fatalf("history %+v, want one %+v", fs.history, want)
	}
	back := gone.Add(time.Minute)
	tr.Apply(ctx, provider.Hetzner, seen(obs{cx23: false, cax21fsn1: true}), back)
	if len(fs.history) != 2 || fs.history[1] != (Record{Pair: cax21fsn1, Available: true, Stock: provider.StockAvailable, At: back}) {
		t.Fatalf("history after it came back %+v", fs.history)
	}
}

// A mass flip held for confirmation is not history until it is confirmed.
func TestHistoryWaitsForAHeldFlip(t *testing.T) {
	o := manyPairs(11, true)
	stored := storedFrom(o, false)
	for i := range stored {
		stored[i].Stock = provider.StockUnavailable
	}
	tr, fs := newLoaded(t, stored...)
	ctx := context.Background()
	tr.Apply(ctx, provider.Hetzner, seen(o), t0)
	if len(fs.history) != 0 {
		t.Fatalf("a held flip wrote %d lines", len(fs.history))
	}
	tr.Apply(ctx, provider.Hetzner, seen(o), t0.Add(2*time.Second))
	if len(fs.history) != 11 {
		t.Fatalf("a confirmed flip of 11 wrote %d lines", len(fs.history))
	}
}
