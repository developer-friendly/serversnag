package e2e

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/config"
	"github.com/developer-friendly/serversnag/internal/mcp"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/storage"
)

func TestMCPPrepareAlertEndToEnd(t *testing.T) {
	const target = "https://hooks.example.com/h"
	h := startWith(t, nil, func(c *config.Config) { c.MCPBaseURL = "http://localhost:4174" }, nil)
	srv := httptest.NewServer(h.app.Handler())
	t.Cleanup(srv.Close)
	// prepare_alert refuses a pair that is not on the board yet.
	ready(t, h)

	ctx := context.Background()
	db, err := storage.Open(ctx, h.cfg.DatabasePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	subs := storage.NewSubStore(db)
	countBefore, err := subs.CountForTarget(ctx, notify.ChannelWebhook, target)
	if err != nil {
		t.Fatal(err)
	}
	sentBefore := sentCount("webhook")

	call := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"prepare_alert","arguments":{"channel":"webhook","target":"` + target + `","watches":[{"server_type":"cax21","location":"fsn1"}]}}}`
	req, err := http.NewRequest("POST", srv.URL+"/mcp", strings.NewReader(call))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "localhost:4174"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Error  *struct{ Message string } `json:"error"`
		Result struct {
			IsError           bool                `json:"isError"`
			StructuredContent mcp.PrepareAlertOut `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || out.Error != nil || out.Result.IsError {
		t.Fatalf("prepare_alert: %d %+v", resp.StatusCode, out)
	}
	url := out.Result.StructuredContent.URL
	frag, ok := strings.CutPrefix(url, h.cfg.SiteURL+"/#setup=")
	if !ok {
		t.Fatalf("url %q", url)
	}
	d, err := mcp.DecodeDraft(frag)
	if err != nil {
		t.Fatal(err)
	}
	if d.Channel != "webhook" || d.Target != target || len(d.Watches) != 1 ||
		d.Watches[0].ServerType != "cax21" || d.Watches[0].Location != "fsn1" || d.Watches[0].Provider != "hetzner" {
		t.Fatalf("draft %+v", d)
	}

	// Nothing was created or sent.
	if n, err := subs.CountForTarget(ctx, notify.ChannelWebhook, target); err != nil || n != countBefore {
		t.Fatalf("destinations for target: %d -> %d (%v)", countBefore, n, err)
	}
	if got := sentCount("webhook"); got != sentBefore {
		t.Fatalf("sent metric %v -> %v", sentBefore, got)
	}

	// The API host of the same server still serves.
	areq, err := http.NewRequest("GET", srv.URL+"/api/v1/availability", nil)
	if err != nil {
		t.Fatal(err)
	}
	areq.Host = "localhost:8080"
	aresp, err := http.DefaultClient.Do(areq)
	if err != nil {
		t.Fatal(err)
	}
	aresp.Body.Close()
	if aresp.StatusCode != 200 {
		t.Fatalf("/api/v1/availability: %d", aresp.StatusCode)
	}
}
