package mcp

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/httperr"
	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/provider"
	"github.com/developer-friendly/serversnag/internal/provider/hetzner"
)

const mcpHost = "mcp.serversnag.com"

const initBody = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`

// restHits counts what Mount forwarded; it answers like the real router does for an unknown path.
type restHits struct{ n int }

func (r *restHits) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	r.n++
	httperr.NotFound(w)
}

func mountServer(t *testing.T, host string, rate int, rest http.Handler) *httptest.Server {
	t.Helper()
	d := Deps{
		Snapshot: func(id provider.ID) availability.Snapshot { return snapOf(id, fixtureSpecs()...) },
		Adapters: map[provider.ID]provider.Adapter{provider.Hetzner: hetzner.New(nil, logger.NopPtr())},
		Stats:    fakeStats{}, Cfg: testCfg(), Now: func() time.Time { return now }, Log: logger.NopPtr(), Version: "test",
	}
	srv := httptest.NewServer(Mount(host, rate, d, rest))
	t.Cleanup(srv.Close)
	return srv
}

func do(t *testing.T, srv *httptest.Server, method, path, host, body string, hdr map[string]string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	noErr(t, err)
	req.Host = host
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	noErr(t, err)
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	noErr(t, err)
	return resp, string(b)
}

func TestMountServesMCPHost(t *testing.T) {
	srv := mountServer(t, mcpHost, 600, &restHits{})
	resp, body := do(t, srv, "POST", "/mcp", mcpHost, initBody, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content type %q", ct)
	}
	if resp.Header.Get("Mcp-Session-Id") != "" {
		t.Fatal("stateless server issued a session id")
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("headers %v", resp.Header)
	}
}

func TestMountHostNormalization(t *testing.T) {
	srv := mountServer(t, mcpHost, 600, &restHits{})
	for _, h := range []string{"MCP.Serversnag.com:443", "mcp.serversnag.com.", "mcp.serversnag.com:80"} {
		if resp, body := do(t, srv, "POST", "/mcp", h, initBody, nil); resp.StatusCode != 200 {
			t.Errorf("Host %q: %d %s", h, resp.StatusCode, body)
		}
	}
}

func TestMountHostKeepsExplicitPort(t *testing.T) {
	rest := &restHits{}
	srv := mountServer(t, "localhost:4174", 600, rest)
	if resp, body := do(t, srv, "POST", "/mcp", "localhost:4174", initBody, nil); resp.StatusCode != 200 {
		t.Fatalf("MCP port: %d %s", resp.StatusCode, body)
	}
	if rest.n != 0 {
		t.Fatal("MCP port reached rest")
	}
	do(t, srv, "POST", "/mcp", "localhost:8080", initBody, nil)
	do(t, srv, "GET", "/api/v1/meta", "localhost", "", nil)
	if rest.n != 2 {
		t.Fatalf("other localhost ports forwarded %d times, want 2", rest.n)
	}
}

func TestMountOtherHostsGetNoMCP(t *testing.T) {
	rest := &restHits{}
	srv := mountServer(t, mcpHost, 600, rest)
	for _, h := range []string{"serversnag.com", "api.serversnag.com"} {
		resp, body := do(t, srv, "POST", "/mcp", h, initBody, nil)
		if resp.StatusCode != 404 || !strings.Contains(body, `"not_found"`) {
			t.Errorf("Host %s: %d %s", h, resp.StatusCode, body)
		}
	}
	if rest.n != 2 {
		t.Fatalf("rest reached %d times, want 2 (MCP handler must not answer other hosts)", rest.n)
	}
	for _, p := range []string{"/api/v1/availability", "/healthz", "/mcp/x", "/"} {
		resp, body := do(t, srv, "GET", p, mcpHost, "", nil)
		if resp.StatusCode != 404 || !strings.Contains(body, `"not_found"`) {
			t.Errorf("%s on the MCP host: %d %s", p, resp.StatusCode, body)
		}
	}
	if rest.n != 2 {
		t.Fatal("the MCP host forwarded a path to rest")
	}
}

func TestMountOffWhenHostEmpty(t *testing.T) {
	rest := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	srv := mountServer(t, "", 600, rest)
	if resp, _ := do(t, srv, "POST", "/mcp", mcpHost, initBody, nil); resp.StatusCode != http.StatusTeapot {
		t.Fatalf("status %d, want the rest handler's 418", resp.StatusCode)
	}
}

func TestMountGetNotAllowed(t *testing.T) {
	srv := mountServer(t, mcpHost, 600, &restHits{})
	for _, m := range []string{"GET", "DELETE"} {
		if resp, _ := do(t, srv, m, "/mcp", mcpHost, "", nil); resp.StatusCode != 405 {
			t.Errorf("%s: status %d, want 405", m, resp.StatusCode)
		}
	}
}

func TestMountRateLimit(t *testing.T) {
	rest := &restHits{}
	srv := mountServer(t, mcpHost, 3, rest)
	a := map[string]string{"CF-Connecting-IP": "203.0.113.7"}
	for i := range 3 {
		if resp, body := do(t, srv, "POST", "/mcp", mcpHost, initBody, a); resp.StatusCode != 200 {
			t.Fatalf("request %d: %d %s", i, resp.StatusCode, body)
		}
	}
	resp, body := do(t, srv, "POST", "/mcp", mcpHost, initBody, a)
	if resp.StatusCode != 429 || !strings.Contains(body, `"rate_limited"`) {
		t.Fatalf("4th: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, srv, "POST", "/mcp", mcpHost, initBody, map[string]string{"CF-Connecting-IP": "203.0.113.8"}); resp.StatusCode != 200 {
		t.Fatalf("other IP: %d %s", resp.StatusCode, body)
	}
	for range 5 {
		do(t, srv, "GET", "/api/v1/meta", "serversnag.com", "", a)
	}
	if rest.n != 5 {
		t.Fatalf("rest throttled by the MCP bucket: %d of 5 reached it", rest.n)
	}
}

func TestMountBodyCap(t *testing.T) {
	srv := mountServer(t, mcpHost, 600, &restHits{})
	big := `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"pad":"` + strings.Repeat("a", 70<<10) + `"}}`
	if resp, _ := do(t, srv, "POST", "/mcp", mcpHost, big, nil); resp.StatusCode < 400 {
		t.Fatalf("70 KiB body: status %d", resp.StatusCode)
	}
}

func TestMountForeignOriginAllowed(t *testing.T) {
	srv := mountServer(t, mcpHost, 600, &restHits{})
	if resp, body := do(t, srv, "POST", "/mcp", mcpHost, initBody, map[string]string{"Origin": "https://evil.example"}); resp.StatusCode != 200 {
		t.Fatalf("foreign origin: %d %s", resp.StatusCode, body)
	}
}

type noIn struct{}

func TestPanickingToolIsIsolated(t *testing.T) {
	d := Deps{Snapshot: func(id provider.ID) availability.Snapshot { return snapOf(id, fixtureSpecs()...) },
		Adapters: map[provider.ID]provider.Adapter{provider.Hetzner: hetzner.New(nil, logger.NopPtr())},
		Stats:    fakeStats{}, Cfg: testCfg(), Log: logger.NopPtr(), Version: "test"}
	s := NewServer(d)
	sdk.AddTool(s, &sdk.Tool{Name: "boom", Description: "panics"}, func(context.Context, *sdk.CallToolRequest, noIn) (*sdk.CallToolResult, any, error) {
		panic("boom")
	})
	ct, st := sdk.NewInMemoryTransports()
	_, err := s.Connect(t.Context(), st, nil)
	noErr(t, err)
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), ct, nil)
	noErr(t, err)
	if _, err := cs.CallTool(t.Context(), &sdk.CallToolParams{Name: "boom", Arguments: map[string]any{}}); err == nil || strings.Contains(err.Error(), "goroutine") {
		t.Fatalf("want a plain internal error, got %v", err)
	}
	// Now is nil in d: the next call also proves the default clock.
	if res, err := cs.CallTool(t.Context(), &sdk.CallToolParams{Name: "get_availability", Arguments: map[string]any{}}); err != nil || res.IsError {
		t.Fatalf("server stopped answering: %v", err)
	}
}
