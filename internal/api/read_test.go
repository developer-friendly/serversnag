package api

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/provider"
)

func TestServerTypeCells(t *testing.T) {
	body := AvailabilityBody(testSnapshot(), hetznerAdapter, now).BoardBody
	resp, ok := ServerTypeCells(body, "cax21")
	if !ok || resp.ServerType.Name != "cax21" || resp.Cells == nil || len(resp.Cells) != 2 {
		t.Fatalf("cax21: ok=%v %+v", ok, resp)
	}
	locs := []string{resp.Cells[0].Location, resp.Cells[1].Location}
	if !slices.Contains(locs, "fsn1") || !slices.Contains(locs, "nbg1") {
		t.Fatalf("cells %v", locs)
	}
	if _, ok := ServerTypeCells(body, "nope"); ok {
		t.Fatal("nope found")
	}
}

func TestValidateWatchesExported(t *testing.T) {
	adapters := map[provider.ID]provider.Adapter{provider.Hetzner: hetznerAdapter}
	got, msg, code := ValidateWatches(snapshots, adapters,
		[]models.Watch{{ServerType: " CAX21 ", Location: "FSN1"}, {ServerType: "cax21", Location: "fsn1", Provider: "hetzner"}}, nil)
	want := []models.Watch{{Provider: "hetzner", ServerType: "cax21", Location: "fsn1"}}
	if code != "" || msg != "" || !slices.Equal(got, want) {
		t.Fatalf("got %+v %q %q", got, msg, code)
	}
	if MaxWatches != 50 {
		t.Fatal("MaxWatches")
	}
}

func TestNewRateLimit(t *testing.T) {
	h := NewRateLimit(3, time.Minute)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	hit := func(ip string) int {
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.Header.Set("CF-Connecting-IP", ip)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for i := 1; i <= 3; i++ {
		if c := hit("203.0.113.7"); c != http.StatusNoContent {
			t.Fatalf("request %d got %d", i, c)
		}
	}
	if c := hit("203.0.113.7"); c != http.StatusTooManyRequests {
		t.Fatalf("4th got %d", c)
	}
	if c := hit("203.0.113.8"); c != http.StatusNoContent {
		t.Fatalf("other IP got %d", c)
	}
}

func TestProvidersBody(t *testing.T) {
	resp := ProvidersBody(snapshots, bothAdapters())
	if len(resp.Providers) != 2 || resp.Providers[0].ID != "elsewhere" || resp.Providers[1].ID != "hetzner" || resp.Providers[1].ServerTypes != 2 {
		t.Fatalf("%+v", resp)
	}
}
