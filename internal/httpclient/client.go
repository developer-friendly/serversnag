package httpclient

import (
	"errors"
	"net/http"
	"time"
)

const maxRedirects = 3

// New returns a client for our own fixed hosts (Hetzner, Telegram, Discord,
// Slack): a timeout and no SSRF guard.
func New(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout}
}

// NewSafe returns a client for user-supplied URLs: every dialed IP must be
// public, proxies are ignored, and at most three redirects are followed, each
// to https on port 443.
func NewSafe(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: SafeTransport(),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("httpclient: too many redirects")
			}
			// Targets are held to https on 443 when they are accepted; a
			// redirect must not slip past that to another service.
			if p := req.URL.Port(); req.URL.Scheme != "https" || (p != "" && p != "443") {
				return errors.New("httpclient: redirect leaves https on port 443")
			}
			return nil
		},
	}
}
