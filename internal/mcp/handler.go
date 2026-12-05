package mcp

import (
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/developer-friendly/serversnag/internal/api"
	"github.com/developer-friendly/serversnag/internal/httperr"
)

const (
	mcpPath      = "/mcp"
	maxBodyBytes = 64 << 10
	// maxInFlight caps the MCP requests answered at once: the per-address rate
	// limit alone still admits a burst from many addresses.
	maxInFlight = 16
	// busyRetryAfter is the Retry-After, in seconds, of a 503 when all slots
	// are taken; a request holds one for milliseconds.
	busyRetryAfter = "5"
)

// Mount serves the MCP endpoint on mcpHost and everything else through rest.
// An empty mcpHost means MCP is off: rest is returned unchanged.
//
// The Host gate is exact (see normalizeHost), so it replaces the SDK's own
// localhost protection: that one answers 403 to any non-loopback Host on a
// loopback listener, and this app listens on 127.0.0.1 behind the edge proxy,
// which forwards Host: mcp.serversnag.com. No Origin rejection either: the
// endpoint is anonymous and read-only, and it sends no CORS headers, so a page
// on another origin cannot read its replies.
//
// A request passes, in order: the status counter and response headers, the
// per-address rate limit, the batch refusal, the in-flight cap, then the SDK.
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
	served := withHeaders(api.NewRateLimit(ratePerMinute, time.Minute)(refuseBatches(limitInFlight(maxInFlight, transport))))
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

// refuseBatches answers a JSON-RPC batch with 400 before the SDK sees it. The
// SDK still runs batches under protocol 2025-03-26, which it assumes when
// Mcp-Protocol-Version is absent, and JSONResponse buffers every reply: one
// 64 KiB body could run hundreds of tool calls and return megabytes for one
// rate-limit token.
func refuseBatches(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			next.ServeHTTP(w, r)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
		if err != nil {
			if _, tooBig := errors.AsType[*http.MaxBytesError](err); tooBig {
				writeRPCError(w, http.StatusRequestEntityTooLarge, "request body too large")
				return
			}
			writeRPCError(w, http.StatusBadRequest, "request body could not be read")
			return
		}
		if t := bytes.TrimLeft(body, " \t\r\n"); len(t) > 0 && t[0] == '[' {
			writeRPCError(w, http.StatusBadRequest, "batch requests are not supported")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		next.ServeHTTP(w, r)
	})
}

// rpcError answers a request refused before the SDK read it, so its id is
// always null.
type rpcError struct {
	JSONRPC string        `json:"jsonrpc"`
	ID      *int64        `json:"id"`
	Error   rpcErrorField `json:"error"`
}

// rpcErrorField is the error member of an rpcError.
type rpcErrorField struct {
	Code    int64  `json:"code"`
	Message string `json:"message"`
}

func writeRPCError(w http.ResponseWriter, status int, msg string) {
	httperr.WriteBody(w, status, rpcError{JSONRPC: "2.0", Error: rpcErrorField{Code: jsonrpc.CodeInvalidRequest, Message: msg}})
}

// limitInFlight answers 503 while n requests are being served.
func limitInFlight(n int, next http.Handler) http.Handler {
	slots := make(chan struct{}, n)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
			next.ServeHTTP(w, r)
		default:
			w.Header().Set("Retry-After", busyRetryAfter)
			httperr.WriteError(w, http.StatusServiceUnavailable, httperr.MsgBusy, httperr.CodeUnavailable)
		}
	})
}

// withHeaders sets the response headers after the handlers have set theirs
// (the SDK writes Cache-Control: no-cache, which a proxy may still store) and
// counts the request by status.
func withHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hw := &headerWriter{ResponseWriter: w}
		next.ServeHTTP(hw, r)
		requests.WithLabelValues(statusClass(hw.code)).Inc()
	})
}

type headerWriter struct {
	http.ResponseWriter
	code int
}

func (w *headerWriter) stamp(code int) {
	if w.code != 0 {
		return
	}
	w.code = code
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
}

func (w *headerWriter) WriteHeader(code int) {
	w.stamp(code)
	w.ResponseWriter.WriteHeader(code)
}

func (w *headerWriter) Write(b []byte) (int, error) {
	w.stamp(http.StatusOK)
	return w.ResponseWriter.Write(b)
}

func (w *headerWriter) Flush() {
	w.stamp(http.StatusOK)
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
