package slack

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/notify/notifytest"
)

func TestSend(t *testing.T) {
	srv := notifytest.NewServer(t)
	d := notify.Destination{Target: srv.URL + "/services/A/B/C"}
	if err := New(srv.Client()).Send(context.Background(), d, notifytest.Alert); err != nil {
		t.Fatal(err)
	}
	var got message
	if err := json.Unmarshal(srv.Last(t).Body, &got); err != nil {
		t.Fatal(err)
	}
	if got.Text != "CAX21 available in fsn1" || len(got.Blocks) != 4 || got.Blocks[0].Type != "header" || got.Blocks[3].Type != "actions" {
		t.Fatalf("message %+v", got)
	}
	btns := got.Blocks[3].Elements
	if len(btns) != 2 || btns[0].Text.Text != "Create in Hetzner Console" || btns[0].URL != "https://console.hetzner.com/create/server?type=cax21&location=fsn1" ||
		btns[1].Text.Text != "Stop these alerts" || btns[1].URL != "https://serversnag.com/manage/#t=abc" {
		t.Fatalf("buttons %+v", btns)
	}
}

func TestSendTestAndClassify(t *testing.T) {
	srv := notifytest.NewServer(t)
	s := New(srv.Client())
	if err := s.SendTest(context.Background(), notify.Destination{Target: srv.URL}, notify.TestText("Hetzner reports your server types orderable")); err != nil {
		t.Fatal(err)
	}
	srv.Status = http.StatusNotFound
	if err := s.Send(context.Background(), notify.Destination{Target: srv.URL}, notifytest.Alert); !errors.Is(err, notify.ErrPermanent) {
		t.Fatalf("404: %v", err)
	}
}

// The button is the provider's own, and a provider without a one-line
// command gets no empty code block.
func TestSendWithoutCommand(t *testing.T) {
	srv := notifytest.NewServer(t)
	if err := New(srv.Client()).Send(context.Background(), notify.Destination{Target: srv.URL + "/services/A/B/C"}, notifytest.Bare); err != nil {
		t.Fatal(err)
	}
	var got message
	if err := json.Unmarshal(srv.Last(t).Body, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Blocks) != 3 || got.Blocks[2].Type != "actions" {
		t.Fatalf("blocks %+v", got.Blocks)
	}
	if b := got.Blocks[2].Elements[0]; b.Text.Text != "Order at Elsewhere" || b.URL != "https://elsewhere.example/order/cax21" {
		t.Fatalf("button %+v", b)
	}
	if strings.Contains(string(srv.Last(t).Body), "```") {
		t.Fatalf("an empty command still makes a code block: %s", srv.Last(t).Body)
	}
}
