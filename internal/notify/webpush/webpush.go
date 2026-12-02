// Package webpush delivers alerts as browser push notifications (VAPID).
package webpush

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	wp "github.com/SherClockHolmes/webpush-go"
	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/notify"
)

const ttlSeconds = 300

type payload struct {
	Title     string `json:"title"`
	Body      string `json:"body"`
	URL       string `json:"url"`
	ManageURL string `json:"manage_url"`
	Tag       string `json:"tag"`
}

// Sender pushes to browser push services. Pass the anti-SSRF client: the
// endpoint comes from the browser, so it is user input.
type Sender struct {
	client                     *http.Client
	publicKey, privateKey, sub string
}

// New builds a sender with the VAPID key pair and subject (mailto: or https:).
func New(client *http.Client, publicKey, privateKey, subject string) *Sender {
	// webpush-go prepends "mailto:" to anything that is not an https: URL, so
	// a configured "mailto:x@y" would become "mailto:mailto:x@y".
	return &Sender{client: client, publicKey: publicKey, privateKey: privateKey, sub: strings.TrimPrefix(subject, "mailto:")}
}

// Send encrypts and pushes the alert. Urgency high and a 5-minute TTL: a
// stale restock alert is worthless.
func (s *Sender) Send(ctx context.Context, d notify.Destination, a notify.Alert) (err error) {
	var sub notify.PushSubscription
	if err := json.Unmarshal([]byte(d.Target), &sub); err != nil {
		return fmt.Errorf("%w: stored push subscription unreadable", notify.ErrPermanent)
	}
	topic := a.ServerType + "-" + a.Location
	body, err := json.Marshal(payload{
		Title:     notify.Title(a),
		Body:      notify.SpecsLine(a),
		URL:       notify.ConsoleURL(a),
		ManageURL: a.ManageURL,
		Tag:       topic,
	})
	if err != nil {
		return fmt.Errorf("webpush: encode: %w", err)
	}
	resp, err := wp.SendNotificationWithContext(ctx, body, &wp.Subscription{
		Endpoint: sub.Endpoint,
		Keys:     wp.Keys{P256dh: sub.Keys.P256dh, Auth: sub.Keys.Auth},
	}, &wp.Options{
		HTTPClient:      s.client,
		Subscriber:      s.sub,
		VAPIDPublicKey:  s.publicKey,
		VAPIDPrivateKey: s.privateKey,
		TTL:             ttlSeconds,
		Urgency:         wp.UrgencyHigh,
		Topic:           topic,
	})
	if err != nil {
		return &notify.RetryableError{Reason: "push network"}
	}
	defer func() {
		if _, derr := io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10)); derr != nil && err == nil {
			err = &notify.RetryableError{Reason: "push read"}
		}
		if cerr := resp.Body.Close(); cerr != nil && err == nil {
			err = &notify.RetryableError{Reason: "push close"}
		}
	}()
	return notify.ClassifyHTTP(resp.StatusCode, resp.Header.Get("Retry-After"))
}
