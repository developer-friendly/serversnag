package hcloud

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func serve(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return New("secret-token", WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))
}

func TestServerTypesParsesFixture(t *testing.T) {
	body := fixture(t, "server_types.json")
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) { w.Write(body) })
	types, _, err := c.ServerTypes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(types) != 26 {
		t.Fatalf("got %d types, want 26", len(types))
	}
	var cax21 *ServerType
	for i := range types {
		if types[i].Name == "cax21" {
			cax21 = &types[i]
		}
	}
	if cax21 == nil {
		t.Fatal("cax21 missing")
	}
	if cax21.Cores != 4 || cax21.Memory != 8 || cax21.Disk != 80 || cax21.Architecture != "arm" {
		t.Fatalf("cax21 specs wrong: %+v", cax21)
	}
	if len(cax21.Locations) != 3 || cax21.Locations[0].Name != "fsn1" {
		t.Fatalf("cax21 locations wrong: %+v", cax21.Locations)
	}
	if len(cax21.Prices) == 0 || cax21.Prices[0].PriceMonthly.Gross == "" {
		t.Fatalf("cax21 prices missing: %+v", cax21.Prices)
	}
	var deprecated int
	for _, st := range types {
		for _, l := range st.Locations {
			if l.Deprecation != nil {
				deprecated++
			}
		}
	}
	if deprecated == 0 {
		t.Fatal("fixture has deprecated locations; none parsed")
	}
}

func TestServerTypesFollowsPagination(t *testing.T) {
	var pages []string
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		pages = append(pages, r.URL.Query().Get("page"))
		if r.URL.Query().Get("per_page") != "50" {
			t.Errorf("per_page = %q", r.URL.Query().Get("per_page"))
		}
		switch r.URL.Query().Get("page") {
		case "1":
			w.Write([]byte(`{"server_types":[{"name":"a","locations":[]}],"meta":{"pagination":{"next_page":2}}}`))
		default:
			w.Write([]byte(`{"server_types":[{"name":"b","locations":[]}],"meta":{"pagination":{"next_page":null}}}`))
		}
	})
	types, _, err := c.ServerTypes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(types) != 2 || types[1].Name != "b" || strings.Join(pages, ",") != "1,2" {
		t.Fatalf("types %+v pages %v", types, pages)
	}
}

func TestServerTypesPage2Fails(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			w.Write([]byte(`{"server_types":[{"name":"a","locations":[]}],"meta":{"pagination":{"next_page":2}}}`))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	})
	types, _, err := c.ServerTypes(context.Background())
	if err == nil || types != nil {
		t.Fatalf("want error and no types, got %v, %+v", err, types)
	}
}

func TestServerTypesRateLimitHeaders(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("RateLimit-Limit", "3600")
		w.Header().Set("RateLimit-Remaining", "1234")
		w.Header().Set("RateLimit-Reset", "1794331704")
		w.Write([]byte(`{"server_types":[{"name":"a","locations":[]}]}`))
	})
	_, rl, err := c.ServerTypes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rl.Limit != 3600 || rl.Remaining != 1234 || !rl.Reset.Equal(time.Unix(1794331704, 0)) {
		t.Fatalf("rate limit %+v", rl)
	}
}

func TestServerTypes429(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("RateLimit-Reset", "1794331704")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	_, _, err := c.ServerTypes(context.Background())
	var rle *RateLimitedError
	if !errors.As(err, &rle) || !rle.Reset.Equal(time.Unix(1794331704, 0)) {
		t.Fatalf("got %v", err)
	}
}

func TestServerTypes429NoReset(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) })
	_, _, err := c.ServerTypes(context.Background())
	var rle *RateLimitedError
	if !errors.As(err, &rle) || !rle.Reset.IsZero() {
		t.Fatalf("got %v", err)
	}
}

func TestServerTypesEmpty(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"server_types":[]}`)) })
	if _, _, err := c.ServerTypes(context.Background()); !errors.Is(err, ErrEmptyResponse) {
		t.Fatalf("got %v", err)
	}
}

func TestServerTypesSendsBearer(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-token" {
			t.Errorf("auth header %q", r.Header.Get("Authorization"))
		}
		w.Write([]byte(`{"server_types":[{"name":"a","locations":[]}]}`))
	})
	if _, _, err := c.ServerTypes(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestErrorHidesToken(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":{"code":"unauthorized"}}`))
	})
	_, _, err := c.ServerTypes(context.Background())
	if err == nil || strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("got %v", err)
	}
}

func TestLocations(t *testing.T) {
	body := fixture(t, "locations.json")
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/locations" {
			t.Errorf("path %q", r.URL.Path)
		}
		w.Write(body)
	})
	locs, err := c.Locations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var fsn1 *Location
	for i := range locs {
		if locs[i].Name == "fsn1" {
			fsn1 = &locs[i]
		}
	}
	if fsn1 == nil || fsn1.City != "Falkenstein" || fsn1.Country != "DE" {
		t.Fatalf("fsn1 %+v", fsn1)
	}
}

func TestPricingParsesFixture(t *testing.T) {
	body := fixture(t, "pricing.json")
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/pricing" {
			t.Errorf("path %q", r.URL.Path)
		}
		w.Write(body)
	})
	p, err := c.Pricing(context.Background())
	if err != nil || p != (Pricing{Currency: "EUR", VATRate: "19.00"}) {
		t.Fatalf("pricing %+v, %v", p, err)
	}
	down := serve(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	if _, err := down.Pricing(context.Background()); err == nil {
		t.Fatal("a failed answer must be an error")
	}
}
