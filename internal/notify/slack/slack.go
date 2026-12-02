// Package slack sends alerts to Slack incoming webhooks.
package slack

import (
	"context"
	"fmt"
	"net/http"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/notify"
)

type message struct {
	Text   string  `json:"text"`
	Blocks []block `json:"blocks,omitempty"`
}

type block struct {
	Type     string    `json:"type"`
	Text     *text     `json:"text,omitempty"`
	Elements []element `json:"elements,omitempty"`
}

type text struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type element struct {
	Type string `json:"type"`
	Text text   `json:"text"`
	URL  string `json:"url"`
}

// Sender posts to Slack incoming webhooks.
type Sender struct{ client *http.Client }

// New builds a sender.
func New(client *http.Client) *Sender { return &Sender{client: client} }

// Send posts the alert as blocks with two buttons.
func (s *Sender) Send(ctx context.Context, d notify.Destination, a notify.Alert) error {
	title := notify.Title(a)
	return s.post(ctx, d.Target, message{Text: title, Blocks: []block{
		{Type: "header", Text: &text{Type: "plain_text", Text: title}},
		{Type: "section", Text: &text{Type: "mrkdwn", Text: notify.SpecsLine(a)}},
		{Type: "section", Text: &text{Type: "mrkdwn", Text: "```" + notify.Command(a) + "```"}},
		{Type: "actions", Elements: []element{
			{Type: "button", Text: text{Type: "plain_text", Text: "Create in Hetzner Console"}, URL: notify.ConsoleURL(a)},
			{Type: "button", Text: text{Type: "plain_text", Text: "Stop these alerts"}, URL: a.ManageURL},
		}},
	}})
}

// SendTest posts the verification message.
func (s *Sender) SendTest(ctx context.Context, d notify.Destination) error {
	return s.post(ctx, d.Target, message{Text: notify.TestText})
}

func (s *Sender) post(ctx context.Context, url string, m message) error {
	body, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("slack: encode: %w", err)
	}
	return notify.PostClassified(ctx, s.client, url, "application/json", body, nil)
}
