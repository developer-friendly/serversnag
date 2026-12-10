// Package ntfy publishes alerts to ntfy topics.
package ntfy

import (
	"context"
	"net/http"

	"github.com/developer-friendly/serversnag/internal/notify"
)

// Sender publishes to ntfy servers.
type Sender struct{ client *http.Client }

// New builds a sender; pass the anti-SSRF client, since servers are user-chosen.
func New(client *http.Client) *Sender { return &Sender{client: client} }

// Send publishes the alert with urgent priority and action buttons.
func (s *Sender) Send(ctx context.Context, d notify.Destination, a notify.Alert) error {
	console := a.OrderURL
	h := http.Header{
		"Title":    {notify.Title(a)},
		"Priority": {"urgent"},
		"Tags":     {"green_circle"},
		"Click":    {console},
		"Actions":  {"view, Create server, " + console + "; view, Stop alerts, " + a.ManageURL},
	}
	body := notify.SpecsLine(a)
	if a.Command != "" {
		body += "\n" + a.Command
	}
	return notify.PostClassified(ctx, s.client, d.Target, "text/plain; charset=utf-8", []byte(body), h)
}

// SendTest publishes the verification message.
func (s *Sender) SendTest(ctx context.Context, d notify.Destination, text string) error {
	h := http.Header{"Title": {"ServerSnag"}, "Tags": {"bell"}}
	return notify.PostClassified(ctx, s.client, d.Target, "text/plain; charset=utf-8", []byte(text), h)
}
