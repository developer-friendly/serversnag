package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestHandler(t *testing.T) {
	h := newHandler(fstest.MapFS{
		"index.html":       {Data: []byte("home")},
		"ovh/index.html":   {Data: []byte("ovh")},
		"404.html":         {Data: []byte("lost")},
		"assets/app-1.js":  {Data: []byte("js")},
		"icons/readme.txt": {Data: []byte("x")},
	})
	for _, tc := range []struct {
		path  string
		code  int
		body  string
		cache string
	}{
		{"/", 200, "home", "no-cache"},
		{"/ovh/", 200, "ovh", "no-cache"},
		{"/assets/app-1.js", 200, "js", "public, max-age=31536000, immutable"},
		{"/nope/", 404, "lost", "no-cache"},
		{"/assets/", 404, "lost", "no-cache"}, // a directory with no index is not listed
		{"/../web.go", 404, "lost", "no-cache"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != tc.code || !strings.Contains(rec.Body.String(), tc.body) || rec.Header().Get("Cache-Control") != tc.cache {
			t.Errorf("%s: got %d %q cache=%q, want %d %q cache=%q", tc.path, rec.Code, rec.Body.String(), rec.Header().Get("Cache-Control"), tc.code, tc.body, tc.cache)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: no nosniff header", tc.path)
		}
	}
}

func TestHandlerIsNilWithoutTheSite(t *testing.T) {
	if site == nil && Handler() != nil {
		t.Fatal("Handler() must be nil in a build without the site")
	}
}
