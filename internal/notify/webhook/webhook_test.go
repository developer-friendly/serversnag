package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/notify/notifytest"
)

func TestSendAndSignatureVerifies(t *testing.T) {
	srv := notifytest.NewServer(t)
	d := notify.Destination{Target: srv.URL + "/hook", Secret: "s3cret"}
	if err := New(srv.Client()).Send(context.Background(), d, notifytest.Alert); err != nil {
		t.Fatal(err)
	}
	r := srv.Last(t)
	mac := hmac.New(sha256.New, []byte("s3cret"))
	mac.Write(r.Body)
	if want := "sha256=" + hex.EncodeToString(mac.Sum(nil)); r.Header.Get("X-ServerSnag-Signature") != want {
		t.Fatalf("signature %q, want %q", r.Header.Get("X-ServerSnag-Signature"), want)
	}
	if r.Header.Get("X-ServerSnag-Event") != "availability.available" || r.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("headers %+v", r.Header)
	}
	var ev Event
	if err := json.Unmarshal(r.Body, &ev); err != nil {
		t.Fatal(err)
	}
	if ev.Type != "availability.available" || ev.ServerType != "cax21" || ev.Location != "fsn1" || ev.City != "Falkenstein" ||
		ev.DetectedAt != "2026-11-11T14:02:07Z" || ev.ManageURL != "https://serversnag.com/manage/#t=abc" || ev.EventID == "" ||
		ev.Command != "hcloud server create --type cax21 --location fsn1 --image debian-13 --name snagged" {
		t.Fatalf("event %+v", ev)
	}
}

func TestSendTestAlertIsTypedTest(t *testing.T) {
	srv := notifytest.NewServer(t)
	a := notifytest.Alert
	a.Test = true
	if err := New(srv.Client()).Send(context.Background(), notify.Destination{Target: srv.URL, Secret: "s"}, a); err != nil {
		t.Fatal(err)
	}
	r := srv.Last(t)
	var ev Event
	if err := json.Unmarshal(r.Body, &ev); err != nil {
		t.Fatal(err)
	}
	if r.Header.Get("X-ServerSnag-Event") != "test" || ev.Type != "test" || ev.ServerType != "cax21" {
		t.Fatalf("test alert sent as %q %+v", r.Header.Get("X-ServerSnag-Event"), ev)
	}
}

func TestSendTest(t *testing.T) {
	srv := notifytest.NewServer(t)
	if err := New(srv.Client()).SendTest(context.Background(), notify.Destination{Target: srv.URL, Secret: "s"}, notify.TestText("Hetzner reports your server types orderable")); err != nil {
		t.Fatal(err)
	}
	r := srv.Last(t)
	var ev Event
	if err := json.Unmarshal(r.Body, &ev); err != nil || ev.Type != "test" || r.Header.Get("X-ServerSnag-Event") != "test" {
		t.Fatalf("test event %+v %v", ev, err)
	}
}

func TestSendClassifies(t *testing.T) {
	srv := notifytest.NewServer(t)
	s := New(srv.Client())
	d := notify.Destination{Target: srv.URL, Secret: "s"}
	srv.Status = http.StatusGone
	if err := s.Send(context.Background(), d, notifytest.Alert); !errors.Is(err, notify.ErrPermanent) {
		t.Fatalf("410: %v", err)
	}
	srv.Status, srv.Header = http.StatusTooManyRequests, http.Header{"Retry-After": {"2"}}
	var re *notify.RetryableError
	if err := s.Send(context.Background(), d, notifytest.Alert); !errors.As(err, &re) || re.After != 2*time.Second {
		t.Fatalf("429: %v", err)
	}
}

func TestSign(t *testing.T) {
	if got := Sign("k", []byte("x")); len(got) != len("sha256=")+64 {
		t.Fatalf("sign %q", got)
	}
}

// Automations tell providers apart by the event's provider.
func TestWebhookCarriesProvider(t *testing.T) {
	srv := notifytest.NewServer(t)
	s := New(srv.Client())
	for _, tt := range []struct {
		alert                  notify.Alert
		provider, url, command string
	}{
		{notifytest.Alert, "hetzner", "https://console.hetzner.com/create/server?type=cax21&location=fsn1", "hcloud server create --type cax21 --location fsn1 --image debian-13 --name snagged"},
		{notifytest.Bare, "elsewhere", "https://elsewhere.example/order/cax21", ""},
	} {
		if err := s.Send(context.Background(), notify.Destination{Target: srv.URL + "/hook", Secret: "s"}, tt.alert); err != nil {
			t.Fatal(err)
		}
		var got Event
		if err := json.Unmarshal(srv.Last(t).Body, &got); err != nil {
			t.Fatal(err)
		}
		if got.Provider != tt.provider || got.ConsoleURL != tt.url || got.Command != tt.command {
			t.Fatalf("event %+v", got)
		}
	}
}
