package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// With the site in the build, the API keeps every path it owns and anything
// under /api/ stays JSON; the site gets the rest.
func TestSiteFallback(t *testing.T) {
	site := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>site</html>")) })
	h := testServer(t, func(d *Deps) { d.Web = site })
	for _, tc := range []struct {
		method, path string
		code         int
		json         bool
	}{
		{http.MethodGet, "/", http.StatusOK, false},
		{http.MethodGet, "/ovh/", http.StatusOK, false},
		{http.MethodGet, "/api/v1/meta", http.StatusOK, true},
		{http.MethodGet, "/api/v1/nope", http.StatusNotFound, true},
		{http.MethodGet, "/api/nope", http.StatusNotFound, true},
		{http.MethodPost, "/ovh/", http.StatusNotFound, true},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		isJSON := strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json")
		if rec.Code != tc.code || isJSON != tc.json {
			t.Errorf("%s %s: got %d json=%v, want %d json=%v", tc.method, tc.path, rec.Code, isJSON, tc.code, tc.json)
		}
	}
}

// Without TRUST_CF_CONNECTING_IP the header is dropped, so two "addresses" a
// client names for itself share the one bucket of its socket address.
func TestDropClientIPHeader(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := DropClientIPHeader(NewRateLimit(1, time.Minute)(ok))
	hit := func(ip string) int {
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.Header.Set("CF-Connecting-IP", ip)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if c := hit("203.0.113.7"); c != http.StatusNoContent {
		t.Fatalf("first got %d", c)
	}
	if c := hit("203.0.113.8"); c != http.StatusTooManyRequests {
		t.Fatalf("a second claimed address got %d, want 429", c)
	}
}
