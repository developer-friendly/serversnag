// Package fakehetzner serves a recorded Hetzner response whose pairs tests
// can flip. Test tooling only; never shipped in the binary.
package fakehetzner

import (
	"net/http"
	"strings"
	"sync"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/hcloud"
	"github.com/developer-friendly/serversnag/internal/provider"
)

type typesResponse struct {
	ServerTypes []hcloud.ServerType `json:"server_types"`
	Meta        meta                `json:"meta"`
}

type meta struct {
	Pagination pagination `json:"pagination"`
}

type pagination struct {
	NextPage *int `json:"next_page"`
}

// Server is an http.Handler for /server_types and /locations.
type Server struct {
	mu        sync.Mutex
	types     []hcloud.ServerType
	locations []byte
	overrides map[availability.Pair]bool
	requests  int
}

// New loads a recorded server_types response and locations response.
func New(serverTypes, locations []byte) (*Server, error) {
	var r typesResponse
	if err := json.Unmarshal(serverTypes, &r); err != nil {
		return nil, err
	}
	return &Server{types: r.ServerTypes, locations: locations, overrides: map[availability.Pair]bool{}}, nil
}

// Set forces a pair's orderable flag.
func (s *Server) Set(p availability.Pair, available bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.overrides[p] = available
}

// Requests counts /server_types calls.
func (s *Server) Requests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/server_types"):
		s.serverTypes(w)
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/locations"):
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write(s.locations); err != nil {
			return
		}
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/pricing"):
		// The account the fixture was recorded with: euros, no VAT (gross == net).
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte(`{"pricing":{"currency":"EUR","vat_rate":"0.000000"}}`)); err != nil {
			return
		}
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/flip"):
		// POST /flip?pair=cax21@fsn1 toggles one pair (browser end-to-end runs).
		typ, loc, ok := strings.Cut(r.URL.Query().Get("pair"), "@")
		if !ok {
			http.Error(w, "pair=type@location", http.StatusBadRequest)
			return
		}
		p := availability.Pair{Provider: provider.Hetzner, ServerType: typ, Location: loc}
		s.mu.Lock()
		cur, set := s.overrides[p]
		if !set {
			cur = s.recorded(p)
		}
		s.overrides[p] = !cur
		s.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) recorded(p availability.Pair) bool {
	for _, t := range s.types {
		if t.Name != p.ServerType {
			continue
		}
		for _, l := range t.Locations {
			if l.Name == p.Location {
				return l.Available
			}
		}
	}
	return false
}

func (s *Server) serverTypes(w http.ResponseWriter) {
	s.mu.Lock()
	s.requests++
	out := make([]hcloud.ServerType, len(s.types))
	for i, t := range s.types {
		t.Locations = append([]hcloud.TypeLocation(nil), t.Locations...)
		for j, l := range t.Locations {
			if v, ok := s.overrides[availability.Pair{Provider: provider.Hetzner, ServerType: t.Name, Location: l.Name}]; ok {
				t.Locations[j].Available = v
			}
		}
		out[i] = t
	}
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("RateLimit-Limit", "3600")
	w.Header().Set("RateLimit-Remaining", "3599")
	if err := json.NewEncoder(w).Encode(typesResponse{ServerTypes: out}); err != nil {
		return
	}
}
