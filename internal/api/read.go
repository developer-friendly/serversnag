package api

import (
	"cmp"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/developer-friendly/serversnag/internal/availability"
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

// adapter resolves the request's provider: ?provider=, or Hetzner without
// one, which is what every client written before there were others asks
// for. It answers 404 and reports false for a provider not enabled here.
func adapterOf(w http.ResponseWriter, r *http.Request, adapters map[provider.ID]provider.Adapter) (provider.Adapter, bool) {
	id := provider.ID(cmp.Or(r.URL.Query().Get("provider"), string(provider.Hetzner)))
	a, ok := adapters[id]
	if !ok {
		httperr.WriteError(w, http.StatusNotFound, httperr.MsgUnknownProvider, httperr.CodeUnknownProvider)
	}
	return a, ok
}

func (s *server) availability(w http.ResponseWriter, r *http.Request) {
	a, ok := adapterOf(w, r, s.Adapters)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=1")
	httperr.WriteBody(w, http.StatusOK, AvailabilityBody(s.Snapshot(a.ID()), a, s.Now()))
}

func (s *server) providers(w http.ResponseWriter, _ *http.Request) {
	resp := ProvidersResponse{Providers: make([]ProviderBody, 0, len(s.Adapters))}
	for id, a := range s.Adapters {
		snap := s.Snapshot(id)
		types := map[string]struct{}{}
		for _, c := range snap.Cells {
			types[c.ServerType] = struct{}{}
		}
		resp.Providers = append(resp.Providers, ProviderBody{ID: string(id), Name: a.Name(), CheckedAt: rfc(snap.CheckedAt), ServerTypes: len(types)})
	}
	slices.SortFunc(resp.Providers, func(a, b ProviderBody) int { return cmp.Compare(a.ID, b.ID) })
	w.Header().Set("Cache-Control", "public, max-age=1")
	httperr.WriteBody(w, http.StatusOK, resp)
}

func (s *server) serverType(w http.ResponseWriter, r *http.Request) {
	a, ok := adapterOf(w, r, s.Adapters)
	if !ok {
		return
	}
	name := chi.URLParam(r, "name")
	body := AvailabilityBody(s.Snapshot(a.ID()), a, s.Now())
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
	stats, err := s.Stats.TypeStats(r.Context(), a.ID(), name, s.Now().Add(-statsWindow))
	if err != nil {
		s.Log.Error().Err(err).Str("server_type", name).Msg("type stats")
		httperr.Internal(w)
		return
	}
	resp.Stats = stats
	w.Header().Set("Cache-Control", "public, max-age=1")
	httperr.WriteBody(w, http.StatusOK, resp)
}

// AvailabilityBody shapes a provider's snapshot for the board: only types and
// locations that have a live cell, locations in the provider's order. Where
// and how to order each cell comes from the provider's adapter.
func AvailabilityBody(s availability.Snapshot, a provider.Adapter, now time.Time) AvailabilityResponse {
	hasType, hasLoc := map[string]bool{}, map[string]bool{}
	for _, c := range s.Cells {
		hasType[c.ServerType], hasLoc[c.Location] = true, true
	}
	out := AvailabilityResponse{
		Verdict:     Verdict(s, a.Name(), now),
		Locations:   []LocationBody{},
		ServerTypes: []ServerTypeBody{},
		Cells:       make([]CellBody, 0, len(s.Cells)),
		Provider:    string(a.ID()),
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
		if hasType[t.Name] {
			out.ServerTypes = append(out.ServerTypes, typeBody(a.ID(), t))
		}
	}
	// Arm64 leads the board: it is what most visitors come to snag.
	slices.SortStableFunc(out.ServerTypes, func(a, b ServerTypeBody) int {
		return cmp.Or(cmp.Compare(archRank(a.Architecture), archRank(b.Architecture)), cmp.Compare(a.Name, b.Name))
	})
	for _, c := range s.Cells {
		out.Cells = append(out.Cells, cellBody(a, c))
	}
	return out
}

// CellBodyFor shapes one pair's current cell (a bare one when it has none).
func CellBodyFor(s availability.Snapshot, a provider.Adapter, p availability.Pair) CellBody {
	for _, c := range s.Cells {
		if c.Pair == p {
			return cellBody(a, c)
		}
	}
	return cellBody(a, availability.Cell{Pair: p})
}

func cellBody(a provider.Adapter, c availability.Cell) CellBody {
	b := CellBody{
		ServerType: c.ServerType, Location: c.Location, Available: c.Available, ChangedAt: rfc(c.ChangedAt), PriceMonthly: c.PriceMonthly,
		Provider: string(c.Provider), Stock: string(c.Stock), LeadTime: c.LeadTime,
		OrderURL: a.OrderURL(c.ServerType, c.Location), Command: a.Command(c.ServerType, c.Location),
	}
	if !c.LastAvailableAt.IsZero() {
		v := rfc(c.LastAvailableAt)
		b.LastAvailableAt = &v
	}
	return b
}

func typeBody(id provider.ID, t provider.Product) ServerTypeBody {
	return ServerTypeBody{Name: t.Name, Description: t.Description, Cores: t.Cores, MemoryGB: t.MemoryGB, DiskGB: t.DiskGB,
		Architecture: t.Architecture, CPUType: t.CPUType, Category: t.Category, Provider: string(id)}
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
