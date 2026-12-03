package api

import (
	"cmp"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/hcloud"
	"github.com/developer-friendly/serversnag/internal/httperr"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/provider"
)

const statsWindow = 30 * 24 * time.Hour

func (s *server) meta(w http.ResponseWriter, _ *http.Request) {
	m := MetaResponse{Channels: []string{}}
	for _, ch := range notify.Channels {
		if s.channelEnabled(ch) {
			m.Channels = append(m.Channels, string(ch))
		}
	}
	if s.Cfg.PushEnabled() {
		m.VapidPublicKey = s.Cfg.VAPIDPublicKey
	}
	if s.Cfg.TelegramEnabled() {
		m.TelegramBot = s.Cfg.TelegramBotUsername
	}
	httperr.WriteBody(w, http.StatusOK, m)
}

func (s *server) channelEnabled(ch notify.Channel) bool {
	switch ch {
	case notify.ChannelTelegram:
		return s.Cfg.TelegramEnabled()
	case notify.ChannelEmail:
		return s.Cfg.EmailEnabled()
	case notify.ChannelWebPush:
		return s.Cfg.PushEnabled()
	default:
		return true
	}
}

func (s *server) availability(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=1")
	httperr.WriteBody(w, http.StatusOK, AvailabilityBody(s.Snapshot(), s.Now()))
}

func (s *server) serverType(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	snap := s.Snapshot()
	body := AvailabilityBody(snap, s.Now())
	resp := ServerTypeResponse{Cells: []CellBody{}}
	found := false
	for _, t := range body.ServerTypes {
		if t.Name == name {
			resp.ServerType, found = t, true
		}
	}
	if !found {
		httperr.NotFound(w)
		return
	}
	for _, c := range body.Cells {
		if c.ServerType == name {
			resp.Cells = append(resp.Cells, c)
		}
	}
	stats, err := s.Stats.TypeStats(r.Context(), provider.Hetzner, name, s.Now().Add(-statsWindow))
	if err != nil {
		s.Log.Error().Err(err).Str("server_type", name).Msg("type stats")
		httperr.Internal(w)
		return
	}
	resp.Stats = stats
	w.Header().Set("Cache-Control", "public, max-age=1")
	httperr.WriteBody(w, http.StatusOK, resp)
}

// AvailabilityBody shapes a snapshot for the board: only types and locations
// that have a live (non-deprecated) cell, in Hetzner's order.
func AvailabilityBody(s availability.Snapshot, now time.Time) AvailabilityResponse {
	hasType, hasLoc := map[string]bool{}, map[string]bool{}
	for _, c := range s.Cells {
		hasType[c.ServerType], hasLoc[c.Location] = true, true
	}
	out := AvailabilityResponse{
		Verdict:     Verdict(s, now),
		Locations:   []LocationBody{},
		ServerTypes: []ServerTypeBody{},
		Cells:       make([]CellBody, 0, len(s.Cells)),
	}
	if !s.CheckedAt.IsZero() {
		out.CheckedAt = s.CheckedAt.UTC().Format(time.RFC3339)
	}
	for _, l := range s.Locations {
		if hasLoc[l.Name] {
			out.Locations = append(out.Locations, LocationBody{Name: l.Name, City: l.City, Country: l.Country})
		}
	}
	for _, t := range s.Types {
		if hasType[t.Name] && t.Deprecation == nil {
			out.ServerTypes = append(out.ServerTypes, typeBody(t))
		}
	}
	// Arm64 leads the board: it is what most visitors come to snag.
	slices.SortStableFunc(out.ServerTypes, func(a, b ServerTypeBody) int {
		return cmp.Or(cmp.Compare(archRank(a.Architecture), archRank(b.Architecture)), cmp.Compare(a.Name, b.Name))
	})
	for _, c := range s.Cells {
		out.Cells = append(out.Cells, cellBody(s, c))
	}
	return out
}

// CellBodyFor shapes one pair's current cell (zero value when unknown).
func CellBodyFor(s availability.Snapshot, p availability.Pair) CellBody {
	for _, c := range s.Cells {
		if c.Pair == p {
			return cellBody(s, c)
		}
	}
	return CellBody{ServerType: p.ServerType, Location: p.Location}
}

func cellBody(s availability.Snapshot, c availability.Cell) CellBody {
	b := CellBody{ServerType: c.ServerType, Location: c.Location, Available: c.Available, ChangedAt: rfc(c.ChangedAt)}
	if !c.LastAvailableAt.IsZero() {
		v := rfc(c.LastAvailableAt)
		b.LastAvailableAt = &v
	}
	for _, t := range s.Types {
		if t.Name != c.ServerType {
			continue
		}
		for _, p := range t.Prices {
			if p.Location == c.Location {
				b.PriceMonthly = p.PriceMonthly.Gross
			}
		}
	}
	return b
}

func typeBody(t hcloud.ServerType) ServerTypeBody {
	return ServerTypeBody{Name: t.Name, Description: t.Description, Cores: t.Cores, MemoryGB: t.Memory, DiskGB: t.Disk,
		Architecture: t.Architecture, CPUType: t.CPUType, Category: t.Category}
}

func rfc(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func archRank(arch string) int {
	if arch == "arm" {
		return 0
	}
	return 1
}
