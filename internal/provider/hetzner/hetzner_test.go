package hetzner

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/hcloud"
	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/provider"
)

func fixture(t *testing.T) ([]hcloud.ServerType, []hcloud.Location) {
	t.Helper()
	var st struct {
		ServerTypes []hcloud.ServerType `json:"server_types"`
	}
	var loc struct {
		Locations []hcloud.Location `json:"locations"`
	}
	for path, into := range map[string]any{"../../hcloud/testdata/server_types.json": &st, "../../hcloud/testdata/locations.json": &loc} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, into); err != nil {
			t.Fatal(err)
		}
	}
	return st.ServerTypes, loc.Locations
}

func offer(obs provider.Observation, product, location string) (provider.Offer, bool) {
	for _, o := range obs.Offers {
		if o.Product == product && o.Location == location {
			return o, true
		}
	}
	return provider.Offer{}, false
}

func TestFromWire(t *testing.T) {
	types, locs := fixture(t)
	obs := FromWire(types, locs)

	if len(obs.Products) != 26 || obs.Products[0].Name != types[0].Name {
		t.Fatalf("%d products starting with %q: want all 26, in Hetzner's order", len(obs.Products), obs.Products[0].Name)
	}
	var cax21 provider.Product
	for _, p := range obs.Products {
		if p.Name == "cax21" {
			cax21 = p
		}
	}
	want := provider.Product{Name: "cax21", Description: "CAX21", Architecture: "arm", CPUType: "shared", Category: "cost_optimized", Cores: 4, MemoryGB: 8, DiskGB: 80}
	if cax21 != want {
		t.Fatalf("cax21 is %+v, want %+v", cax21, want)
	}
	if len(obs.Locations) != len(locs) || obs.Locations[0] != (provider.Location{Name: "fsn1", City: "Falkenstein", Country: "DE"}) {
		t.Fatalf("locations %+v", obs.Locations)
	}

	// Sold out in the fixture: an offer that is not available, with the gross
	// monthly price exactly as Hetzner writes it.
	o, ok := offer(obs, "cax21", "fsn1")
	if !ok || o.Available || o.Stock != provider.StockUnavailable || o.PriceMonthly != "10.4900000000000000" || o.LeadTime != "" {
		t.Fatalf("cax21@fsn1 offer %+v (found %v)", o, ok)
	}
	var available int
	for _, o := range obs.Offers {
		if o.Available != (o.Stock == provider.StockAvailable) {
			t.Fatalf("%+v: Available and Stock disagree", o)
		}
		if o.Available {
			available++
		}
	}
	if available == 0 {
		t.Fatal("the fixture has orderable pairs; none came through")
	}

	// A location Hetzner is withdrawing a type from is retired, not offered.
	if _, ok := offer(obs, "cpx11", "fsn1"); ok {
		t.Fatal("cpx11@fsn1 is deprecated in the fixture and must not be an offer")
	}
	retired := map[provider.Ref]bool{}
	for _, r := range obs.Retired {
		retired[r] = true
	}
	if !retired[provider.Ref{Product: "cpx11", Location: "fsn1"}] {
		t.Fatalf("cpx11@fsn1 not among the retired: %v", obs.Retired)
	}
}

func TestFromWireDeprecatedType(t *testing.T) {
	types := []hcloud.ServerType{
		{Name: "old1", Deprecation: &hcloud.Deprecation{Announced: "x"}, Locations: []hcloud.TypeLocation{{Name: "fsn1", Available: true}}},
		{Name: "new1", Locations: []hcloud.TypeLocation{{Name: "fsn1", Available: true}}},
	}
	obs := FromWire(types, nil)
	if len(obs.Products) != 1 || obs.Products[0].Name != "new1" {
		t.Fatalf("products %+v: a deprecated type is not sold", obs.Products)
	}
	if len(obs.Offers) != 1 || obs.Offers[0].Product != "new1" {
		t.Fatalf("offers %+v", obs.Offers)
	}
	if len(obs.Retired) != 1 || obs.Retired[0] != (provider.Ref{Product: "old1", Location: "fsn1"}) {
		t.Fatalf("retired %+v", obs.Retired)
	}
}

// fakeClient answers like the Hetzner client, as scripted.
type fakeClient struct {
	types      []hcloud.ServerType
	rl         hcloud.RateLimit
	typesErr   error
	locs       []hcloud.Location
	locsErr    error
	locsCalls  int
	pricing    hcloud.Pricing
	priceErr   error
	priceCalls int
}

func (f *fakeClient) Pricing(context.Context) (hcloud.Pricing, error) {
	f.priceCalls++
	return f.pricing, f.priceErr
}

func (f *fakeClient) ServerTypes(context.Context) ([]hcloud.ServerType, hcloud.RateLimit, error) {
	return f.types, f.rl, f.typesErr
}

func (f *fakeClient) Locations(context.Context) ([]hcloud.Location, error) {
	f.locsCalls++
	return f.locs, f.locsErr
}

func TestObserveMapsErrors(t *testing.T) {
	reset := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	rl := hcloud.RateLimit{Limit: 3600, Remaining: 12}
	tests := []struct {
		name  string
		err   error
		check func(error) bool
	}{
		{"rate limited keeps the reset", &hcloud.RateLimitedError{Reset: reset}, func(err error) bool {
			var rle *provider.RateLimitedError
			return errors.As(err, &rle) && rle.Reset.Equal(reset)
		}},
		{"empty", hcloud.ErrEmptyResponse, func(err error) bool { return errors.Is(err, provider.ErrEmpty) }},
		{"anything else is passed on", errors.New("boom"), func(err error) bool {
			var rle *provider.RateLimitedError
			return err != nil && !errors.As(err, &rle) && !errors.Is(err, provider.ErrEmpty)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := New(&fakeClient{typesErr: tt.err, rl: rl}, logger.NopPtr())
			obs, err := a.Observe(context.Background())
			if !tt.check(err) {
				t.Fatalf("error %v", err)
			}
			if obs.Budget != (provider.Budget{Limit: 3600, Remaining: 12}) {
				t.Fatalf("budget %+v must come back with the error", obs.Budget)
			}
		})
	}
}

func TestObserve(t *testing.T) {
	types, locs := fixture(t)
	a := New(&fakeClient{types: types, locs: locs, rl: hcloud.RateLimit{Limit: 3600, Remaining: 3599}}, logger.NopPtr())
	obs, err := a.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(obs.Products) != 26 || len(obs.Locations) != len(locs) || obs.Budget.Remaining != 3599 {
		t.Fatalf("%d products, %d locations, budget %+v", len(obs.Products), len(obs.Locations), obs.Budget)
	}
	if a.ID() != provider.Hetzner || a.Name() != "Hetzner" {
		t.Fatalf("id %q name %q", a.ID(), a.Name())
	}
}

func TestLocationsRefresh(t *testing.T) {
	types, locs := fixture(t)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	c := &fakeClient{types: types, locsErr: errors.New("locations down")}
	a := New(c, logger.NopPtr())
	a.now = func() time.Time { return now }

	// A failed first fetch does not fail the poll: no locations, no error.
	obs, err := a.Observe(context.Background())
	if err != nil || len(obs.Locations) != 0 || len(obs.Offers) == 0 {
		t.Fatalf("first poll with locations down: err %v, %d locations, %d offers", err, len(obs.Locations), len(obs.Offers))
	}
	// It is retried a minute later, not on every poll.
	if _, err := a.Observe(context.Background()); err != nil || c.locsCalls != 1 {
		t.Fatalf("err %v, %d location calls before the retry is due", err, c.locsCalls)
	}
	now = now.Add(61 * time.Second)
	c.locs, c.locsErr = locs, nil
	if obs, err = a.Observe(context.Background()); err != nil || len(obs.Locations) != len(locs) || c.locsCalls != 2 {
		t.Fatalf("after the retry: err %v, %d locations, %d calls", err, len(obs.Locations), c.locsCalls)
	}
	// Good for six hours.
	now = now.Add(5 * time.Hour)
	if _, err := a.Observe(context.Background()); err != nil || c.locsCalls != 2 {
		t.Fatalf("err %v, %d calls within six hours", err, c.locsCalls)
	}
	// A later failure keeps the last good list.
	now = now.Add(2 * time.Hour)
	c.locsErr = errors.New("locations down again")
	if obs, err = a.Observe(context.Background()); err != nil || len(obs.Locations) != len(locs) || c.locsCalls != 3 {
		t.Fatalf("after a failed refresh: err %v, %d locations, %d calls", err, len(obs.Locations), c.locsCalls)
	}
}

// The strings production sends today, written out: they must not drift.
func TestLinks(t *testing.T) {
	a := New(&fakeClient{}, logger.NopPtr())
	if got := a.OrderURL("cax21", "fsn1"); got != "https://console.hetzner.com/create/server?type=cax21&location=fsn1" {
		t.Errorf("order url %q", got)
	}
	if got := a.Command("cax21", "fsn1"); got != "hcloud server create --type cax21 --location fsn1 --image debian-13 --name snagged" {
		t.Errorf("command %q", got)
	}
	if got := a.OrderLabel(); got != "Create in Hetzner Console" {
		t.Errorf("label %q", got)
	}
}

func TestHetznerWording(t *testing.T) {
	w := New(nil, logger.NopPtr()).Wording()
	if w.Noun != "server types" || w.One != "server type" || len(w.Ranges) != 0 || w.AlertNote != "" {
		t.Errorf("Wording = %+v", w)
	}
}

func TestHetznerProductNameAndSpecs(t *testing.T) {
	a := New(nil, logger.NopPtr())
	arm := provider.Product{Name: "cax21", Cores: 4, MemoryGB: 8, DiskGB: 80, Architecture: "arm"}
	if got := a.ProductName(arm); got != "CAX21" {
		t.Errorf("ProductName = %q", got)
	}
	for _, board := range []bool{false, true} {
		if got := a.Specs(arm, board); got != "4 vCPU Arm64 · 8 GB RAM · 80 GB disk" {
			t.Errorf("Specs(arm, %v) = %q", board, got)
		}
	}
	x86 := provider.Product{Name: "cx22", Cores: 4, MemoryGB: 8, DiskGB: 80, Architecture: "x86"}
	if got := a.Specs(x86, false); got != "4 vCPU x86 · 8 GB RAM · 80 GB disk" {
		t.Errorf("Specs(x86) = %q", got)
	}
}

// What Hetzner's prices include follows the account the token belongs to.
func TestObservePrices(t *testing.T) {
	types, locs := fixture(t)
	down := errors.New("pricing down")
	for _, tc := range []struct {
		name    string
		pricing hcloud.Pricing
		err     error
		want    provider.Prices
	}{
		{"no vat", hcloud.Pricing{Currency: "EUR", VATRate: "0.000000"}, nil, provider.Prices{Currency: "EUR", Note: "The price excludes VAT."}},
		{"german vat", hcloud.Pricing{Currency: "EUR", VATRate: "19.00"}, nil, provider.Prices{Currency: "EUR", Note: "The price includes 19% VAT."}},
		{"dollars", hcloud.Pricing{Currency: "USD", VATRate: "8.10"}, nil, provider.Prices{Currency: "USD", Note: "The price includes 8.1% VAT."}},
		{"no rate", hcloud.Pricing{Currency: "EUR"}, nil, provider.Prices{Currency: "EUR"}},
		{"odd rate", hcloud.Pricing{Currency: "EUR", VATRate: "abc"}, nil, provider.Prices{Currency: "EUR"}},
		{"negative rate", hcloud.Pricing{Currency: "EUR", VATRate: "-1"}, nil, provider.Prices{Currency: "EUR"}},
		{"no currency", hcloud.Pricing{VATRate: "19.00"}, nil, provider.Prices{}},
		{"blank currency", hcloud.Pricing{Currency: " ", VATRate: "19.00"}, nil, provider.Prices{}},
		{"lowercase currency", hcloud.Pricing{Currency: " eur ", VATRate: "0"}, nil, provider.Prices{Currency: "EUR", Note: "The price excludes VAT."}},
		{"down", hcloud.Pricing{}, down, provider.Prices{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := New(&fakeClient{types: types, locs: locs, pricing: tc.pricing, priceErr: tc.err}, logger.NopPtr())
			obs, err := a.Observe(context.Background())
			if err != nil || len(obs.Offers) == 0 {
				t.Fatalf("the poll must not fail: err %v, %d offers", err, len(obs.Offers))
			}
			if obs.Prices != tc.want {
				t.Fatalf("prices %+v, want %+v", obs.Prices, tc.want)
			}
		})
	}
}

func TestPricingRefresh(t *testing.T) {
	types, locs := fixture(t)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	c := &fakeClient{types: types, locs: locs, priceErr: errors.New("pricing down")}
	a := New(c, logger.NopPtr())
	a.now = func() time.Time { return now }
	observe := func() provider.Prices {
		t.Helper()
		obs, err := a.Observe(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return obs.Prices
	}
	// A failure is retried a minute later, not on every poll.
	observe()
	if got := observe(); got != (provider.Prices{}) || c.priceCalls != 1 {
		t.Fatalf("%+v after %d calls before the retry is due", got, c.priceCalls)
	}
	now = now.Add(61 * time.Second)
	c.pricing, c.priceErr = hcloud.Pricing{Currency: "EUR", VATRate: "0"}, nil
	want := provider.Prices{Currency: "EUR", Note: "The price excludes VAT."}
	if got := observe(); got != want || c.priceCalls != 2 {
		t.Fatalf("after the retry: %+v, %d calls", got, c.priceCalls)
	}
	// Good for six hours.
	now = now.Add(5 * time.Hour)
	if got := observe(); got != want || c.priceCalls != 2 {
		t.Fatalf("within six hours: %+v, %d calls", got, c.priceCalls)
	}
	// A later failure keeps the last good answer.
	now = now.Add(2 * time.Hour)
	c.priceErr = errors.New("pricing down again")
	if got := observe(); got != want || c.priceCalls != 3 {
		t.Fatalf("after a failed refresh: %+v, %d calls", got, c.priceCalls)
	}
}
