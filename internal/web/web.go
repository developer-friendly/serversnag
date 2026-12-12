// Package web serves the site from the binary. Only a build with the webui
// tag carries it (the container image does); the release binaries stay
// API-only, for a deployment that hosts the site elsewhere.
package web

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// Handler serves the embedded site, or is nil in a build without it.
func Handler() http.Handler {
	if site == nil {
		return nil
	}
	return newHandler(site)
}

// newHandler serves a pre-rendered site: a file as it is, a directory through
// its index.html, and anything else as 404.html with a 404 status.
func newHandler(site fs.FS) http.Handler {
	files := http.FileServerFS(site)
	missing, err := fs.ReadFile(site, "404.html")
	if err != nil {
		missing = []byte("Not found\n")
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if !servable(site, name) {
			h.Set("Content-Type", "text/html; charset=utf-8")
			h.Set("Cache-Control", "no-cache")
			w.WriteHeader(http.StatusNotFound)
			if r.Method != http.MethodHead {
				w.Write(missing) //nolint:errcheck // a failed write means the client has gone
			}
			return
		}
		// Vite names these by content hash; everything else may change with a release.
		if strings.HasPrefix(name, "assets/") || strings.HasPrefix(name, "fonts/") {
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			h.Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}

func servable(site fs.FS, name string) bool {
	if name == "" {
		name = "."
	}
	st, err := fs.Stat(site, name)
	if err != nil {
		return false
	}
	if !st.IsDir() {
		return true
	}
	_, err = fs.Stat(site, path.Join(name, "index.html"))
	return err == nil
}
