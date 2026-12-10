// Package notifytest has the fixtures sender tests share.
package notifytest

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/developer-friendly/serversnag/internal/notify"
)

// Alert is a fully populated sample alert.
var Alert = notify.Alert{
	EventID: 510992288148759866, ServerType: "cax21", Location: "fsn1", City: "Falkenstein",
	Name: "CAX21", Specs: "4 vCPU Arm64 · 8 GB RAM · 80 GB disk", PriceMonthly: "4.49",
	DetectedAt: time.Date(2026, 11, 11, 14, 2, 7, 0, time.UTC),
	ManageURL:  "https://serversnag.com/manage/#t=abc",
	Provider:   "hetzner", ProviderName: "Hetzner",
	OrderURL:   "https://console.hetzner.com/create/server?type=cax21&location=fsn1",
	OrderLabel: "Create in Hetzner Console",
	Command:    "hcloud server create --type cax21 --location fsn1 --image debian-13 --name snagged",
}

// Bare is Alert from a provider that has no one-line command to offer.
var Bare = func() notify.Alert {
	a := Alert
	a.Provider, a.ProviderName = "elsewhere", "Elsewhere"
	a.OrderURL, a.OrderLabel, a.Command = "https://elsewhere.example/order/cax21", "Order at Elsewhere", ""
	return a
}()

// Request is what a fake provider received.
type Request struct {
	Method string
	Path   string
	Header http.Header
	Body   []byte
}

// Server records requests and answers with status, headers and body.
type Server struct {
	*httptest.Server
	mu       sync.Mutex
	Requests []Request
	Status   int
	Header   http.Header
	Body     string
}

// NewServer starts a recording server answering 200 until told otherwise.
func NewServer(t *testing.T) *Server {
	t.Helper()
	s := &Server{Status: http.StatusOK, Header: http.Header{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		s.mu.Lock()
		s.Requests = append(s.Requests, Request{Method: r.Method, Path: r.URL.Path, Header: r.Header.Clone(), Body: b})
		status, hdr, body := s.Status, s.Header, s.Body
		s.mu.Unlock()
		for k, v := range hdr {
			w.Header()[k] = v
		}
		w.WriteHeader(status)
		if _, err := io.WriteString(w, body); err != nil {
			t.Errorf("write: %v", err)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// Last returns the most recent request.
func (s *Server) Last(t *testing.T) Request {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.Requests) == 0 {
		t.Fatal("no request received")
	}
	return s.Requests[len(s.Requests)-1]
}
