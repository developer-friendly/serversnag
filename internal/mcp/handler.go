package mcp

import (
	"net"
	"net/http"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/developer-friendly/serversnag/internal/api"
	"github.com/developer-friendly/serversnag/internal/httperr"
)

const (
	mcpPath      = "/mcp"
	maxBodyBytes = 64 << 10
)

// Mount serves the MCP endpoint on mcpHost and everything else through rest.
// An empty mcpHost means MCP is off: rest is returned unchanged.
//
// The Host gate is exact (see normalizeHost), so it replaces the SDK's own
// localhost protection: that one answers 403 to any non-loopback Host on a
// loopback listener, and this app listens on 127.0.0.1 behind the edge proxy,
// which forwards Host: mcp.serversnag.com. No Origin list: a browser page on
// any origin may call an anonymous, read-only endpoint.
func Mount(mcpHost string, ratePerMinute int, d Deps, rest http.Handler) http.Handler {
	if mcpHost == "" {
		return rest
	}
	server := NewServer(d)
	transport := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, &sdk.StreamableHTTPOptions{
		Stateless:                    true,
		JSONResponse:                 true,
		PropagateRequestCancellation: true,
		MaxRequestBodyBytes:          maxBodyBytes,
		DisableLocalhostProtection:   true,
	})
	served := api.NewRateLimit(ratePerMinute, time.Minute)(withHeaders(transport))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if normalizeHost(r.Host) != mcpHost {
			rest.ServeHTTP(w, r)
			return
		}
		if r.URL.Path != mcpPath {
			httperr.NotFound(w)
			return
		}
		served.ServeHTTP(w, r)
	})
}

// withHeaders sets the response headers after the SDK has set its own: the
// transport writes Cache-Control: no-cache, which a proxy may still store.
func withHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&headerWriter{ResponseWriter: w}, r)
	})
}

type headerWriter struct {
	http.ResponseWriter
	sent bool
}

func (w *headerWriter) stamp() {
	if w.sent {
		return
	}
	w.sent = true
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
}

func (w *headerWriter) WriteHeader(code int) {
	w.stamp()
	w.ResponseWriter.WriteHeader(code)
}

func (w *headerWriter) Write(b []byte) (int, error) {
	w.stamp()
	return w.ResponseWriter.Write(b)
}

func (w *headerWriter) Flush() {
	w.stamp()
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *headerWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// normalizeHost puts a request Host in the form config.MCPHost has: lowercased,
// trailing dot trimmed, ":port" kept unless it is the 80/443 default.
func normalizeHost(hostport string) string {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		host, port = strings.Trim(hostport, "[]"), ""
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if port == "" || port == "80" || port == "443" {
		return host
	}
	return net.JoinHostPort(host, port)
}
