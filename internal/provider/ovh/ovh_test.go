package ovh

// The files under testdata are trimmed from OVH's real responses (catalogue
// of the IE subsidiary, and the public availability list): real plan codes,
// add-on names, structure and prices. Only the availability statuses were set
// by hand, so that every value OVH uses appears once.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/provider"
)

var allRanges = []string{"kimsufi", "soyoustart", "rise"}

func read(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// fakeOVH serves the two public endpoints the adapter reads.
type fakeOVH struct {
	mu            sync.Mutex
	catalog       []byte
	availability  []byte
	catalogStatus int
	availStatus   int
	catalogCalls  int
	availCalls    int
	subsidiary    string
}

func newFake(t *testing.T) (*fakeOVH, *httptest.Server) {
	t.Helper()
	f := &fakeOVH{catalog: read(t, "catalog.json"), availability: read(t, "availabilities.json")}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeOVH) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, status := f.availability, f.availStatus
	switch r.URL.Path {
	case "/order/catalog/public/eco":
		f.catalogCalls++
		f.subsidiary = r.URL.Query().Get("ovhSubsidiary")
		body, status = f.catalog, f.catalogStatus
	case "/dedicated/server/datacenter/availabilities":
		f.availCalls++
	default:
		http.NotFound(w, r)
		return
	}
	if status != 0 {
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if _, err := w.Write(body); err != nil {
		return
	}
}

func (f *fakeOVH) set(fn func(*fakeOVH)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func (f *fakeOVH) calls() (catalog, availability int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.catalogCalls, f.availCalls
}

func offers(obs provider.Observation, plan string) map[string]provider.Offer {
	out := map[string]provider.Offer{}
	for _, o := range obs.Offers {
		if o.Product == plan {
			out[o.Location] = o
		}
	}
	return out
}

func TestCatalog(t *testing.T) {
	cat, err := parseCatalog(read(t, "catalog.json"), allRanges)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]provider.Product{}
	for _, p := range cat.products {
		byName[p.Name] = p
	}
	if len(cat.products) != 5 {
		t.Fatalf("%d products, want the 5 of the three tracked ranges (ADVANCE-1 is not one)", len(cat.products))
	}
	if _, tracked := byName["24adv01-v3"]; tracked {
		t.Fatal("a plan of the advance range is tracked")
	}
	want := map[string]provider.Product{
		"24sk102": {Name: "24sk102", Description: "KS-1", Architecture: "x86", CPUType: "Intel Xeon-D 1520", Category: "kimsufi", Cores: 4, MemoryGB: 32, DiskGB: 4000},
		// two sockets of 12 cores
		"24sys05-v3": {Name: "24sys05-v3", Description: "SYS-5", Architecture: "x86", CPUType: "Intel Xeon Silver 4214R", Category: "soyoustart", Cores: 24, MemoryGB: 96, DiskGB: 1920},
		// sold without data disks by default: the system disks stand in for them
		"24rise082": {Name: "24rise082", Description: "RISE-8", Architecture: "x86", CPUType: "AMD Epyc 7532", Category: "rise", Cores: 32, MemoryGB: 256, DiskGB: 960},
	}
	for name, w := range want {
		if got := byName[name]; got != w {
			t.Errorf("%s:\n got %+v\nwant %+v", name, got, w)
		}
	}
	// RISE-STOR has data disks: its system disks are not added to them.
	if got := byName["24risestor01-v1"].DiskGB; got != 56000 {
		t.Errorf("RISE-STOR disk %d, want 56000", got)
	}
	// €16.99 a month plus 23% Irish VAT (€3.9077), as the catalogue states both.
	if got := cat.plans["24sk102"].price; got != "20.90" {
		t.Errorf("KS-1 price %q, want 20.90", got)
	}
	var gra provider.Location
	for _, l := range cat.locations {
		if l.Name == "gra" {
			gra = l
		}
	}
	if gra != (provider.Location{Name: "gra", City: "Gravelines", Country: "FR"}) || len(cat.locations) != 7 {
		t.Errorf("locations %+v", cat.locations)
	}

	only, err := parseCatalog(read(t, "catalog.json"), []string{"kimsufi"})
	if err != nil || len(only.products) != 1 || only.products[0].Name != "24sk102" {
		t.Fatalf("with kimsufi alone: %+v, %v", only.products, err)
	}
}

// Prices are compared and shown as euros: a catalogue in another currency is
// refused, not relabelled.
func TestCatalogRefusesAnotherCurrency(t *testing.T) {
	body := strings.Replace(string(read(t, "catalog.json")), `"currencyCode": "EUR"`, `"currencyCode": "CAD"`, 1)
	if _, err := parseCatalog([]byte(body), allRanges); err == nil || !strings.Contains(err.Error(), "CAD") {
		t.Fatalf("a CAD catalogue: %v", err)
	}
	if _, err := parseCatalog([]byte(`{"locale":{"currencyCode":"EUR"},"plans":[],"products":[]}`), allRanges); err == nil {
		t.Fatal("a catalogue with no tracked plan was accepted")
	}
}

// Memory and disk come from the names of the default add-ons. Every tracked
// plan of the live catalogue must parse: default-addons.json lists all 75.
func TestDefaultAddonNames(t *testing.T) {
	var defaults []struct{ Plan, Memory, Storage string }
	if err := json.Unmarshal(read(t, "default-addons.json"), &defaults); err != nil {
		t.Fatal(err)
	}
	if len(defaults) != 75 {
		t.Fatalf("%d plans listed, want 75", len(defaults))
	}
	for _, d := range defaults {
		if gb, ok := memoryGB(d.Memory); !ok || gb <= 0 {
			t.Errorf("%s: memory %q does not parse", d.Plan, d.Memory)
		}
		if _, ok := diskGB(d.Storage); !ok {
			t.Errorf("%s: storage %q does not parse", d.Plan, d.Storage)
		}
	}
	for name, want := range map[string]float64{"ram-32g-ecc-2133-24sk10": 32, "ram-256g-ecc-2933-24rise08": 256, "ram-64g-ddr5-on-die-ecc-3600-x": 64} {
		if got, _ := memoryGB(name); got != want {
			t.Errorf("memory %q = %v, want %v", name, got, want)
		}
	}
	for name, want := range map[string]int{
		"softraid-2x2000sa-24sk10":                   4000,
		"hybridsoftraid-2x450nvme-1x4000sa-24skgame": 4900,
		"softraid-4x14000sas-24risestor01-v1":        56000,
		"noraid-1x120ssd-x":                          120,
		"softraid-0disk-24rise":                      0,
		"noraid-0-24rise07-v1":                       0,
	} {
		if got, ok := diskGB(name); !ok || got != want {
			t.Errorf("disk %q = %v (%v), want %v", name, got, ok, want)
		}
	}
	for _, bad := range []string{"", "ram-lots", "bandwidth-500"} {
		if _, ok := memoryGB(bad); ok {
			t.Errorf("memory %q parsed", bad)
		}
	}
	if _, ok := diskGB("raid-of-some-kind"); ok {
		t.Error("an unreadable storage name parsed")
	}
}

// What counts as available: the plan's default configuration, deliverable
// within 24 hours.
func TestOffer(t *testing.T) {
	tests := []struct {
		status    string
		available bool
		stock     provider.Stock
		lead      string
	}{
		{"1H-high", true, provider.StockAvailable, ""},
		{"1H-low", true, provider.StockLow, ""},
		{"24H", true, provider.StockAvailable, "24H"},
		{"72H", false, provider.StockUnavailable, "72H"},
		{"480H", false, provider.StockUnavailable, "480H"},
		{"unknown", false, provider.StockUnknown, ""},
		{"comingSoon", false, provider.StockUnknown, ""},
		{"unavailable", false, provider.StockUnavailable, ""},
		{"something-new", false, provider.StockUnavailable, ""},
		{"", false, provider.StockUnavailable, ""},
	}
	for _, tt := range tests {
		got := offerFor(tt.status)
		if got.Available != tt.available || got.Stock != tt.stock || got.LeadTime != tt.lead {
			t.Errorf("%q: %+v, want available=%v stock=%s lead=%q", tt.status, got, tt.available, tt.stock, tt.lead)
		}
	}
}

func observe(t *testing.T, a *Adapter) provider.Observation {
	t.Helper()
	obs, err := a.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return obs
}

func TestObserve(t *testing.T) {
	f, srv := newFake(t)
	a := New(srv.URL, allRanges, logger.NopPtr())
	obs := observe(t, a)

	if f.subsidiary != "IE" {
		t.Errorf("catalogue asked for subsidiary %q, want IE", f.subsidiary)
	}
	if len(obs.Products) != 5 || len(obs.Locations) != 7 || obs.Budget != (provider.Budget{}) || len(obs.Retired) != 0 {
		t.Fatalf("%d products, %d locations, budget %+v, %d retired", len(obs.Products), len(obs.Locations), obs.Budget, len(obs.Retired))
	}

	if want := (provider.Prices{Currency: "EUR", Note: "The price includes Irish VAT. OVHcloud's one-off setup fee is not shown."}); obs.Prices != want {
		t.Errorf("prices %+v", obs.Prices)
	}

	// KS-1: one datacenter per status, on its default configuration.
	ks := offers(obs, "24sk102")
	want := map[string]provider.Offer{
		"gra": {Available: true, Stock: provider.StockAvailable},
		"sbg": {Available: true, Stock: provider.StockLow},
		"rbx": {Available: true, Stock: provider.StockAvailable, LeadTime: "24H"},
		"bhs": {Stock: provider.StockUnavailable, LeadTime: "72H"},
		"waw": {Stock: provider.StockUnknown},
		"fra": {Stock: provider.StockUnknown},
		"lon": {Stock: provider.StockUnavailable},
	}
	if len(ks) != len(want) {
		t.Fatalf("KS-1 offers %+v", ks)
	}
	for dc, w := range want {
		w.Product, w.Location, w.PriceMonthly = "24sk102", dc, "20.90"
		if ks[dc] != w {
			t.Errorf("KS-1 in %s:\n got %+v\nwant %+v", dc, ks[dc], w)
		}
	}
}

// A dearer configuration in stock is not the plan being in stock: in London
// only KS-1 with SSDs can be had, and KS-1 as advertised cannot.
func TestDefaultConfigurationOnly(t *testing.T) {
	_, srv := newFake(t)
	obs := observe(t, New(srv.URL, allRanges, logger.NopPtr()))
	if o := offers(obs, "24sk102")["lon"]; o.Available {
		t.Fatalf("KS-1 in lon counted as available through a dearer configuration: %+v", o)
	}
	// Two entries that differ only by system disk: the default one is in
	// stock in Gravelines, its twin is not.
	if o := offers(obs, "24risestor01-v1")["gra"]; !o.Available {
		t.Fatalf("RISE-STOR in gra: %+v", o)
	}
	// The default configuration is not listed at all: nothing is claimed.
	if o := offers(obs, "24rise04-v2"); len(o) != 0 {
		t.Fatalf("RISE-4 has no default configuration listed, yet: %+v", o)
	}
	// A range that is not tracked is not offered, in stock or not.
	if o := offers(obs, "24adv01-v3"); len(o) != 0 {
		t.Fatalf("ADVANCE-1 offered: %+v", o)
	}
}

// The catalogue calls "no data disks" softraid-0disk, the availability list
// calls it noraid-0: the same configuration.
func TestZeroDiskNamesMatch(t *testing.T) {
	_, srv := newFake(t)
	obs := observe(t, New(srv.URL, allRanges, logger.NopPtr()))
	if o := offers(obs, "24rise082")["gra"]; !o.Available || o.Stock != provider.StockLow {
		t.Fatalf("RISE-8 in gra: %+v", o)
	}
	for _, pair := range [][3]string{
		{"softraid-0disk-24rise", "noraid-0", "match"},
		{"noraid-0-24rise07-v1", "noraid-0", "match"},
		{"softraid-2x2000sa-24sk10", "softraid-2x2000sa", "match"},
		{"softraid-2x2000sa-24sk10", "softraid-2x480ssd", ""},
		{"softraid-2x480ssd-system-24risestor01-v1", "softraid-2x480ssd", "match"},
		{"softraid-2x480ssd", "softraid-2x480ssd", "match"},
		{"softraid-2x4800ssd-x", "softraid-2x480ssd", ""}, // a longer number is another disk
	} {
		if got := named(pair[0], pair[1]); got != (pair[2] == "match") {
			t.Errorf("default %q against %q: %v", pair[0], pair[1], got)
		}
	}
}

func TestObserveErrors(t *testing.T) {
	t.Run("rate limited", func(t *testing.T) {
		f, srv := newFake(t)
		a := New(srv.URL, allRanges, logger.NopPtr())
		observe(t, a)
		f.set(func(f *fakeOVH) { f.availStatus = http.StatusTooManyRequests })
		before := time.Now()
		_, err := a.Observe(context.Background())
		var rle *provider.RateLimitedError
		if !errors.As(err, &rle) || rle.Reset.Before(before.Add(59*time.Second)) || rle.Reset.After(time.Now().Add(61*time.Second)) {
			t.Fatalf("429: %v", err)
		}
	})
	t.Run("nothing listed", func(t *testing.T) {
		f, srv := newFake(t)
		f.set(func(f *fakeOVH) { f.availability = []byte(`[]`) })
		if _, err := New(srv.URL, allRanges, logger.NopPtr()).Observe(context.Background()); !errors.Is(err, provider.ErrEmpty) {
			t.Fatalf("an empty list: %v", err)
		}
	})
	t.Run("server error", func(t *testing.T) {
		f, srv := newFake(t)
		f.set(func(f *fakeOVH) { f.availStatus = http.StatusBadGateway })
		_, err := New(srv.URL, allRanges, logger.NopPtr()).Observe(context.Background())
		var rle *provider.RateLimitedError
		if err == nil || errors.As(err, &rle) || errors.Is(err, provider.ErrEmpty) {
			t.Fatalf("502: %v", err)
		}
	})
	t.Run("an answer larger than the cap", func(t *testing.T) {
		_, srv := newFake(t)
		a := New(srv.URL, allRanges, logger.NopPtr())
		a.maxBody = 1024
		if _, err := a.Observe(context.Background()); err == nil || !strings.Contains(err.Error(), "larger than") {
			t.Fatalf("an oversized answer: %v", err)
		}
	})
	t.Run("no catalogue yet", func(t *testing.T) {
		f, srv := newFake(t)
		f.set(func(f *fakeOVH) { f.catalogStatus = http.StatusServiceUnavailable })
		a := New(srv.URL, allRanges, logger.NopPtr())
		// Poll after poll while OVH's catalogue is down: an error each time,
		// never a crash, and never a guess at availability without it.
		for poll := 1; poll <= 3; poll++ {
			if _, err := a.Observe(context.Background()); err == nil {
				t.Fatalf("poll %d observed without ever having a catalogue", poll)
			}
		}
		if _, avail := f.calls(); avail != 0 {
			t.Fatalf("asked for availability %d times without a catalogue to read it against", avail)
		}
		// With none yet, it is asked for on every poll, not after a wait: the
		// first poll after OVH recovers works.
		f.set(func(f *fakeOVH) { f.catalogStatus = 0 })
		if obs := observe(t, a); len(obs.Products) != 5 {
			t.Fatalf("after the catalogue came back: %d products", len(obs.Products))
		}
	})
	t.Run("a base address with a trailing slash", func(t *testing.T) {
		_, srv := newFake(t)
		if obs := observe(t, New(srv.URL+"/", allRanges, logger.NopPtr())); len(obs.Products) != 5 {
			t.Fatalf("%d products", len(obs.Products))
		}
	})
}

func TestCatalogRefresh(t *testing.T) {
	f, srv := newFake(t)
	a := New(srv.URL, allRanges, logger.NopPtr())
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }

	observe(t, a)
	observe(t, a)
	if cat, avail := f.calls(); cat != 1 || avail != 2 {
		t.Fatalf("after two polls: %d catalogue and %d availability requests, want 1 and 2", cat, avail)
	}
	now = now.Add(11 * time.Hour)
	observe(t, a)
	if cat, _ := f.calls(); cat != 1 {
		t.Fatalf("catalogue fetched %d times within 12 hours", cat)
	}
	// Due again, and OVH fails: the previous catalogue keeps serving, and the
	// next try is ten minutes later, not on every poll.
	now = now.Add(2 * time.Hour)
	f.set(func(f *fakeOVH) { f.catalogStatus = http.StatusBadGateway })
	if obs := observe(t, a); len(obs.Products) != 5 {
		t.Fatalf("a failed refresh lost the catalogue: %d products", len(obs.Products))
	}
	observe(t, a)
	if cat, _ := f.calls(); cat != 2 {
		t.Fatalf("%d catalogue requests: a failed refresh must wait before the next try", cat)
	}
	now = now.Add(11 * time.Minute)
	f.set(func(f *fakeOVH) { f.catalogStatus = 0 })
	observe(t, a)
	if cat, _ := f.calls(); cat != 3 {
		t.Fatalf("%d catalogue requests after the retry was due", cat)
	}
}

// Each plan's own page on OVH's site. Checked against the live site on
// 2026-12-03 for all 75 tracked plans: 200 for each, 404 for a made-up name.
func TestOrderURL(t *testing.T) {
	_, srv := newFake(t)
	a := New(srv.URL, allRanges, logger.NopPtr())
	if got := a.OrderURL("24sk102", "gra"); got != "https://eco.ovhcloud.com/en-ie/" {
		t.Errorf("before any catalogue: %q, want the Eco home page", got)
	}
	observe(t, a)
	for plan, want := range map[string]string{
		"24sk102":         "https://eco.ovhcloud.com/en-ie/kimsufi/ks-1/",
		"24sys05-v3":      "https://eco.ovhcloud.com/en-ie/soyoustart/sys-5/",
		"24risestor01-v1": "https://eco.ovhcloud.com/en-ie/rise/rise-stor/",
		"no-such-plan":    "https://eco.ovhcloud.com/en-ie/",
	} {
		if got := a.OrderURL(plan, "gra"); got != want {
			t.Errorf("%s: %q, want %q", plan, got, want)
		}
	}
	// The site files a plan under its name, also when the catalogue's range
	// says otherwise (SYS-6 is listed in the kimsufi range).
	if got := page("SYS-6", "kimsufi"); got != "https://eco.ovhcloud.com/en-ie/soyoustart/sys-6/" {
		t.Errorf("SYS-6: %q", got)
	}
	if got := page("New Thing", "rise"); got != "https://eco.ovhcloud.com/en-ie/rise/new-thing/" {
		t.Errorf("an unfamiliar name: %q", got)
	}
	if a.ID() != provider.OVH || a.Name() != "OVHcloud" || a.OrderLabel() != "Order at OVHcloud" || a.Command("24sk102", "gra") != "" {
		t.Errorf("id %q, name %q, label %q, command %q", a.ID(), a.Name(), a.OrderLabel(), a.Command("24sk102", "gra"))
	}
}

// TestLive polls OVH's real, public API once. It runs only when asked to
// (OVH_LIVE=1), never in CI: it is how the numbers in the README were taken.
func TestLive(t *testing.T) {
	if os.Getenv("OVH_LIVE") != "1" {
		t.Skip("set OVH_LIVE=1 to poll OVH's public API once")
	}
	a := New(DefaultBaseURL, allRanges, logger.NopPtr())
	began := time.Now()
	obs, err := a.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	took := time.Since(began)
	began = time.Now()
	if _, err := a.Observe(context.Background()); err != nil {
		t.Fatal(err)
	}
	stock := map[provider.Stock]int{}
	available, offered := 0, map[string]bool{}
	for _, o := range obs.Offers {
		stock[o.Stock]++
		offered[o.Product] = true
		if o.Available {
			available++
		}
	}
	t.Logf("%d plans tracked, %d with a default configuration listed, %d offers in %d datacenters; %d available now; by stock %v",
		len(obs.Products), len(offered), len(obs.Offers), len(obs.Locations), available, stock)
	t.Logf("first poll (catalogue and availability) took %v, the next (availability alone) %v", took.Round(10*time.Millisecond), time.Since(began).Round(10*time.Millisecond))
	if len(obs.Products) == 0 || len(obs.Offers) == 0 {
		t.Fatal("nothing observed")
	}
}

func TestOVHWording(t *testing.T) {
	w := New(DefaultBaseURL, allRanges, logger.NopPtr()).Wording()
	want := []provider.Range{{ID: "kimsufi", Name: "Kimsufi"}, {ID: "soyoustart", Name: "So you Start"}, {ID: "rise", Name: "Rise"}}
	if len(w.Ranges) != len(want) {
		t.Fatalf("Ranges = %+v", w.Ranges)
	}
	for i, r := range want {
		if w.Ranges[i] != r {
			t.Errorf("Ranges[%d] = %+v, want %+v", i, w.Ranges[i], r)
		}
	}
	if w.Noun != "servers" || w.One != "server" || !w.RowPrices {
		t.Errorf("Wording = %+v", w)
	}
	if w.PriceNote != "The price includes Irish VAT. OVHcloud's one-off setup fee is not shown." {
		t.Errorf("PriceNote = %q", w.PriceNote)
	}
	if w.AlertNote != "An alert means OVHcloud reports the advertised configuration deliverable within 24 hours." {
		t.Errorf("AlertNote = %q", w.AlertNote)
	}
}

func TestOVHProductNameAndSpecs(t *testing.T) {
	a := New(DefaultBaseURL, allRanges, logger.NopPtr())
	ks1 := provider.Product{Name: "24sk102", Description: "KS-1", CPUType: "Intel Xeon-D 1520", Cores: 4, MemoryGB: 32, DiskGB: 4000, Architecture: "x86"}
	if got := a.ProductName(ks1); got != "KS-1" {
		t.Errorf("ProductName = %q", got)
	}
	if got := a.ProductName(provider.Product{Name: "24sk102"}); got != "24SK102" {
		t.Errorf("ProductName without description = %q", got)
	}
	if got := a.Specs(ks1, false); got != "4 cores x86 · 32 GB RAM · 4 TB disk" {
		t.Errorf("Specs = %q", got)
	}
	if got := a.Specs(ks1, true); got != "Intel Xeon-D 1520 · 4 cores · 32 GB RAM · 4 TB disk" {
		t.Errorf("Specs(board) = %q", got)
	}
	noDisk := ks1
	noDisk.DiskGB = 0
	if got := a.Specs(noDisk, true); !strings.HasSuffix(got, "32 GB RAM") {
		t.Errorf("Specs without disk = %q", got)
	}
	noCPU := ks1
	noCPU.CPUType = ""
	if got := a.Specs(noCPU, true); !strings.HasPrefix(got, "4 cores") {
		t.Errorf("Specs without CPU = %q", got)
	}
}

func TestDiskText(t *testing.T) {
	for gb, want := range map[int]string{120: "120 GB", 960: "960 GB", 1000: "1 TB", 1920: "1.9 TB", 4000: "4 TB", 4900: "4.9 TB", 56000: "56 TB"} {
		if got := diskText(gb); got != want {
			t.Errorf("diskText(%d) = %q, want %q", gb, got, want)
		}
	}
}

func TestParisZones(t *testing.T) {
	for _, code := range []string{"eu-west-par-a", "eu-west-par-b", "eu-west-par-c"} {
		if got, want := place(code), (provider.Location{Name: code, City: "Paris", Country: "FR"}); got != want {
			t.Errorf("%s: %+v, want %+v", code, got, want)
		}
	}
	if got := place("zzz"); got != (provider.Location{Name: "zzz", City: "zzz"}) {
		t.Errorf("an unknown code: %+v", got)
	}
	body := strings.ReplaceAll(string(read(t, "catalog.json")), `"bhs"`, `"eu-west-par-a"`)
	cat, err := parseCatalog([]byte(body), allRanges)
	if err != nil {
		t.Fatal(err)
	}
	want := provider.Location{Name: "eu-west-par-a", City: "Paris", Country: "FR"}
	if !slices.Contains(cat.locations, want) {
		t.Errorf("no Paris location in %+v", cat.locations)
	}
}

func TestSectionOf(t *testing.T) {
	for _, c := range []struct{ name, serverRange, want string }{
		{"SYS-6", "kimsufi", "soyoustart"},
		{"KS-1", "kimsufi", "kimsufi"},
		{"RISE-GAME-1", "rise", "rise"},
		{"Odd-1", "kimsufi", "kimsufi"},
		{"RISE GAME-1", "kimsufi", "rise"},
		{"Sys-Game-1", "kimsufi", "soyoustart"},
		{"NOHYPHEN", "kimsufi", "kimsufi"},
		{"ks", "rise", "kimsufi"},
	} {
		if got := sectionOf(c.name, c.serverRange); got != c.want {
			t.Errorf("sectionOf(%q, %q) = %q, want %q", c.name, c.serverRange, got, c.want)
		}
	}
}

// page gives the URLs main gave for the same names.
func TestPageMatchesMain(t *testing.T) {
	for _, c := range []struct{ name, serverRange, want string }{
		{"KS-1", "kimsufi", "https://eco.ovhcloud.com/en-ie/kimsufi/ks-1/"},
		{"SYS-GAME-1", "kimsufi", "https://eco.ovhcloud.com/en-ie/soyoustart/sys-game-1/"},
		{"RISE GAME 1", "kimsufi", "https://eco.ovhcloud.com/en-ie/rise/rise-game-1/"},
		{"Odd-1", "rise", "https://eco.ovhcloud.com/en-ie/rise/odd-1/"},
	} {
		if got := page(c.name, c.serverRange); got != c.want {
			t.Errorf("page(%q, %q) = %q, want %q", c.name, c.serverRange, got, c.want)
		}
	}
}

// A plan is filed by its name; the range filter reads the catalogue's range.
func TestCategoryFollowsTheName(t *testing.T) {
	body := []byte(strings.Replace(string(read(t, "catalog.json")), `"range": "soyoustart"`, `"range": "kimsufi"`, 1))
	all, err := parseCatalog(body, allRanges)
	if err != nil {
		t.Fatal(err)
	}
	var got string
	for _, p := range all.products {
		if p.Name == "24sys05-v3" {
			got = p.Category
		}
	}
	if got != "soyoustart" {
		t.Errorf("SYS-5 category %q, want soyoustart", got)
	}
	// The catalogue now lists no plan in soyoustart at all: nothing to track.
	if _, err := parseCatalog(body, []string{"soyoustart"}); err == nil {
		t.Error("SYS-5 is tracked with the soyoustart range, though the catalogue files it under kimsufi")
	}
	cat, err := parseCatalog(body, []string{"kimsufi"})
	if err != nil {
		t.Fatal(err)
	}
	if _, present := cat.plans["24sys05-v3"]; !present {
		t.Error("SYS-5 is not tracked with the kimsufi range")
	}
}

func TestPlanDiskGB(t *testing.T) {
	for _, c := range []struct {
		storage, system string
		want            int
		ok              bool
	}{
		{"noraid-0-24rise07-v1", "softraid-2x480ssd-sata-system-24rise07-v1", 960, true},
		{"softraid-0disk-24rise", "softraid-2x480ssd-sata-system-24rise", 960, true},
		{"softraid-4x14000sas-24risestor01-v1", "softraid-2x480ssd-system-24risestor01-v1", 56000, true},
		{"noraid-0", "", 0, true},
		{"raid-of-some-kind", "", 0, false},
		{"noraid-0-24rise07-v1", "something-unreadable", 0, true},
	} {
		got, ok := planDiskGB(c.storage, c.system)
		if got != c.want || ok != c.ok {
			t.Errorf("planDiskGB(%q, %q) = %d, %v; want %d, %v", c.storage, c.system, got, ok, c.want, c.ok)
		}
	}
}
