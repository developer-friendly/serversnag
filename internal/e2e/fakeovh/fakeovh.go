// Package fakeovh serves OVHcloud's two public endpoints from recorded
// responses whose sold-out cells tests can restock. Test tooling only; never
// shipped in the binary.
package fakeovh

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/goccy/go-json"
)

// ErrNotSoldOut is returned by Restock when the availability list has no such
// cell, or has it but not sold out.
var ErrNotSoldOut = errors.New("no such sold-out cell")

// datacenter is one datacenter's word for one configuration.
type datacenter struct {
	Availability string `json:"availability"`
	Datacenter   string `json:"datacenter"`
}

// entry is one configuration of a plan in OVHcloud's availability list.
type entry struct {
	FQN           string       `json:"fqn,omitempty"`
	Memory        string       `json:"memory"`
	PlanCode      string       `json:"planCode"`
	Server        string       `json:"server,omitempty"`
	Storage       string       `json:"storage"`
	SystemStorage string       `json:"systemStorage,omitempty"`
	Datacenters   []datacenter `json:"datacenters"`
}

// Server is an http.Handler for OVHcloud's catalogue and availability list,
// with POST /restock for browser end-to-end runs.
type Server struct {
	mu           sync.Mutex
	catalog      []byte
	availability []byte
	requests     int
}

// New serves a recorded catalogue response and availability response.
func New(catalog, availability []byte) *Server {
	return &Server{catalog: catalog, availability: availability}
}

// Requests counts calls to the catalogue and the availability list.
func (s *Server) Requests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests
}

// Restock puts the configuration of plan with that storage in stock
// ("1H-high") in datacenter. It is ErrNotSoldOut when the list has no such
// configuration there, or has it but not as "unavailable".
func (s *Server) Restock(plan, storage, datacenter string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var entries []entry
	if err := json.Unmarshal(s.availability, &entries); err != nil {
		return fmt.Errorf("decode the availability list: %w", err)
	}
	done := false
	for _, e := range entries {
		if e.PlanCode != plan || e.Storage != storage {
			continue
		}
		for i, dc := range e.Datacenters {
			if dc.Datacenter == datacenter && dc.Availability == "unavailable" {
				e.Datacenters[i].Availability, done = "1H-high", true
			}
		}
	}
	if !done {
		return fmt.Errorf("%w: %s with %s in %s", ErrNotSoldOut, plan, storage, datacenter)
	}
	body, err := json.Marshal(entries)
	if err != nil {
		return fmt.Errorf("encode the availability list: %w", err)
	}
	s.availability = body
	return nil
}

// ServeHTTP routes the two OVHcloud endpoints and POST /restock; anything else is a 404.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/order/catalog/public/eco"):
		s.serve(w, &s.catalog)
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/dedicated/server/datacenter/availabilities"):
		s.serve(w, &s.availability)
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/restock"):
		s.restock(w, r)
	default:
		http.NotFound(w, r)
	}
}

// serve writes one of the recorded bodies, read under the lock a restock
// takes, and counts the call.
func (s *Server) serve(w http.ResponseWriter, body *[]byte) {
	s.mu.Lock()
	s.requests++
	b := *body
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if _, err := w.Write(b); err != nil {
		return
	}
}

// restock is POST /restock?plan=24sk102&storage=softraid-2x2000sa&dc=lon.
func (s *Server) restock(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	plan, storage, dc := q.Get("plan"), q.Get("storage"), q.Get("dc")
	if plan == "" || storage == "" || dc == "" {
		http.Error(w, "plan, storage and dc are required", http.StatusBadRequest)
		return
	}
	switch err := s.Restock(plan, storage, dc); {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, ErrNotSoldOut):
		http.Error(w, err.Error(), http.StatusNotFound)
	default:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
