package ntfy

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/notify/notifytest"
)

func TestSend(t *testing.T) {
	srv := notifytest.NewServer(t)
	d := notify.Destination{Target: srv.URL + "/serversnag-abc"}
	if err := New(srv.Client()).Send(context.Background(), d, notifytest.Alert); err != nil {
		t.Fatal(err)
	}
	r := srv.Last(t)
	if r.Path != "/serversnag-abc" || r.Header.Get("Title") != "CAX21 available in fsn1" || r.Header.Get("Priority") != "urgent" ||
		r.Header.Get("Tags") != "green_circle" || r.Header.Get("Click") != "https://console.hetzner.com/create/server?type=cax21&location=fsn1" {
		t.Fatalf("headers %+v", r.Header)
	}
	if want := "view, Create server, https://console.hetzner.com/create/server?type=cax21&location=fsn1; view, Stop alerts, https://serversnag.com/manage/#t=abc"; r.Header.Get("Actions") != want {
		t.Fatalf("actions %q", r.Header.Get("Actions"))
	}
	if !strings.Contains(string(r.Body), "hcloud server create --type cax21") {
		t.Fatalf("body %q", r.Body)
	}
}

func TestSendTestAndClassify(t *testing.T) {
	srv := notifytest.NewServer(t)
	s := New(srv.Client())
	if err := s.SendTest(context.Background(), notify.Destination{Target: srv.URL + "/t"}, notify.TestText("Hetzner reports your server types orderable")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(srv.Last(t).Body), "ServerSnag is connected.") {
		t.Fatal("test body")
	}
	srv.Status = http.StatusGone
	if err := s.Send(context.Background(), notify.Destination{Target: srv.URL + "/t"}, notifytest.Alert); !errors.Is(err, notify.ErrPermanent) {
		t.Fatalf("410: %v", err)
	}
}

func TestSendWithoutCommand(t *testing.T) {
	srv := notifytest.NewServer(t)
	if err := New(srv.Client()).Send(context.Background(), notify.Destination{Target: srv.URL + "/serversnag-abc"}, notifytest.Bare); err != nil {
		t.Fatal(err)
	}
	r := srv.Last(t)
	if string(r.Body) != notify.SpecsLine(notifytest.Bare) {
		t.Fatalf("body %q: want the specs line alone, no trailing blank line", r.Body)
	}
	if r.Header.Get("Click") != "https://elsewhere.example/order/cax21" || !strings.HasPrefix(r.Header.Get("Actions"), "view, Create server, https://elsewhere.example/order/cax21;") {
		t.Fatalf("headers %+v", r.Header)
	}
}
