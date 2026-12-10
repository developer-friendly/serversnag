// Package hcloud reads server type availability from the Hetzner Cloud API.
package hcloud

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/goccy/go-json"
)

const (
	defaultBaseURL = "https://api.hetzner.cloud/v1"
	perPage        = 50
	maxBody        = 4 << 20
)

// Client calls the Hetzner Cloud API with a read-only token.
type Client struct {
	token   string
	baseURL string
	http    *http.Client
}

// Option configures a Client.
type Option func(*Client)

// WithBaseURL points the client at another API root (tests, local fakes).
func WithBaseURL(u string) Option { return func(c *Client) { c.baseURL = u } }

// WithHTTPClient replaces the default client (5 s timeout).
func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.http = h } }

// New builds a client for token.
func New(token string, opts ...Option) *Client {
	c := &Client{token: token, baseURL: defaultBaseURL, http: &http.Client{Timeout: 5 * time.Second}}
	for _, o := range opts {
		o(c)
	}
	return c
}

// ServerTypes returns every server type, following pagination. Any failed page
// fails the whole call, so a partial list is never mistaken for the truth.
func (c *Client) ServerTypes(ctx context.Context) ([]ServerType, RateLimit, error) {
	var (
		all []ServerType
		rl  RateLimit
	)
	for page := 1; page > 0; {
		var p serverTypesPage
		q := url.Values{"per_page": {strconv.Itoa(perPage)}, "page": {strconv.Itoa(page)}}
		hdr, err := c.get(ctx, "/server_types?"+q.Encode(), &p)
		rl = parseRateLimit(hdr)
		if err != nil {
			return nil, rl, err
		}
		all = append(all, p.ServerTypes...)
		page = 0
		if p.Meta.Pagination.NextPage != nil {
			page = *p.Meta.Pagination.NextPage
		}
	}
	if len(all) == 0 {
		return nil, rl, ErrEmptyResponse
	}
	return all, rl, nil
}

// Locations returns every location with its city and country.
func (c *Client) Locations(ctx context.Context) ([]Location, error) {
	var p locationsPage
	if _, err := c.get(ctx, "/locations", &p); err != nil {
		return nil, err
	}
	return p.Locations, nil
}

// Pricing returns the currency and VAT rate the prices are given in.
func (c *Client) Pricing(ctx context.Context) (Pricing, error) {
	var p pricingPage
	if _, err := c.get(ctx, "/pricing", &p); err != nil {
		return Pricing{}, err
	}
	return p.Pricing, nil
}

func (c *Client) get(ctx context.Context, path string, out any) (hdr http.Header, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, fmt.Errorf("hcloud: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("hcloud: GET %s: %w", path, err)
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("hcloud: close body: %w", cerr)
		}
	}()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return resp.Header, fmt.Errorf("hcloud: read %s: %w", path, err)
	}
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return resp.Header, &RateLimitedError{Reset: parseRateLimit(resp.Header).Reset}
	case resp.StatusCode != http.StatusOK:
		return resp.Header, fmt.Errorf("hcloud: GET %s: status %d", path, resp.StatusCode)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return resp.Header, fmt.Errorf("hcloud: decode %s: %w", path, err)
	}
	return resp.Header, nil
}

func parseRateLimit(h http.Header) RateLimit {
	var rl RateLimit
	if h == nil {
		return rl
	}
	rl.Limit = atoi(h.Get("RateLimit-Limit"))
	rl.Remaining = atoi(h.Get("RateLimit-Remaining"))
	if r := atoi(h.Get("RateLimit-Reset")); r > 0 {
		rl.Reset = time.Unix(int64(r), 0)
	}
	return rl
}

func atoi(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}
