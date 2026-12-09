package e2e

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/config"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/storage"
)

// fakeOVH serves OVH's two public endpoints from the adapter's fixtures. KS-1
// in London starts sold out; restock puts it in stock.
type fakeOVH struct {
	mu           sync.Mutex
	catalog      string
	availability string
	requests     int
}

func newFakeOVH(t *testing.T) (*fakeOVH, string) {
	t.Helper()
	read := func(name string) string {
		b, err := os.ReadFile("../provider/ovh/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	f := &fakeOVH{catalog: read("catalog.json"), availability: read("availabilities.json")}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv.URL
}

func (f *fakeOVH) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests++
	w.Header().Set("Content-Type", "application/json")
	body := f.availability
	if strings.HasSuffix(r.URL.Path, "/order/catalog/public/eco") {
		body = f.catalog
	}
	if _, err := w.Write([]byte(body)); err != nil {
		return
	}
}

func (f *fakeOVH) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests
}

// restock puts the default configuration of KS-1 in stock in London.
func (f *fakeOVH) restock(t *testing.T) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	type datacenter struct {
		Availability string `json:"availability"`
		Datacenter   string `json:"datacenter"`
	}
	var entries []struct {
		PlanCode      string       `json:"planCode"`
		Memory        string       `json:"memory"`
		Storage       string       `json:"storage"`
		SystemStorage string       `json:"systemStorage,omitempty"`
		Datacenters   []datacenter `json:"datacenters"`
	}
	if err := json.Unmarshal([]byte(f.availability), &entries); err != nil {
		t.Fatal(err)
	}
	done := false
	for _, e := range entries {
		if e.PlanCode != "24sk102" || e.Storage != "softraid-2x2000sa" {
			continue
		}
		for i, dc := range e.Datacenters {
			if dc.Datacenter == "lon" && dc.Availability == "unavailable" {
				e.Datacenters[i].Availability, done = "1H-high", true
			}
		}
	}
	if !done {
		t.Fatal("the fixture no longer has KS-1's default configuration unavailable in lon")
	}
	body, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	f.availability = string(body)
}

func withOVH(url string) func(*config.Config) {
	return func(cfg *config.Config) {
		cfg.Providers = []string{"hetzner", "ovh"}
		cfg.OVHAPIBaseURL, cfg.OVHRanges, cfg.OVHPollIntervalSeconds = url, []string{"kimsufi", "soyoustart", "rise"}, 1
	}
}

// Both providers side by side: a restock at OVH alerts whoever watches that
// OVH plan and nobody else, and the alert carries OVH's own link and no
// command.
func TestOVHRestockAlertsOnlyItsWatchers(t *testing.T) {
	ovh, url := newFakeOVH(t)
	ch := &channels{}
	cs := httptest.NewServer(ch)
	t.Cleanup(cs.Close)

	// The harness's own destination watches Hetzner's cax21 in fsn1.
	h := startWith(t, []models.Watch{{ServerType: "cax21", Location: "fsn1"}}, withOVH(url), func(ctx context.Context, subs *storage.SubStore) {
		target := cs.URL + "/webhook"
		watch := []models.Watch{{Provider: "ovh", ServerType: "24sk102", Location: "lon"}}
		if _, err := subs.CreateActive(ctx, notify.ChannelWebhook, target, notify.TargetHash(notify.ChannelWebhook, target), "ovh-secret", watch); err != nil {
			t.Fatal(err)
		}
	})
	ready(t, h)
	if !waitFor(t, 5*time.Second, func() bool { return ovh.count() >= 3 }) {
		t.Fatal("OVH was never polled twice")
	}

	// Its board is its own: OVH's plans, with stock and lead time, under ?provider=ovh.
	board := string(call(t, h.app.Handler(), http.MethodGet, "/api/v1/availability?provider=ovh", h.cfg.SiteURL))
	for _, want := range []string{`"provider":"ovh"`, `"name":"24sk102"`, `"description":"KS-1"`, `"city":"Gravelines"`, `"stock":"low"`, `"lead_time":"24H"`,
		`"price_monthly":"20.90"`, `"order_url":"https://eco.ovhcloud.com/en-ie/kimsufi/ks-1/"`, `OVHcloud reports`} {
		if !strings.Contains(board, want) {
			t.Errorf("OVH's board lacks %s", want)
		}
	}
	if strings.Contains(board, `"cax21"`) || strings.Contains(board, `"command"`) {
		t.Error("OVH's board carries Hetzner's types or a command")
	}
	if hz := string(call(t, h.app.Handler(), http.MethodGet, "/api/v1/availability", h.cfg.SiteURL)); strings.Contains(hz, "24sk102") {
		t.Error("Hetzner's board carries an OVH plan")
	}

	ovh.restock(t)
	if !waitFor(t, 5*time.Second, func() bool { _, ok := ch.to("/webhook"); return ok }) {
		t.Fatal("the OVH restock alerted nobody")
	}
	alert, _ := ch.to("/webhook")
	for _, want := range []string{`"type":"availability.available"`, `"provider":"ovh"`, `"server_type":"24sk102"`, `"location":"lon"`, `"city":"London"`,
		`"console_url":"https://eco.ovhcloud.com/en-ie/kimsufi/ks-1/"`, `4 cores x86 · 32 GB RAM · 4 TB disk · €20.90/mo`} {
		if !strings.Contains(alert.Body, want) {
			t.Errorf("the OVH alert lacks %s:\n%s", want, alert.Body)
		}
	}
	if strings.Contains(alert.Body, `"command"`) || strings.Contains(alert.Body, "hcloud server") || strings.Contains(alert.Body, "hetzner") {
		t.Errorf("the OVH alert carries a command or Hetzner's name:\n%s", alert.Body)
	}
	// The Hetzner watcher heard nothing, and Hetzner kept being polled.
	time.Sleep(300 * time.Millisecond)
	if n := h.recv.count(); n != 0 {
		t.Fatalf("an OVH restock alerted a Hetzner watcher %d times", n)
	}
	polls := h.fake.Requests()
	if !waitFor(t, 5*time.Second, func() bool { return h.fake.Requests() > polls }) {
		t.Fatal("Hetzner stopped being polled")
	}
}

// OVH is built in and off: with PROVIDERS left alone, its API is never
// asked and it has no board.
func TestOVHOffByDefault(t *testing.T) {
	ovh, url := newFakeOVH(t)
	h := startWith(t, []models.Watch{{ServerType: "cax21", Location: "fsn1"}}, func(cfg *config.Config) {
		cfg.OVHAPIBaseURL, cfg.OVHPollIntervalSeconds = url, 1
	}, nil)
	ready(t, h)
	time.Sleep(1500 * time.Millisecond)
	if n := ovh.count(); n != 0 {
		t.Fatalf("OVH was asked %d times with PROVIDERS unset", n)
	}
	if s := string(call(t, h.app.Handler(), http.MethodGet, "/api/v1/providers", h.cfg.SiteURL)); strings.Contains(s, "ovh") {
		t.Fatalf("providers: %s", s)
	}
	if s := string(call(t, h.app.Handler(), http.MethodGet, "/api/v1/availability?provider=ovh", h.cfg.SiteURL)); !strings.Contains(s, `"status":404`) || !strings.Contains(s, "unknown_provider") {
		t.Fatalf("OVH's board while off: %s", s)
	}
}

// Every cell of the board says its state, decided by the backend from the
// fixture alone: KS-1 is in stock in gra and rbx, low in sbg, deliverable
// later in bhs, sold out in lon and unknown where OVHcloud says coming soon
// or nothing.
func TestOVHBoardStates(t *testing.T) {
	ovh, url := newFakeOVH(t)
	h := startWith(t, []models.Watch{{ServerType: "cax21", Location: "fsn1"}}, withOVH(url), nil)
	ready(t, h)
	if !waitFor(t, 5*time.Second, func() bool { return ovh.count() >= 3 }) {
		t.Fatal("OVH was never polled twice")
	}
	// call wraps the response in an envelope; the board is its body.
	var board struct {
		Body struct {
			Cells []struct {
				ServerType string `json:"server_type"`
				Location   string `json:"location"`
				State      string `json:"state"`
			} `json:"cells"`
		} `json:"body"`
	}
	if !waitFor(t, 5*time.Second, func() bool {
		board.Body.Cells = nil
		raw := call(t, h.app.Handler(), http.MethodGet, "/api/v1/availability?provider=ovh", h.cfg.SiteURL)
		return json.Unmarshal(raw, &board) == nil && len(board.Body.Cells) > 0
	}) {
		t.Fatal("OVH's board never filled")
	}
	got := map[string]string{}
	for _, c := range board.Body.Cells {
		if c.ServerType == "24sk102" {
			got[c.Location] = c.State
		}
	}
	want := map[string]string{"gra": "in_stock", "rbx": "in_stock", "sbg": "low", "bhs": "later", "lon": "sold_out", "fra": "unknown", "waw": "unknown"}
	for loc, state := range want {
		if got[loc] != state {
			t.Errorf("KS-1 in %s is %q, want %q", loc, got[loc], state)
		}
	}

	var hz struct {
		Body struct {
			Cells []struct {
				State string `json:"state"`
			} `json:"cells"`
		} `json:"body"`
	}
	if err := json.Unmarshal(call(t, h.app.Handler(), http.MethodGet, "/api/v1/availability", h.cfg.SiteURL), &hz); err != nil || len(hz.Body.Cells) == 0 {
		t.Fatalf("Hetzner's board: %v", err)
	}
	for _, c := range hz.Body.Cells {
		if c.State != "in_stock" && c.State != "sold_out" {
			t.Errorf("a Hetzner cell is %q", c.State)
		}
	}
}

// OVHcloud's board arrives as rows under its three ranges, in the provider's
// own words, from the fixture alone. RISE-4 has no availability entry, so it
// has no row.
func TestOVHBoardGroups(t *testing.T) {
	ovh, url := newFakeOVH(t)
	h := startWith(t, []models.Watch{{ServerType: "cax21", Location: "fsn1"}}, withOVH(url), nil)
	ready(t, h)
	if !waitFor(t, 5*time.Second, func() bool { return ovh.count() >= 3 }) {
		t.Fatal("OVH was never polled twice")
	}
	var board struct {
		Body struct {
			Verdict struct {
				Headline string `json:"headline"`
			} `json:"verdict"`
			ProviderName string `json:"provider_name"`
			OrderLabel   string `json:"order_label"`
			PriceNote    string `json:"price_note"`
			AlertNote    string `json:"alert_note"`
			Groups       []struct {
				ID      string `json:"id"`
				Name    string `json:"name"`
				Summary string `json:"summary"`
				Priced  bool   `json:"priced"`
				Rows    []struct {
					Name        string   `json:"name"`
					Specs       string   `json:"specs"`
					Price       string   `json:"price"`
					Orderable   bool     `json:"orderable"`
					ServerTypes []string `json:"server_types"`
				} `json:"rows"`
			} `json:"groups"`
		} `json:"body"`
	}
	if !waitFor(t, 5*time.Second, func() bool {
		board.Body.Groups = nil
		raw := call(t, h.app.Handler(), http.MethodGet, "/api/v1/availability?provider=ovh", h.cfg.SiteURL)
		return json.Unmarshal(raw, &board) == nil && len(board.Body.Groups) > 0
	}) {
		t.Fatal("OVH's board never filled")
	}
	b := board.Body
	if b.ProviderName != "OVHcloud" || b.OrderLabel != "Order at OVHcloud" ||
		b.PriceNote != "The price includes Irish VAT. OVHcloud's one-off setup fee is not shown." ||
		b.AlertNote != "An alert means OVHcloud reports the advertised configuration deliverable within 24 hours." {
		t.Fatalf("keys %q %q %q %q", b.ProviderName, b.OrderLabel, b.PriceNote, b.AlertNote)
	}
	if b.Verdict.Headline != "3 of 4 servers are orderable right now." {
		t.Fatalf("verdict %q", b.Verdict.Headline)
	}
	type rowWant struct{ name, price string }
	want := map[string][]rowWant{
		"kimsufi":    {{"KS-1", "€20.90"}},
		"soyoustart": {{"SYS-5", ""}},
		"rise":       {{"RISE-STOR", "€202.94"}, {"RISE-8", "€233.69"}},
	}
	if len(b.Groups) != len(want) {
		t.Fatalf("groups %+v", b.Groups)
	}
	for _, g := range b.Groups {
		rows := want[g.ID]
		if len(g.Rows) != len(rows) || !g.Priced {
			t.Errorf("group %s: %+v", g.ID, g)
			continue
		}
		for i, r := range rows {
			if g.Rows[i].Name != r.name || (r.price != "" && g.Rows[i].Price != r.price) {
				t.Errorf("group %s row %d: %+v, want %+v", g.ID, i, g.Rows[i], r)
			}
		}
	}
	for _, g := range b.Groups {
		switch g.ID {
		case "kimsufi":
			r := g.Rows[0]
			if r.Specs != "Intel Xeon-D 1520 · 4 cores · 32 GB RAM · 4 TB disk" || !r.Orderable || len(r.ServerTypes) != 1 || r.ServerTypes[0] != "24sk102" {
				t.Errorf("KS-1 %+v", r)
			}
		case "rise":
			if !strings.HasSuffix(g.Rows[1].Specs, "960 GB disk") || g.Summary != "2 servers · 2 orderable" {
				t.Errorf("rise %+v", g)
			}
		}
	}
}
