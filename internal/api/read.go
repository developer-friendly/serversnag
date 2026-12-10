package api

import (
	"cmp"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/config"
	"github.com/developer-friendly/serversnag/internal/httperr"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/provider"
)

// StatsWindow is the history span of a server type's stats, shared by HTTP and MCP.
const StatsWindow = 30 * 24 * time.Hour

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

func (s *server) channelEnabled(ch notify.Channel) bool { return ChannelEnabled(s.Cfg, ch) }

// ChannelEnabled reports whether this deployment can deliver on ch.
func ChannelEnabled(cfg *config.Config, ch notify.Channel) bool {
	switch ch {
	case notify.ChannelTelegram:
		return cfg.TelegramEnabled()
	case notify.ChannelEmail:
		return cfg.EmailEnabled()
	case notify.ChannelWebPush:
		return cfg.PushEnabled()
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
	w.Header().Set("Cache-Control", "public, max-age=1")
	httperr.WriteBody(w, http.StatusOK, ProvidersBody(s.Snapshot, s.Adapters))
}

// ProvidersBody lists the enabled providers, sorted by id, with the size of
// each live board.
func ProvidersBody(snapOf func(provider.ID) availability.Snapshot, adapters map[provider.ID]provider.Adapter) ProvidersResponse {
	resp := ProvidersResponse{Providers: make([]ProviderBody, 0, len(adapters))}
	for id, a := range adapters {
		snap := snapOf(id)
		types := map[string]struct{}{}
		for _, c := range snap.Cells {
			types[c.ServerType] = struct{}{}
		}
		resp.Providers = append(resp.Providers, ProviderBody{ID: string(id), Name: a.Name(), CheckedAt: rfc(snap.CheckedAt), ServerTypes: len(types)})
	}
	slices.SortFunc(resp.Providers, func(a, b ProviderBody) int { return cmp.Compare(a.ID, b.ID) })
	return resp
}

func (s *server) serverType(w http.ResponseWriter, r *http.Request) {
	a, ok := adapterOf(w, r, s.Adapters)
	if !ok {
		return
	}
	name := chi.URLParam(r, "name")
	body := AvailabilityBody(s.Snapshot(a.ID()), a, s.Now()).BoardBody
	resp, found := ServerTypeCells(body, name)
	if !found {
		httperr.NotFound(w)
		return
	}
	stats, err := s.Stats.TypeStats(r.Context(), a.ID(), name, s.Now().Add(-StatsWindow))
	if err != nil {
		s.Log.Error().Err(err).Str("server_type", name).Msg("type stats")
		httperr.Internal(w)
		return
	}
	resp.Stats = stats
	w.Header().Set("Cache-Control", "public, max-age=1")
	httperr.WriteBody(w, http.StatusOK, resp)
}

// ServerTypeCells finds name on the board and collects its cells; Stats is
// left for the caller.
func ServerTypeCells(body BoardBody, name string) (ServerTypeResponse, bool) {
	resp := ServerTypeResponse{Cells: []CellBody{}, CheckedAt: body.CheckedAt, Stale: body.Stale}
	found := false
	for _, t := range body.ServerTypes {
		if t.Name == name {
			resp.ServerType, found = t, true
		}
	}
	if !found {
		return ServerTypeResponse{}, false
	}
	for _, c := range body.Cells {
		if c.ServerType == name {
			resp.Cells = append(resp.Cells, c)
		}
	}
	return resp, true
}

// AvailabilityBody shapes a provider's snapshot for the board: only types and
// locations that have a live cell, locations in the provider's order. Where
// and how to order each cell comes from the provider's adapter.
func AvailabilityBody(s availability.Snapshot, a provider.Adapter, now time.Time) AvailabilityResponse {
	hasType, hasLoc := map[string]bool{}, map[string]bool{}
	for _, c := range s.Cells {
		hasType[c.ServerType], hasLoc[c.Location] = true, true
	}
	w := a.Wording()
	stale := s.Stale(now)
	out := AvailabilityResponse{BoardBody: BoardBody{
		Stale:        stale,
		Verdict:      Verdict(s, a, now),
		Locations:    []LocationBody{},
		ServerTypes:  []ServerTypeBody{},
		Cells:        make([]CellBody, 0, len(s.Cells)),
		Provider:     string(a.ID()),
		ProviderName: a.Name(),
		OrderLabel:   a.OrderLabel(),
		PriceNote:    s.Prices.Note,
		Currency:     s.Prices.Currency,
		AlertNote:    w.AlertNote,
	}}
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
		out.Cells = append(out.Cells, cellBody(a, c, s.Prices, stale))
	}
	out.Groups = buildGroups(s, a, stale)
	return out
}

// CellBodyFor shapes one pair's current cell (a bare one when it has none);
// its state follows the snapshot's staleness at now.
func CellBodyFor(s availability.Snapshot, a provider.Adapter, p availability.Pair, now time.Time) CellBody {
	stale := s.Stale(now)
	for _, c := range s.Cells {
		if c.Pair == p {
			return cellBody(a, c, s.Prices, stale)
		}
	}
	return cellBody(a, availability.Cell{Pair: p}, s.Prices, stale)
}

// cellBody shapes one cell; prices and stale are its snapshot's.
func cellBody(a provider.Adapter, c availability.Cell, prices provider.Prices, stale bool) CellBody {
	b := CellBody{
		ServerType: c.ServerType, Location: c.Location, Available: c.Available, ChangedAt: rfc(c.ChangedAt),
		PriceMonthly: c.PriceMonthly, PriceLabel: prices.Monthly(c.PriceMonthly),
		Provider: string(c.Provider), Stock: string(c.Stock), LeadTime: c.LeadTime,
		OrderURL: a.OrderURL(c.ServerType, c.Location), Command: a.Command(c.ServerType, c.Location),
		State: stateFor(c.Available, c.Stock, c.LeadTime, stale),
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
