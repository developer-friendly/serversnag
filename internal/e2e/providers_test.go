package e2e

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/developer-friendly/serversnag/internal/app"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/provider"
)

// stuck is a provider whose API never answers.
type stuck struct{ asked atomic.Int32 }

func (*stuck) ID() provider.ID                         { return "stuck" }
func (*stuck) Name() string                            { return "Stuck" }
func (*stuck) OrderLabel() string                      { return "Order at Stuck" }
func (*stuck) OrderURL(_, _ string) string             { return "https://stuck.example/order" }
func (*stuck) Command(_, _ string) string              { return "" }
func (*stuck) Wording() provider.Wording               { return provider.Wording{Noun: "server types"} }
func (*stuck) ProductName(p provider.Product) string   { return strings.ToUpper(p.Name) }
func (*stuck) Specs(p provider.Product, _ bool) string { return p.Name }
func (s *stuck) Observe(ctx context.Context) (provider.Observation, error) {
	s.asked.Add(1)
	<-ctx.Done()
	return provider.Observation{}, ctx.Err()
}

// pairGauge reads serversnag_pair_available for one pair; -1 when absent.
func pairGauge(id, serverType, location string) float64 {
	mfs, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		return -1
	}
	for _, mf := range mfs {
		if mf.GetName() != "serversnag_pair_available" {
			continue
		}
		for _, m := range mf.GetMetric() {
			labels := map[string]string{}
			for _, lp := range m.GetLabel() {
				labels[lp.GetName()] = lp.GetValue()
			}
			if labels["provider"] == id && labels["server_type"] == serverType && labels["location"] == location {
				return m.GetGauge().GetValue()
			}
		}
	}
	return -1
}

// One provider hanging must cost another nothing: Hetzner keeps its cadence,
// its alerts and its metrics while a second provider never answers.
func TestPollersAreIndependent(t *testing.T) {
	hung := &stuck{}
	h := startWith(t, []models.Watch{{ServerType: "cax21", Location: "fsn1"}}, nil, nil, app.WithAdapter(hung, time.Second))
	h.fake.Set(cax21fsn1, false)
	ready(t, h)
	if !waitFor(t, 5*time.Second, func() bool { return hung.asked.Load() > 0 }) {
		t.Fatal("the second provider was never polled")
	}

	polls := h.fake.Requests()
	h.fake.Set(cax21fsn1, true)
	if !waitFor(t, 5*time.Second, func() bool { return h.recv.count() == 1 }) {
		t.Fatal("no Hetzner alert while another provider hangs")
	}
	if !waitFor(t, 5*time.Second, func() bool { return h.fake.Requests() >= polls+3 }) {
		t.Fatalf("Hetzner was polled %d times in 5s while another provider hangs", h.fake.Requests()-polls)
	}
	if got := pairGauge("hetzner", "cax21", "fsn1"); got != 1 {
		t.Fatalf("serversnag_pair_available for hetzner cax21@fsn1 is %v, want 1", got)
	}
	if hung.asked.Load() != 1 {
		t.Fatalf("the hanging provider was asked %d times: its requests must never overlap", hung.asked.Load())
	}

	// Both are listed; the one that never answered has an empty board, not an error.
	rec := call(t, h.app.Handler(), http.MethodGet, "/api/v1/providers", h.cfg.SiteURL)
	if s := string(rec); !strings.Contains(s, `"id":"hetzner"`) || !strings.Contains(s, `"id":"stuck"`) {
		t.Fatalf("providers: %s", s)
	}
	rec = call(t, h.app.Handler(), http.MethodGet, "/api/v1/availability?provider=stuck", h.cfg.SiteURL)
	if s := string(rec); !strings.Contains(s, `"status":200`) || !strings.Contains(s, `"cells":[]`) || !strings.Contains(s, "Checking Stuck now.") {
		t.Fatalf("the hanging provider's board: %s", s)
	}
}
