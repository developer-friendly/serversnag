// Package webhook posts signed JSON events to user URLs.
package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"time"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/tsid"
)

const (
	eventAvailable = "availability.available"
	eventTest      = "test"
)

// Event is the JSON body of every webhook delivery.
type Event struct {
	Type       string `json:"type"`
	EventID    string `json:"event_id,omitempty"`
	ServerType string `json:"server_type,omitempty"`
	Location   string `json:"location,omitempty"`
	City       string `json:"city,omitempty"`
	Specs      string `json:"specs,omitempty"`
	DetectedAt string `json:"detected_at"`
	ConsoleURL string `json:"console_url,omitempty"`
	Command    string `json:"command,omitempty"`
	ManageURL  string `json:"manage_url,omitempty"`
	Message    string `json:"message,omitempty"`
	Provider   string `json:"provider,omitempty"`
}

// Sender posts signed events; pass the anti-SSRF client.
type Sender struct{ client *http.Client }

// New builds a sender.
func New(client *http.Client) *Sender { return &Sender{client: client} }

// Send posts an availability.available event. A test alert carries the same
// fields typed "test", so automations that create servers on
// availability.available never act on it.
func (s *Sender) Send(ctx context.Context, d notify.Destination, a notify.Alert) error {
	typ := eventAvailable
	if a.Test {
		typ = eventTest
	}
	return s.post(ctx, d, Event{
		Type:       typ,
		EventID:    tsid.Encode(a.EventID),
		ServerType: a.ServerType,
		Location:   a.Location,
		City:       a.City,
		Specs:      notify.SpecsLine(a),
		DetectedAt: a.DetectedAt.UTC().Format(time.RFC3339),
		ConsoleURL: a.OrderURL,
		Command:    a.Command,
		Provider:   a.Provider,
		ManageURL:  a.ManageURL,
	})
}

// SendTest posts a test event.
func (s *Sender) SendTest(ctx context.Context, d notify.Destination, text string) error {
	return s.post(ctx, d, Event{Type: eventTest, DetectedAt: time.Now().UTC().Format(time.RFC3339), Message: text})
}

func (s *Sender) post(ctx context.Context, d notify.Destination, ev Event) error {
	body, err := json.Marshal(ev)
	if err != nil {
		return fmt.Errorf("webhook: encode: %w", err)
	}
	h := http.Header{
		"X-Serversnag-Event":     {ev.Type},
		"X-Serversnag-Signature": {Sign(d.Secret, body)},
	}
	return notify.PostClassified(ctx, s.client, d.Target, "application/json", body, h)
}

// Sign returns "sha256=" + hex HMAC-SHA256(secret, body).
func Sign(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}
