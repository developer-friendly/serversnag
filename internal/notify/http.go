package notify

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
)

// UserAgent identifies ServerSnag to providers.
const UserAgent = "ServerSnag/1 (+https://github.com/developer-friendly/serversnag)"

// TestText is the body of every channel's verification message. reports names
// who reports what: "Hetzner reports your server types orderable".
func TestText(reports string) string {
	return "ServerSnag is connected. You'll get alerts here when " + reports + "."
}

const maxRespBody = 64 << 10

// Response is what a provider answered.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// Post sends body to url and returns the provider's answer. A transport
// failure is a *RetryableError: the network, not the destination, failed.
// Errors never include the URL: for webhooks the path is the secret.
func Post(ctx context.Context, client *http.Client, url, contentType string, body []byte, header http.Header) (out *Response, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%w: build request", ErrInvalidTarget)
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", UserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, &RetryableError{Reason: "network"}
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil && err == nil {
			out, err = nil, &RetryableError{Reason: "close response"}
		}
	}()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxRespBody))
	if err != nil {
		return nil, &RetryableError{Reason: "read response"}
	}
	return &Response{Status: resp.StatusCode, Header: resp.Header, Body: b}, nil
}

// PostClassified posts and classifies the status with ClassifyHTTP.
func PostClassified(ctx context.Context, client *http.Client, url, contentType string, body []byte, header http.Header) error {
	resp, err := Post(ctx, client, url, contentType, body, header)
	if err != nil {
		return err
	}
	return ClassifyHTTP(resp.Status, resp.Header.Get("Retry-After"))
}
