package mcp

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/developer-friendly/serversnag/internal/api"
	"github.com/developer-friendly/serversnag/internal/httperr"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/provider"
)

const (
	toolAvailability = "get_availability"
	toolServerType   = "get_server_type"
	toolProviders    = "list_providers"
	toolPrepareAlert = "prepare_alert"

	// MaxAvailabilityCells caps the cells one get_availability call returns.
	MaxAvailabilityCells = 300
)

// staleNote tells agents what `stale` means; every read of the board carries it.
const staleNote = "When `stale` is true, the provider has not answered since `checked_at`: report availability as unknown, not as orderable."

const (
	descAvailability = "Whether server types can be ordered right now, per location, from the live board. " +
		"Only available pairs by default; set only_available to false to include sold-out ones. " +
		"At most 300 cells are returned: when `truncated` is true, narrow with provider, location or server_type. " + staleNote
	descServerType   = "One server type: its specs, its cell in every location and its 30-day history of how often and how long it was orderable. " + staleNote
	descProviders    = "The providers tracked here and how many server types each board holds."
	descPrepareAlert = "Prepare an alert and get a link: nothing is created, the person opens the link, reviews it and presses \"Turn on alerts\". " +
		"A call that mixes providers is refused: make one call per provider. A watch on location * covers the server everywhere it is sold. Prefer ntfy, email or Telegram; webhook, Discord and Slack targets are secret URLs that pass through chat history. " +
		"Telegram and web push ignore a target (the person links them on the site)."
)

// msgOneProvider refuses a draft that mixes providers: a link opens one
// provider's page, and that page's form holds that provider's server types.
const msgOneProvider = "One link holds one provider's alert. Make one prepare_alert call per provider."

// tools holds the handlers; each reads the in-memory board only.
type tools struct{ Deps }

func (t *tools) def(name, title, desc string) *sdk.Tool {
	closed := false
	return &sdk.Tool{Name: name, Title: title, Description: desc,
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &closed}}
}

// AvailabilityIn filters the board; every field is optional.
type AvailabilityIn struct {
	Provider      string `json:"provider,omitempty" jsonschema:"provider id, default hetzner (see list_providers)"`
	ServerType    string `json:"server_type,omitempty" jsonschema:"only this server type, e.g. cax21"`
	Location      string `json:"location,omitempty" jsonschema:"only this location code, e.g. fsn1"`
	OnlyAvailable *bool  `json:"only_available,omitempty" jsonschema:"default true: leave out sold-out pairs; false includes them"`
}

// AvailabilityOut is the filtered, capped board.
type AvailabilityOut struct {
	api.BoardBody
	Truncated bool `json:"truncated"`
}

// ServerTypeIn names one server type.
type ServerTypeIn struct {
	Name     string `json:"name" jsonschema:"server type name, e.g. cax21"`
	Provider string `json:"provider,omitempty" jsonschema:"provider id, default hetzner"`
}

// ProvidersIn takes nothing.
type ProvidersIn struct{}

// WatchIn is one server type and location to watch.
type WatchIn struct {
	Provider   string `json:"provider,omitempty" jsonschema:"provider id, default hetzner (see list_providers); the same for every watch in one call"`
	ServerType string `json:"server_type" jsonschema:"server type name from get_availability"`
	Location   string `json:"location" jsonschema:"location code from get_availability, or * for any location"`
}

// PrepareAlertIn is a draft alert.
type PrepareAlertIn struct {
	Channel string    `json:"channel" jsonschema:"ntfy, email, telegram, webpush, webhook, discord or slack"`
	Target  string    `json:"target,omitempty" jsonschema:"where alerts go: email address, ntfy topic URL or webhook URL; ignored for telegram and webpush"`
	Watches []WatchIn `json:"watches" jsonschema:"up to 50 server type and location pairs"`
}

// PrepareAlertOut is the link the person opens; nothing exists until they do.
type PrepareAlertOut struct {
	URL     string `json:"url"`
	Summary string `json:"summary"`
}

// run counts the call's outcome and keeps failures as tool errors, never
// protocol errors.
func (t *tools) run(tool string, res *sdk.CallToolResult) *sdk.CallToolResult {
	outcome := outcomeOK
	if res != nil && res.IsError {
		outcome = outcomeToolError
	}
	toolCalls.WithLabelValues(tool, outcome).Inc()
	return res
}

func fail(msg string) *sdk.CallToolResult {
	return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: msg}}}
}

// board resolves the provider (hetzner when omitted) and shapes its snapshot.
func (t *tools) board(prov string) (api.BoardBody, provider.Adapter, string) {
	id := provider.ID(cmp.Or(norm(prov), string(provider.Hetzner)))
	a, ok := t.Adapters[id]
	if !ok {
		return api.BoardBody{}, nil, httperr.MsgUnknownProvider
	}
	return api.AvailabilityBody(t.Snapshot(id), a, t.Now()).BoardBody, a, ""
}

func norm(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func (t *tools) getAvailability(_ context.Context, _ *sdk.CallToolRequest, in AvailabilityIn) (*sdk.CallToolResult, AvailabilityOut, error) {
	body, _, msg := t.board(in.Provider)
	if msg != "" {
		return t.run(toolAvailability, fail(msg)), AvailabilityOut{}, nil
	}
	st, loc := norm(in.ServerType), norm(in.Location)
	if st != "" && !hasType(body, st) || loc != "" && !hasLocation(body, loc) {
		return t.run(toolAvailability, fail(httperr.MsgUnknownPair+" Call get_availability to see valid pairs.")), AvailabilityOut{}, nil
	}
	onlyAvailable := in.OnlyAvailable == nil || *in.OnlyAvailable
	var out AvailabilityOut
	kept := make([]api.CellBody, 0, len(body.Cells))
	for _, c := range body.Cells {
		if st != "" && c.ServerType != st || loc != "" && c.Location != loc || onlyAvailable && !c.Available {
			continue
		}
		if len(kept) == MaxAvailabilityCells {
			out.Truncated = true
			break
		}
		kept = append(kept, c)
	}
	hasT, hasL := map[string]bool{}, map[string]bool{}
	for _, c := range kept {
		hasT[c.ServerType], hasL[c.Location] = true, true
	}
	out.BoardBody = body
	out.Cells = kept
	out.Locations = out.Locations[:0:0]
	for _, l := range body.Locations {
		if hasL[l.Name] {
			out.Locations = append(out.Locations, l)
		}
	}
	out.ServerTypes = out.ServerTypes[:0:0]
	for _, ty := range body.ServerTypes {
		if hasT[ty.Name] {
			out.ServerTypes = append(out.ServerTypes, ty)
		}
	}
	if out.Locations == nil {
		out.Locations = []api.LocationBody{}
	}
	if out.ServerTypes == nil {
		out.ServerTypes = []api.ServerTypeBody{}
	}
	return t.run(toolAvailability, nil), out, nil
}

func hasType(b api.BoardBody, name string) bool {
	for _, ty := range b.ServerTypes {
		if ty.Name == name {
			return true
		}
	}
	return false
}

func hasLocation(b api.BoardBody, name string) bool {
	for _, l := range b.Locations {
		if l.Name == name {
			return true
		}
	}
	return false
}

func (t *tools) getServerType(ctx context.Context, _ *sdk.CallToolRequest, in ServerTypeIn) (*sdk.CallToolResult, api.ServerTypeResponse, error) {
	body, a, msg := t.board(in.Provider)
	if msg != "" {
		return t.run(toolServerType, fail(msg)), api.ServerTypeResponse{}, nil
	}
	name := norm(in.Name)
	resp, found := api.ServerTypeCells(body, name)
	if !found {
		return t.run(toolServerType, fail(httperr.MsgNotFound)), api.ServerTypeResponse{}, nil
	}
	stats, err := t.Stats.TypeStats(ctx, a.ID(), name, t.Now().Add(-api.StatsWindow))
	if err != nil {
		t.Log.Error().Err(err).Str("server_type", name).Msg("mcp type stats")
		return t.run(toolServerType, fail(httperr.MsgInternal)), api.ServerTypeResponse{}, nil
	}
	resp.Stats = stats
	return t.run(toolServerType, nil), resp, nil
}

func (t *tools) listProviders(context.Context, *sdk.CallToolRequest, ProvidersIn) (*sdk.CallToolResult, api.ProvidersResponse, error) {
	return t.run(toolProviders, nil), api.ProvidersBody(t.Snapshot, t.Adapters), nil
}

func (t *tools) prepareAlert(_ context.Context, _ *sdk.CallToolRequest, in PrepareAlertIn) (*sdk.CallToolResult, PrepareAlertOut, error) {
	bad := func(msg string) (*sdk.CallToolResult, PrepareAlertOut, error) {
		return t.run(toolPrepareAlert, fail(msg)), PrepareAlertOut{}, nil
	}
	ch, ok := notify.ParseChannel(norm(in.Channel))
	if !ok || !api.ChannelEnabled(t.Cfg, ch) {
		return bad(httperr.MsgChannelDisabled)
	}
	raw := make([]models.Watch, len(in.Watches))
	id := provider.Hetzner
	for i, w := range in.Watches {
		p := provider.ID(cmp.Or(norm(w.Provider), string(provider.Hetzner)))
		if _, tracked := t.Adapters[p]; !tracked {
			return bad(httperr.MsgUnknownProvider)
		}
		if i > 0 && p != id {
			return bad(msgOneProvider)
		}
		id = p
		raw[i] = models.Watch{Provider: w.Provider, ServerType: w.ServerType, Location: w.Location}
	}
	watches, msg, _ := api.ValidateWatches(t.Snapshot, t.Adapters, raw, nil)
	if msg != "" {
		if msg == httperr.MsgUnknownPair {
			msg += " Call get_availability to see valid pairs."
		}
		return bad(msg)
	}
	watches = everywhere(watches, api.AvailabilityBody(t.Snapshot(id), t.Adapters[id], t.Now()).Groups)
	if len(watches) > api.MaxWatches {
		return bad(httperr.MsgTooManyWatches)
	}
	target, ignored := "", false
	switch ch {
	case notify.ChannelTelegram, notify.ChannelWebPush:
		ignored = strings.TrimSpace(in.Target) != ""
	case notify.ChannelNtfy:
		if strings.TrimSpace(in.Target) != "" {
			var err error
			if target, err = notify.NormalizeTarget(ch, in.Target); err != nil {
				return bad(httperr.MsgInvalidTarget)
			}
		}
	default:
		var err error
		if target, err = notify.NormalizeTarget(ch, in.Target); err != nil {
			return bad(httperr.MsgInvalidTarget)
		}
	}
	// Normalising can grow a target (an "é" becomes "%C3%A9") past what the site
	// accepts, and the link would open an empty form. len counts bytes, never
	// fewer than the site's UTF-16 count.
	if len(target) > notify.MaxTargetLen {
		return bad(httperr.MsgInvalidTarget)
	}
	link, err := SetupURL(t.Cfg.SiteURL, id, Draft{V: DraftVersion, Channel: string(ch), Target: target, Watches: watches})
	if errors.Is(err, ErrDraftTooLarge) {
		// A target full of JSON-escaped characters can still overflow the link.
		return bad(httperr.MsgInvalidTarget)
	}
	if err != nil {
		t.Log.Error().Err(err).Msg("mcp setup url")
		return bad(httperr.MsgInternal)
	}
	return t.run(toolPrepareAlert, nil), PrepareAlertOut{URL: link, Summary: summary(ch, target, len(watches), ignored)}, nil
}

// everywhere widens a "*" watch to every plan code of its board row. A
// provider can sell one server under several plan codes, one for each group of
// locations, and "any location" means the server, as it does on the site.
func everywhere(watches []models.Watch, groups []api.GroupBody) []models.Watch {
	rowOf := map[string][]string{}
	for _, g := range groups {
		for _, r := range g.Rows {
			for _, code := range r.ServerTypes {
				rowOf[code] = r.ServerTypes
			}
		}
	}
	seen := map[models.Watch]bool{}
	out := make([]models.Watch, 0, len(watches))
	for _, w := range watches {
		codes := []string{w.ServerType}
		if w.Location == "*" && len(rowOf[w.ServerType]) > 0 {
			codes = rowOf[w.ServerType]
		}
		for _, code := range codes {
			w.ServerType = code
			if !seen[w] {
				seen[w] = true
				out = append(out, w)
			}
		}
	}
	return out
}

// summary tells the person what the link holds: an email address in full, a
// URL target (webhook, Discord, Slack, ntfy) by its host only, since its path
// or topic is the secret.
func summary(ch notify.Channel, target string, pairs int, ignored bool) string {
	var b strings.Builder
	b.WriteString("Draft ")
	b.WriteString(string(ch))
	b.WriteString(" alert for ")
	b.WriteString(plural(pairs, "pair"))
	switch ch {
	case notify.ChannelEmail:
		b.WriteString(" to " + target)
	case notify.ChannelTelegram, notify.ChannelWebPush:
		// No target: the person links these on the site.
	default:
		if u, err := url.Parse(target); err == nil && u.Host != "" {
			b.WriteString(" to " + u.Host)
		}
	}
	b.WriteString(". Nothing is turned on yet: open the link, review it and press \"Turn on alerts\".")
	if ignored {
		b.WriteString(" (target ignored for " + string(ch) + ")")
	}
	return b.String()
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}
