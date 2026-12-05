package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRateLimitPerIP(t *testing.T) {
	l := newLimiter(10)
	h := l.middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	hit := func(ip string) int {
		req := httptest.NewRequest(http.MethodPost, "/x", nil)
		req.Header.Set("CF-Connecting-IP", ip)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for i := 0; i < 10; i++ {
		if c := hit("203.0.113.7"); c != http.StatusNoContent {
			t.Fatalf("request %d got %d", i+1, c)
		}
	}
	if c := hit("203.0.113.7"); c != http.StatusTooManyRequests {
		t.Fatalf("11th got %d", c)
	}
	if c := hit("203.0.113.8"); c != http.StatusNoContent {
		t.Fatalf("other IP got %d", c)
	}
}

func TestRateKeyIPv6Slash64(t *testing.T) {
	if RateKey("2001:db8:1:2::1") != RateKey("2001:db8:1:2:ffff::9") {
		t.Fatal("same /64 must share a key")
	}
	if RateKey("2001:db8:1:2::1") == RateKey("2001:db8:1:3::1") {
		t.Fatal("different /64s must not share")
	}
	if RateKey("203.0.113.7") != "203.0.113.7" {
		t.Fatal("ipv4 unchanged")
	}
}

func TestClientIP(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "10.0.0.1:5555"
	if ClientIP(req) != "10.0.0.1" {
		t.Fatal("remote addr fallback")
	}
	req.Header.Set("CF-Connecting-IP", "198.51.100.4")
	if ClientIP(req) != "198.51.100.4" {
		t.Fatal("cloudflare header")
	}
	req.Header.Set("CF-Connecting-IP", "not an ip")
	if ClientIP(req) != "10.0.0.1" {
		t.Fatal("garbage header must fall back")
	}
}

func TestBucketsEvicted(t *testing.T) {
	l := newLimiter(10)
	t0 := time.Now()
	l.allowAt("a", t0)
	l.allowAt("b", t0.Add(50*time.Minute))
	l.allowAt("c", t0.Add(61*time.Minute)) // sweep runs: a idle > 1h
	if _, ok := l.buckets["a"]; ok {
		t.Fatal("idle bucket kept")
	}
	if _, ok := l.buckets["b"]; !ok {
		t.Fatal("recent bucket dropped")
	}
}

func TestBodyLimit(t *testing.T) {
	type in struct {
		X string `json:"x"`
	}
	h := bodyLimit(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var v in
		if !decodeJSON(w, r, &v) {
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	big := `{"x":"` + strings.Repeat("a", 17<<10) + `"}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(big)))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "bad_request") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"x":"ok"}`)))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("small body %d", rec.Code)
	}
}

// The read routes share one budget per address: 120 at once, refilled at 2 a
// second, so the first 120 always pass and a tight loop soon gets 429.
func TestReadRoutesRateLimited(t *testing.T) {
	h := testServer(t, nil)
	first429 := 0
	for i := 1; i <= 200 && first429 == 0; i++ {
		path := "/api/v1/availability"
		if i%2 == 0 {
			path = "/api/v1/providers"
		}
		if c := get(t, h, path, "CF-Connecting-IP", "203.0.113.9").Code; c == http.StatusTooManyRequests {
			first429 = i
		} else if c != http.StatusOK {
			t.Fatalf("request %d got %d", i, c)
		}
	}
	if first429 <= 120 {
		t.Fatalf("first 429 at request %d (0: none in 200), want after 120", first429)
	}
	if c := get(t, h, "/api/v1/availability", "CF-Connecting-IP", "203.0.113.10").Code; c != http.StatusOK {
		t.Fatalf("other address got %d", c)
	}
}
