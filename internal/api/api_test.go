package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/config"
	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/provider"
)

var now = time.Date(2026, 11, 11, 14, 0, 0, 0, time.UTC)

func pair(t, l string) availability.Pair {
	return availability.Pair{Provider: provider.Hetzner, ServerType: t, Location: l}
}

func testSnapshot() availability.Snapshot {
	return availability.Snapshot{
		CheckedAt: now.Add(-3 * time.Second),
		Provider:  provider.Hetzner,
		Prices:    provider.Prices{Currency: "EUR", Note: "The price excludes VAT."},
		Types: []provider.Product{
			{Name: "cax21", Cores: 4, MemoryGB: 8, DiskGB: 80, Architecture: "arm", CPUType: "shared", Category: "cost_optimized"},
			{Name: "cx23", Cores: 2, MemoryGB: 4, DiskGB: 40, Architecture: "x86"},
			{Name: "cpx11"}, // sold nowhere: no cell, so not on the board
		},
		Locations: []provider.Location{{Name: "fsn1", City: "Falkenstein", Country: "DE"}, {Name: "nbg1", City: "Nuremberg", Country: "DE"}, {Name: "ash", City: "Ashburn, VA", Country: "US"}},
		Cells: []availability.Cell{
			{Pair: pair("cax21", "fsn1"), Available: true, ChangedAt: now.Add(-5 * time.Minute), LastFellAt: now.Add(-30 * time.Minute), LastAvailableAt: now, PriceMonthly: "4.49"},
			{Pair: pair("cax21", "nbg1"), Available: false, ChangedAt: now.Add(-time.Hour), LastAvailableAt: now.Add(-2 * time.Hour)},
			{Pair: pair("cx23", "fsn1"), Available: false, ChangedAt: now.Add(-time.Hour)},
		},
	}
}

type fakeStats struct{}

func (fakeStats) TypeStats(context.Context, provider.ID, string, time.Time) ([]models.LocationStats, error) {
	return []models.LocationStats{{Location: "fsn1", TimesOrderable: 3, MedianWindowMinutes: 4}}, nil
}

func testConfig() *config.Config {
	return &config.Config{SiteURL: "https://serversnag.com", APIBaseURL: "https://api.serversnag.com",
		TelegramBotToken: "t", TelegramBotUsername: "ServerSnagBot",
		VAPIDPublicKey: "BPub", VAPIDPrivateKey: "priv", VAPIDSubject: "mailto:x@y.z"}
}

func testServer(t *testing.T, mutate func(*Deps)) http.Handler {
	t.Helper()
	d := Deps{Snapshot: snapshots, Stats: fakeStats{}, Cfg: testConfig(), Log: logger.NopPtr(), Now: func() time.Time { return now },
		Adapters: map[provider.ID]provider.Adapter{provider.Hetzner: hetznerAdapter}}
	if mutate != nil {
		mutate(&d)
	}
	return NewRouter(d)
}

func get(t *testing.T, h http.Handler, path string, hdr ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestVerdict(t *testing.T) {
	s := testSnapshot()
	v := Verdict(s, hetznerAdapter, now)
	if v.Headline != "CAX21 is back in Falkenstein." {
		t.Fatalf("recent comeback headline %q", v.Headline)
	}
	if v.Detail != "Hetzner reports 1 of 2 server types orderable somewhere. Checked 3s ago." {
		t.Fatalf("detail %q", v.Detail)
	}
	if v := Verdict(s, hetznerAdapter, now.Add(11*time.Minute)); v.Headline != "1 of 2 server types are orderable right now." {
		t.Fatalf("no recent comeback: %q", v.Headline)
	}
	s.Cells[0].Available = false
	if v := Verdict(s, hetznerAdapter, now); v.Headline != "Nothing is orderable right now." {
		t.Fatalf("none orderable: %q", v.Headline)
	}
	fresh := testSnapshot()
	fresh.Cells[0].LastFellAt = time.Time{} // first seen, never fell: not a comeback
	if v := Verdict(fresh, hetznerAdapter, now); v.Headline != "1 of 2 server types are orderable right now." {
		t.Fatalf("baseline is not a comeback: %q", v.Headline)
	}
	if v := Verdict(availability.Snapshot{}, hetznerAdapter, now); v.Headline != "Checking Hetzner now." {
		t.Fatalf("before first poll: %q", v.Headline)
	}
}

// OVHcloud counts the rows a person sees: two plan codes of one name are one.
func TestVerdictCountsRows(t *testing.T) {
	product := func(code, name, category string) provider.Product {
		return provider.Product{Name: code, Description: name, Category: category, Architecture: "x86", Cores: 4, MemoryGB: 32, DiskGB: 4000}
	}
	s := availability.Snapshot{
		CheckedAt: now.Add(-26 * time.Second),
		Provider:  provider.OVH,
		Types: []provider.Product{
			product("24sk102", "KS-1", "kimsufi"),
			product("24sk202", "KS-2", "kimsufi"), product("24sk202-sgp", "KS-2", "kimsufi"),
			product("24sys5", "SYS-5", "soyoustart"), product("24sys5-syd", "SYS-5", "soyoustart"),
		},
		Locations: ovhLocations("fra", "gra", "sgp"),
		Cells: []availability.Cell{
			ovhCell("24sk102", "fra", false, "20.90"),
			ovhCell("24sk202", "gra", false, "30"),
			ovhCell("24sk202-sgp", "sgp", true, "30"),
			ovhCell("24sys5", "gra", true, "40"),
			ovhCell("24sys5-syd", "sgp", true, "40"),
		},
	}
	v := Verdict(s, ovhAdapter, now)
	if v.Headline != "2 of 3 servers are orderable right now." {
		t.Fatalf("headline %q", v.Headline)
	}
	if v.Detail != "OVHcloud reports 2 of 3 servers orderable somewhere. Checked 26s ago." {
		t.Fatalf("detail %q", v.Detail)
	}
	s.Cells[0].Available, s.Cells[0].LastFellAt, s.Cells[0].ChangedAt = true, now.Add(-2*time.Minute), now.Add(-time.Minute)
	s.Locations[0].City = "Frankfurt"
	if v := Verdict(s, ovhAdapter, now); v.Headline != "KS-1 is back in Frankfurt." {
		t.Fatalf("comeback headline %q", v.Headline)
	}
	s.Cells[0].ServerType = "24sk202-sgp"
	s.Cells[0].Location = "fra"
	if v := Verdict(s, ovhAdapter, now); v.Headline != "KS-2 is back in Frankfurt." {
		t.Fatalf("a comeback names the row of the plan code: %q", v.Headline)
	}
}

func TestVerdictUnknown(t *testing.T) {
	stale := testSnapshot()
	stale.CheckedAt, stale.FreshUntil = now.Add(-2*time.Minute), now.Add(-time.Second)
	v := Verdict(stale, hetznerAdapter, now)
	if v.Headline != "Hetzner availability unknown, last checked 13:58 UTC." {
		t.Fatalf("stale headline %q", v.Headline)
	}
	if v.Detail != "Hetzner has not answered since. The board shows what it reported then." {
		t.Fatalf("stale detail %q", v.Detail)
	}
	stale.CheckedAt = now.Add(-26 * time.Hour)
	if v := Verdict(stale, hetznerAdapter, now); v.Headline != "Hetzner availability unknown, last checked 10 Nov 12:00 UTC." {
		t.Fatalf("a check over a day old needs its date: %q", v.Headline)
	}
	afterMidnight := time.Date(2026, 11, 11, 0, 45, 0, 0, time.UTC)
	stale.CheckedAt, stale.FreshUntil = time.Date(2026, 11, 10, 23, 50, 0, 0, time.UTC), afterMidnight.Add(-time.Minute)
	if v := Verdict(stale, hetznerAdapter, afterMidnight); v.Headline != "Hetzner availability unknown, last checked 10 Nov 23:50 UTC." {
		t.Fatalf("a check on another UTC day needs its date: %q", v.Headline)
	}
	never := availability.Snapshot{FreshUntil: now.Add(-time.Second)}
	if v := Verdict(never, hetznerAdapter, now); v.Headline != "Hetzner availability unknown." ||
		v.Detail != "No check of Hetzner has succeeded since ServerSnag started." {
		t.Fatalf("never checked since start: %+v", v)
	}
	starting := availability.Snapshot{FreshUntil: now.Add(time.Minute)}
	if v := Verdict(starting, hetznerAdapter, now); v.Headline != "Checking Hetzner now." {
		t.Fatalf("first poll still within its window: %q", v.Headline)
	}
}

func TestAvailabilityNewKeys(t *testing.T) {
	rec := get(t, testServer(t, nil), "/api/v1/availability")
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if _, nested := raw["BoardBody"]; nested {
		t.Fatalf("the embedded board must flatten: %s", rec.Body.String())
	}
	for _, k := range []string{"checked_at", "groups", "provider_name", "order_label", "price_note", "alert_note"} {
		if _, ok := raw[k]; !ok {
			t.Errorf("key %q missing at the top level", k)
		}
	}
	var a AvailabilityResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil {
		t.Fatal(err)
	}
	if a.ProviderName != "Hetzner" || a.OrderLabel != "Create in Hetzner Console" || a.PriceNote != "The price excludes VAT." || a.Currency != "EUR" || a.AlertNote != "" {
		t.Fatalf("keys %q %q %q %q", a.ProviderName, a.OrderLabel, a.PriceNote, a.AlertNote)
	}
	want := []GroupBody{{
		Priced:    true,
		Locations: []string{"fsn1", "nbg1"},
		Rows: []RowBody{
			{Name: "CAX21", Specs: "4 vCPU Arm64 · 8 GB RAM · 80 GB disk", Price: "€4.49", Orderable: true, ServerTypes: []string{"cax21"}},
			{Name: "CX23", Specs: "2 vCPU x86 · 4 GB RAM · 40 GB disk", ServerTypes: []string{"cx23"}},
		},
	}}
	if got, exp := marshal(t, a.Groups), marshal(t, want); got != exp {
		t.Fatalf("groups\n got %s\nwant %s", got, exp)
	}
	if len(a.Cells) != 3 {
		t.Fatalf("cells %d", len(a.Cells))
	}
	for _, c := range a.Cells {
		if c.State == "" {
			t.Errorf("cell %+v has no state", c)
		}
	}
}

// A stale board vouches for nothing: available cells are unconfirmed and no
// row is orderable, though each cell keeps its last known "available".
func TestStaleBoardStates(t *testing.T) {
	h := testServer(t, func(d *Deps) {
		d.Snapshot = func(provider.ID) availability.Snapshot {
			s := testSnapshot()
			s.FreshUntil = now.Add(-time.Second)
			s.Cells = s.Cells[:1]
			return s
		}
	})
	body := get(t, h, "/api/v1/availability").Body.String()
	if !strings.Contains(body, `"available":true`) || !strings.Contains(body, `"state":"unconfirmed"`) {
		t.Fatalf("cell %s", body)
	}
	if !strings.Contains(body, `"orderable":false`) || strings.Contains(body, `"orderable":true`) {
		t.Fatalf("row %s", body)
	}
}

func TestMeta(t *testing.T) {
	rec := get(t, testServer(t, nil), "/api/v1/meta")
	var m MetaResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || rec.Code != 200 {
		t.Fatalf("%d %v", rec.Code, err)
	}
	if m.TelegramBot != "ServerSnagBot" || m.VapidPublicKey != "BPub" || strings.Join(m.Channels, ",") != "telegram,webpush,ntfy,discord,slack,webhook" {
		t.Fatalf("meta %+v (email has no SMTP host, so it is off)", m)
	}
}

func TestAvailabilityShape(t *testing.T) {
	rec := get(t, testServer(t, nil), "/api/v1/availability")
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "public, max-age=1" {
		t.Fatalf("%d %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	var a AvailabilityResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil {
		t.Fatal(err)
	}
	if a.CheckedAt != "2026-11-11T13:59:57Z" || a.Verdict.Headline != "CAX21 is back in Falkenstein." {
		t.Fatalf("head %+v", a)
	}
	if len(a.ServerTypes) != 2 || a.ServerTypes[0].Name != "cax21" || a.ServerTypes[0].MemoryGB != 8 {
		t.Fatalf("types %+v (deprecated cpx11 excluded)", a.ServerTypes)
	}
	if len(a.Locations) != 2 || a.Locations[0].City != "Falkenstein" {
		t.Fatalf("locations %+v (only locations with cells)", a.Locations)
	}
	c := a.Cells[0]
	if c.ServerType != "cax21" || !c.Available || c.PriceMonthly != "4.49" || c.LastAvailableAt == nil || *c.LastAvailableAt != "2026-11-11T14:00:00Z" {
		t.Fatalf("cell %+v", c)
	}
	if a.Cells[2].LastAvailableAt != nil {
		t.Fatal("never-orderable cell must have null last_available_at")
	}
	if !strings.Contains(rec.Body.String(), `"stale":false`) {
		t.Fatal("stale must always be present")
	}
}

func TestAvailabilityStale(t *testing.T) {
	h := testServer(t, func(d *Deps) {
		d.Snapshot = func(provider.ID) availability.Snapshot {
			s := testSnapshot()
			s.FreshUntil = now.Add(-time.Second)
			return s
		}
	})
	var a AvailabilityResponse
	if err := json.Unmarshal(get(t, h, "/api/v1/availability").Body.Bytes(), &a); err != nil {
		t.Fatal(err)
	}
	if !a.Stale || !strings.HasPrefix(a.Verdict.Headline, "Hetzner availability unknown") {
		t.Fatalf("stale %v headline %q", a.Stale, a.Verdict.Headline)
	}
	if c := a.Cells[0]; c.ServerType != "cax21" || c.Location != "fsn1" || !c.Available {
		t.Fatalf("a stale board keeps the last known state: %+v", c)
	}
}

func TestServerType(t *testing.T) {
	h := testServer(t, nil)
	if rec := get(t, h, "/api/v1/server-types/nope"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown type %d", rec.Code)
	}
	rec := get(t, h, "/api/v1/server-types/cax21")
	var st ServerTypeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || rec.Code != 200 {
		t.Fatalf("%d %v", rec.Code, err)
	}
	if st.ServerType.Name != "cax21" || len(st.Cells) != 2 || len(st.Stats) != 1 || st.Stats[0].TimesOrderable != 3 {
		t.Fatalf("type %+v", st)
	}
	if st.CheckedAt != "2026-11-11T13:59:57Z" || st.Stale {
		t.Fatalf("checked_at %q stale %v", st.CheckedAt, st.Stale)
	}
}

func TestCORS(t *testing.T) {
	h := testServer(t, nil)
	if rec := get(t, h, "/api/v1/meta", "Origin", "https://evil.example"); rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("foreign origin allowed")
	}
	if rec := get(t, h, "/api/v1/meta", "Origin", "https://serversnag.com"); rec.Header().Get("Access-Control-Allow-Origin") != "https://serversnag.com" {
		t.Fatal("site origin not allowed")
	}
}

func TestSecurityHeaders(t *testing.T) {
	rec := get(t, testServer(t, nil), "/api/v1/meta")
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("headers %+v", rec.Header())
	}
}

func TestUnknownRouteIsJSON404(t *testing.T) {
	rec := get(t, testServer(t, nil), "/api/v1/nope")
	if rec.Code != 404 || !strings.Contains(rec.Body.String(), `"code":"not_found"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

// Arm64 types lead the board (the audience comes for CAX), then names in order.
func TestAvailabilityOrdersArmFirst(t *testing.T) {
	s := testSnapshot()
	s.Types = []provider.Product{{Name: "cx23", Architecture: "x86"}, {Name: "cax21", Architecture: "arm"}, {Name: "ccx13", Architecture: "x86"}, {Name: "cax11", Architecture: "arm"}}
	for _, ty := range []string{"cx23", "cax11", "ccx13"} {
		s.Cells = append(s.Cells, availability.Cell{Pair: pair(ty, "fsn1")})
	}
	var got []string
	for _, ty := range AvailabilityBody(s, hetznerAdapter, now).ServerTypes {
		got = append(got, ty.Name)
	}
	if want := "cax11 cax21 ccx13 cx23"; strings.Join(got, " ") != want {
		t.Fatalf("order %v, want %s", got, want)
	}
}
