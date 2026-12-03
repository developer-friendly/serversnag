// Package discord sends alerts to Discord webhooks.
package discord

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/notify"
)

// amber #f5a524
const color = 16098596

type message struct {
	Content *string `json:"content"`
	Embeds  []embed `json:"embeds,omitempty"`
}

type embed struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	Description string `json:"description"`
	Color       int    `json:"color"`
	Timestamp   string `json:"timestamp"`
}

type rateLimitBody struct {
	RetryAfter float64 `json:"retry_after"`
}

// Sender posts to Discord webhooks.
type Sender struct{ client *http.Client }

// New builds a sender.
func New(client *http.Client) *Sender { return &Sender{client: client} }

// Send posts the alert as an embed.
func (s *Sender) Send(ctx context.Context, d notify.Destination, a notify.Alert) error {
	description := notify.SpecsLine(a)
	if a.Command != "" {
		description += "\n```" + a.Command + "```"
	}
	return s.post(ctx, d.Target, message{Embeds: []embed{{
		Title:       notify.Title(a),
		URL:         a.OrderURL,
		Description: description + "\n[Stop these alerts](" + a.ManageURL + ")",
		Color:       color,
		Timestamp:   a.DetectedAt.UTC().Format(time.RFC3339),
	}}})
}

// SendTest posts the verification message.
func (s *Sender) SendTest(ctx context.Context, d notify.Destination) error {
	text := notify.TestText
	return s.post(ctx, d.Target, message{Content: &text})
}

func (s *Sender) post(ctx context.Context, url string, m message) error {
	body, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("discord: encode: %w", err)
	}
	resp, err := notify.Post(ctx, s.client, url, "application/json", body, nil)
	if err != nil {
		return err
	}
	err = notify.ClassifyHTTP(resp.Status, resp.Header.Get("Retry-After"))
	var re *notify.RetryableError
	if resp.Status == http.StatusTooManyRequests && errors.As(err, &re) && re.After == 0 {
		var rl rateLimitBody
		if jerr := json.Unmarshal(resp.Body, &rl); jerr == nil && rl.RetryAfter > 0 {
			re.After = time.Duration(rl.RetryAfter * float64(time.Second))
		}
	}
	return err
}
