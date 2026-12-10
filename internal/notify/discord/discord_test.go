package discord

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/notify/notifytest"
)

func TestSend(t *testing.T) {
	srv := notifytest.NewServer(t)
	s := New(srv.Client())
	d := notify.Destination{Channel: notify.ChannelDiscord, Target: srv.URL + "/api/webhooks/1/tok"}
	if err := s.Send(context.Background(), d, notifytest.Alert); err != nil {
		t.Fatal(err)
	}
	r := srv.Last(t)
	if r.Method != http.MethodPost || r.Path != "/api/webhooks/1/tok" || r.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("request %+v", r)
	}
	var got message
	if err := json.Unmarshal(r.Body, &got); err != nil {
		t.Fatal(err)
	}
	e := got.Embeds[0]
	if got.Content != nil || e.Title != "CAX21 available in fsn1" || e.URL != "https://console.hetzner.com/create/server?type=cax21&location=fsn1" || e.Color != 16098596 {
		t.Fatalf("embed %+v", e)
	}
	if !strings.Contains(e.Description, "```hcloud server create") || !strings.Contains(e.Description, "[Stop these alerts](https://serversnag.com/manage/#t=abc)") {
		t.Fatalf("description %q", e.Description)
	}
	if e.Timestamp != "2026-11-11T14:02:07Z" {
		t.Fatalf("timestamp %q", e.Timestamp)
	}
}

func TestSendTest(t *testing.T) {
	srv := notifytest.NewServer(t)
	if err := New(srv.Client()).SendTest(context.Background(), notify.Destination{Target: srv.URL}, notify.TestText("Hetzner reports your server types orderable")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(srv.Last(t).Body), "ServerSnag is connected.") {
		t.Fatalf("body %s", srv.Last(t).Body)
	}
}

func TestSendClassifies(t *testing.T) {
	srv := notifytest.NewServer(t)
	s := New(srv.Client())
	d := notify.Destination{Target: srv.URL}

	srv.Status = http.StatusGone
	if err := s.Send(context.Background(), d, notifytest.Alert); !errors.Is(err, notify.ErrPermanent) {
		t.Fatalf("410: %v", err)
	}
	srv.Status, srv.Header = http.StatusTooManyRequests, http.Header{"Retry-After": {"2"}}
	var re *notify.RetryableError
	if err := s.Send(context.Background(), d, notifytest.Alert); !errors.As(err, &re) || re.After != 2*time.Second {
		t.Fatalf("429 header: %v", err)
	}
	srv.Header, srv.Body = http.Header{}, `{"retry_after": 1.5, "global": false}`
	if err := s.Send(context.Background(), d, notifytest.Alert); !errors.As(err, &re) || re.After != 1500*time.Millisecond {
		t.Fatalf("429 body: %v", err)
	}
}

func TestSendWithoutCommand(t *testing.T) {
	srv := notifytest.NewServer(t)
	d := notify.Destination{Channel: notify.ChannelDiscord, Target: srv.URL + "/api/webhooks/1/tok"}
	if err := New(srv.Client()).Send(context.Background(), d, notifytest.Bare); err != nil {
		t.Fatal(err)
	}
	var got message
	if err := json.Unmarshal(srv.Last(t).Body, &got); err != nil {
		t.Fatal(err)
	}
	e := got.Embeds[0]
	if e.URL != "https://elsewhere.example/order/cax21" || strings.Contains(e.Description, "```") {
		t.Fatalf("embed %+v", e)
	}
	if want := notify.SpecsLine(notifytest.Bare) + "\n[Stop these alerts](https://serversnag.com/manage/#t=abc)"; e.Description != want {
		t.Fatalf("description %q, want %q", e.Description, want)
	}
}
