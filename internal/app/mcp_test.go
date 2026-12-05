package app_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/app"
	"github.com/developer-friendly/serversnag/internal/config"
	"github.com/developer-friendly/serversnag/internal/logger"
)

func newServer(t *testing.T, mcpBase string) *httptest.Server {
	t.Helper()
	key := strings.Repeat("k", 32)
	cfg := &config.Config{
		HTTPAddr: "127.0.0.1:0", DatabasePath: filepath.Join(t.TempDir(), "app.db"),
		HCloudToken: "t", HCloudAPIBaseURL: "http://127.0.0.1:1", PollIntervalSeconds: 60,
		SiteURL: "http://localhost:4173", APIBaseURL: "http://localhost:8080", TelegramAPIBaseURL: "https://api.telegram.org",
		SMTPPort: 587, SMTPTLSPolicy: "mandatory", AltchaHMACKey: key, TokenHMACKey: key, LogLevel: "error", EmailDailyCap: 500,
		MCPBaseURL: mcpBase, MCPRatePerMinute: 600, DevAllowPrivateTargets: true,
	}
	if errs := cfg.Validate(); len(errs) > 0 {
		t.Fatalf("config: %v", errs)
	}
	a, err := app.New(context.Background(), cfg, logger.NopPtr(), "test")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func post(t *testing.T, srv *httptest.Server, host, body string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest("POST", srv.URL+"/mcp", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var sb strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		sb.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return resp, sb.String()
}

func TestAppMCPOffByDefault(t *testing.T) {
	srv := newServer(t, "")
	for _, h := range []string{"mcp.serversnag.com", "localhost:4174", "serversnag.com"} {
		resp, body := post(t, srv, h, `{}`)
		if resp.StatusCode != 404 || !strings.Contains(body, `"not_found"`) {
			t.Errorf("Host %s: %d %s", h, resp.StatusCode, body)
		}
	}
}

func TestAppMCPOn(t *testing.T) {
	srv := newServer(t, "http://localhost:4174")
	resp, body := post(t, srv, "localhost:4174", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if resp.StatusCode != 200 {
		t.Fatalf("tools/list: %d %s", resp.StatusCode, body)
	}
	var out struct {
		Result struct {
			Tools []struct{ Name string } `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Result.Tools) != 4 {
		t.Fatalf("tools: %s", body)
	}
	resp, body = post(t, srv, "localhost:4174", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_availability","arguments":{}}}`)
	var call struct {
		Error  *struct{ Message string } `json:"error"`
		Result struct {
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(body), &call); err != nil || resp.StatusCode != 200 || call.Result.IsError || call.Error != nil {
		t.Fatalf("get_availability: %d %s", resp.StatusCode, body)
	}
	// The API, on another host of the same server, still answers.
	api, err := http.Get(srv.URL + "/api/v1/meta")
	if err != nil {
		t.Fatal(err)
	}
	api.Body.Close()
	if api.StatusCode != 200 {
		t.Fatalf("/api/v1/meta: %d", api.StatusCode)
	}
}
