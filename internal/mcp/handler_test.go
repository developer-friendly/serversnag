package mcp

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/prometheus/client_golang/prometheus/testutil"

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

func mountServer(t *testing.T, host string, rate int, rest http.Handler, mutate ...func(*Deps)) *httptest.Server {
	t.Helper()
	d := Deps{
		Snapshot: func(id provider.ID) availability.Snapshot { return snapOf(id, fixtureSpecs()...) },
		Adapters: map[provider.ID]provider.Adapter{provider.Hetzner: hetzner.New(nil, logger.NopPtr())},
		Stats:    fakeStats{}, Cfg: testCfg(), Now: func() time.Time { return now }, Log: logger.NopPtr(), Version: "test",
	}
	for _, m := range mutate {
		m(&d)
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
	if resp, body := do(t, srv, "POST", "/mcp", mcpHost, big, nil); resp.StatusCode != http.StatusRequestEntityTooLarge || !strings.Contains(body, `"code":-32600`) {
		t.Fatalf("70 KiB body: %d %s", resp.StatusCode, body)
	}
}

const callAvailability = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_availability","arguments":{"only_available":false}}}`

// countSnapshots counts the tool calls that reached the board.
func countSnapshots(n *atomic.Int64) func(*Deps) {
	return func(d *Deps) {
		d.Snapshot = func(id provider.ID) availability.Snapshot {
			n.Add(1)
			return snapOf(id, fixtureSpecs()...)
		}
	}
}

func TestMountRefusesBatches(t *testing.T) {
	var calls atomic.Int64
	srv := mountServer(t, mcpHost, 600, &restHits{}, countSnapshots(&calls))
	const want = `{"jsonrpc":"2.0","id":null,"error":{"code":-32600,"message":"batch requests are not supported"}}`
	for name, body := range map[string]string{
		"two calls":          "[" + callAvailability + "," + callAvailability + "]",
		"leading whitespace": " \r\n\t[" + callAvailability + "]",
		"empty":              "[]",
	} {
		t.Run(name, func(t *testing.T) {
			resp, got := do(t, srv, "POST", "/mcp", mcpHost, body, nil)
			if resp.StatusCode != 400 || strings.TrimSpace(got) != want || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
				t.Fatalf("%d %s %s", resp.StatusCode, resp.Header.Get("Content-Type"), got)
			}
		})
	}
	// A byte-order mark is not JSON whitespace: the SDK refuses the body, so the
	// batch check need not skip it.
	do(t, srv, "POST", "/mcp", mcpHost, "\uFEFF["+callAvailability+"]", nil)
	if n := calls.Load(); n != 0 {
		t.Fatalf("a batch ran %d tool calls", n)
	}
	// One call still reaches the SDK with its body intact.
	if resp, got := do(t, srv, "POST", "/mcp", mcpHost, callAvailability, nil); resp.StatusCode != 200 || !strings.Contains(got, `"result"`) || calls.Load() != 1 {
		t.Fatalf("single call: %d %s (tool calls %d)", resp.StatusCode, got, calls.Load())
	}
}

func TestMountCapsRequestsInFlight(t *testing.T) {
	entered, release := make(chan struct{}, maxInFlight+1), make(chan struct{})
	srv := mountServer(t, mcpHost, 600, &restHits{}, func(d *Deps) {
		d.Snapshot = func(id provider.ID) availability.Snapshot {
			entered <- struct{}{}
			<-release
			return snapOf(id, fixtureSpecs()...)
		}
	})
	// Safe off the test goroutine, unlike do.
	post := func(c *http.Client) (*http.Response, string, error) {
		req, err := http.NewRequest("POST", srv.URL+"/mcp", strings.NewReader(callAvailability))
		if err != nil {
			return nil, "", err
		}
		req.Host = mcpHost
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		resp, err := c.Do(req)
		if err != nil {
			return nil, "", err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		return resp, string(b), err
	}
	var wg sync.WaitGroup
	codes := make(chan int, maxInFlight)
	for range maxInFlight {
		wg.Go(func() {
			resp, _, err := post(http.DefaultClient)
			if err != nil {
				t.Error(err)
				codes <- 0
				return
			}
			codes <- resp.StatusCode
		})
	}
	for range maxInFlight {
		<-entered
	}
	busy := testutil.ToFloat64(requests.WithLabelValues("5xx"))
	// The timeout only matters if the cap is broken: the request would then wait
	// on release like the others.
	resp, body, err := post(&http.Client{Timeout: 10 * time.Second})
	if err != nil {
		close(release)
		t.Fatalf("over the cap: %v", err)
	}
	if resp.StatusCode != 503 || resp.Header.Get("Retry-After") != busyRetryAfter || !strings.Contains(body, `"unavailable"`) {
		t.Fatalf("over the cap: %d %v %s", resp.StatusCode, resp.Header, body)
	}
	if got := testutil.ToFloat64(requests.WithLabelValues("5xx")) - busy; got != 1 {
		t.Fatalf("5xx counted %v times, want 1", got)
	}
	close(release)
	wg.Wait()
	close(codes)
	for c := range codes {
		if c != 200 {
			t.Fatalf("a held request answered %d", c)
		}
	}
	if resp, body := do(t, srv, "POST", "/mcp", mcpHost, callAvailability, nil); resp.StatusCode != 200 {
		t.Fatalf("slots not freed: %d %s", resp.StatusCode, body)
	}
}

func TestMountCountsRequestsByStatus(t *testing.T) {
	srv := mountServer(t, mcpHost, 1, &restHits{})
	count := func(s string) float64 { return testutil.ToFloat64(requests.WithLabelValues(s)) }
	before := map[string]float64{"2xx": count("2xx"), "4xx": count("4xx"), "429": count("429")}
	a := map[string]string{"CF-Connecting-IP": "203.0.113.9"}
	do(t, srv, "POST", "/mcp", mcpHost, initBody, a)
	do(t, srv, "POST", "/mcp", mcpHost, initBody, a)
	do(t, srv, "POST", "/mcp", mcpHost, "[]", map[string]string{"CF-Connecting-IP": "203.0.113.10"})
	for s, want := range map[string]float64{"2xx": 1, "429": 1, "4xx": 1} {
		if got := count(s) - before[s]; got != want {
			t.Errorf("%s: counted %v, want %v", s, got, want)
		}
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
		Stats:    fakeStats{}, Cfg: testCfg(), Version: "test"}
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
	// Now and Log are nil in d: the recovery above proves the default logger,
	// the next call the default clock.
	if res, err := cs.CallTool(t.Context(), &sdk.CallToolParams{Name: "get_availability", Arguments: map[string]any{}}); err != nil || res.IsError {
		t.Fatalf("server stopped answering: %v", err)
	}
}
