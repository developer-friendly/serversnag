// Package notify holds what every alert channel shares: the channel enum, the
// alert, its formatting, target validation and HTTP error classification.
package notify

import (
	"errors"
	"fmt"
	"strconv"
	"time"
)

// Channel is where an alert goes.
type Channel string

const (
	ChannelTelegram Channel = "telegram"
	ChannelWebPush  Channel = "webpush"
	ChannelEmail    Channel = "email"
	ChannelNtfy     Channel = "ntfy"
	ChannelDiscord  Channel = "discord"
	ChannelSlack    Channel = "slack"
	ChannelWebhook  Channel = "webhook"
)

// Channels lists every channel in display order.
var Channels = []Channel{ChannelTelegram, ChannelWebPush, ChannelEmail, ChannelNtfy, ChannelDiscord, ChannelSlack, ChannelWebhook}

// ParseChannel accepts a channel name.
func ParseChannel(s string) (Channel, bool) {
	for _, c := range Channels {
		if string(c) == s {
			return c, true
		}
	}
	return "", false
}

// Destination is a verified place to send alerts.
type Destination struct {
	ID      int64
	Channel Channel
	Target  string
	Secret  string
}

// Alert is one pair becoming orderable, with per-destination links filled in
// by the dispatcher.
type Alert struct {
	EventID        int64
	ServerType     string
	Location       string
	City           string
	Name           string // the product as written in a sentence: "CAX21", "KS-1"
	Specs          string // what the product is, as its provider describes it
	Price          string // per month, as its provider's board writes it: "€4.49/mo"; empty when unknown
	DetectedAt     time.Time
	ManageURL      string
	UnsubscribeURL string
	Test           bool

	// From the provider that reported the stock.
	Provider     string // its id: "hetzner"
	ProviderName string // as written in a sentence: "Hetzner"
	OrderURL     string // where to order this type in this location
	OrderLabel   string // the text of the button that opens OrderURL
	Command      string // a one-line way to order from a terminal; empty when the provider has none
	LeadTime     string // the provider's wording when delivery is not immediate ("24H"); empty otherwise
}

var (
	// ErrPermanent: the destination is gone (blocked bot, deleted webhook, expired push).
	ErrPermanent = errors.New("notify: permanent failure")
	// ErrConfig: our own credentials or configuration were rejected; never the destination's fault.
	ErrConfig = errors.New("notify: our credentials or configuration were rejected")
	// ErrInvalidTarget: user input is not a usable target for the channel.
	ErrInvalidTarget = errors.New("notify: invalid target")
)

// RetryableError is a transient failure; After is the server's Retry-After (0 if none).
type RetryableError struct {
	After  time.Duration
	Reason string
	// Throttled: the provider is rate-limiting our one IP (HTTP 429, Telegram
	// flood control). It says nothing about the destination, so it never
	// counts toward auto-disable.
	Throttled bool
}

func (e *RetryableError) Error() string { return "notify: retryable: " + e.Reason }

// ClassifyHTTP maps a provider's HTTP status to nil, ErrPermanent, a
// *RetryableError, or a plain error.
func ClassifyHTTP(status int, retryAfter string) error {
	switch {
	case status >= 200 && status < 300:
		return nil
	case status == 404 || status == 410:
		return fmt.Errorf("%w: status %d", ErrPermanent, status)
	case status == 429:
		return &RetryableError{After: parseRetryAfter(retryAfter), Reason: "status 429", Throttled: true}
	case status >= 500:
		return &RetryableError{After: parseRetryAfter(retryAfter), Reason: "status " + strconv.Itoa(status)}
	default:
		return fmt.Errorf("notify: status %d", status)
	}
}

func parseRetryAfter(v string) time.Duration {
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0
	}
	return time.Duration(n) * time.Second
}
