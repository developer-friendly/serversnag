package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/dispatch"
	"github.com/developer-friendly/serversnag/internal/httperr"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/provider"
	"github.com/developer-friendly/serversnag/internal/token"
	"github.com/developer-friendly/serversnag/internal/tsid"
)

// AlertSender delivers one alert; the manage page uses it for test alerts.
type AlertSender interface {
	Send(ctx context.Context, d notify.Destination, a notify.Alert) error
}

// ManageResponse is GET /subscriptions/me. The target is masked.
type ManageResponse struct {
	ID          tsid.JSONID    `json:"id"`
	Channel     string         `json:"channel"`
	TargetLabel string         `json:"target_label"`
	Status      string         `json:"status"`
	Watches     []models.Watch `json:"watches"`
}

// PatchRequest edits watches, pauses or resumes.
type PatchRequest struct {
	Watches *[]models.Watch `json:"watches,omitempty"`
	Paused  *bool           `json:"paused,omitempty"`
}

// OKResponse is the body of an action with nothing else to say.
type OKResponse struct {
	OK bool `json:"ok"`
}

// authed resolves the Bearer manage token to its subscription, or answers 401.
func (s *server) authed(w http.ResponseWriter, r *http.Request) (models.Subscription, bool) {
	raw, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !found {
		httperr.Unauthorized(w)
		return models.Subscription{}, false
	}
	id, err := s.Tok.Parse(token.PurposeManage, strings.TrimSpace(raw))
	if err != nil {
		httperr.Unauthorized(w)
		return models.Subscription{}, false
	}
	sub, err := s.Subs.Get(r.Context(), id)
	switch {
	case errors.Is(err, models.ErrNotFound):
		httperr.Unauthorized(w)
		return models.Subscription{}, false
	case err != nil:
		s.Log.Error().Err(err).Msg("load subscription")
		httperr.Internal(w)
		return models.Subscription{}, false
	}
	return sub, true
}

func manageBody(sub models.Subscription) ManageResponse {
	ws := sub.Watches
	if ws == nil {
		ws = []models.Watch{}
	}
	return ManageResponse{ID: tsid.JSONID(sub.ID), Channel: sub.Channel, TargetLabel: targetLabel(sub), Status: sub.Status, Watches: ws}
}

// targetLabel shows enough to recognize a target without exposing it.
func targetLabel(sub models.Subscription) string {
	switch notify.Channel(sub.Channel) {
	case notify.ChannelEmail:
		at := strings.LastIndexByte(sub.Target, '@')
		if at < 1 {
			return "Email"
		}
		return sub.Target[:1] + "***" + sub.Target[at:]
	case notify.ChannelTelegram:
		return "Telegram chat"
	case notify.ChannelWebPush:
		return "This browser"
	default:
		u, err := url.Parse(sub.Target)
		if err != nil {
			return sub.Channel
		}
		return u.Host
	}
}

func (s *server) getMe(w http.ResponseWriter, r *http.Request) {
	sub, ok := s.authed(w, r)
	if !ok {
		return
	}
	httperr.WriteBody(w, http.StatusOK, manageBody(sub))
}

func (s *server) patchMe(w http.ResponseWriter, r *http.Request) {
	sub, ok := s.authed(w, r)
	if !ok {
		return
	}
	var req PatchRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Watches != nil {
		ws, msg, code := s.validWatches(*req.Watches, sub.Watches)
		if code != "" {
			httperr.BadRequest(w, msg, code)
			return
		}
		if err := s.Subs.ReplaceWatches(r.Context(), sub.ID, ws); err != nil {
			s.Log.Error().Err(err).Msg("replace watches")
			httperr.Internal(w)
			return
		}
	}
	// A disabled destination (failed deliveries) can be resumed, never paused.
	if req.Paused != nil && (sub.Status == "active" || sub.Status == "paused" || (sub.Status == "disabled" && !*req.Paused)) {
		if err := s.Subs.SetPaused(r.Context(), sub.ID, *req.Paused); err != nil {
			s.Log.Error().Err(err).Msg("set paused")
			httperr.Internal(w)
			return
		}
	}
	updated, err := s.Subs.Get(r.Context(), sub.ID)
	if err != nil {
		s.Log.Error().Err(err).Msg("reload subscription")
		httperr.Internal(w)
		return
	}
	httperr.WriteBody(w, http.StatusOK, manageBody(updated))
}

func (s *server) deleteMe(w http.ResponseWriter, r *http.Request) {
	sub, ok := s.authed(w, r)
	if !ok {
		return
	}
	s.remove(w, r, sub)
}

// remove hard-deletes and says goodbye to email subscribers.
func (s *server) remove(w http.ResponseWriter, r *http.Request, sub models.Subscription) {
	if err := s.Subs.Delete(r.Context(), sub.ID); err != nil && !errors.Is(err, models.ErrNotFound) {
		s.Log.Error().Err(err).Msg("delete subscription")
		httperr.Internal(w)
		return
	}
	if sub.Channel == string(notify.ChannelEmail) && s.Mailer != nil {
		if err := s.Mailer.SendGoodbye(r.Context(), sub.Target); err != nil {
			s.Log.Warn().Err(err).Msg("send goodbye email")
		}
	}
	httperr.WriteBody(w, http.StatusOK, OKResponse{OK: true})
}

// unsubscribe is RFC 8058 one-click: POST only, delete-only token.
// unsubscribePage answers a GET on the List-Unsubscribe URL, which mail
// clients without one-click POST open in a browser: it changes nothing and
// sends the user to a page with a confirm button. The token moves into the
// fragment so it never reaches the site's logs.
func (s *server) unsubscribePage(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, s.Cfg.SiteURL+"/unsubscribe/#t="+url.QueryEscape(r.URL.Query().Get("t")), http.StatusSeeOther)
}

func (s *server) unsubscribe(w http.ResponseWriter, r *http.Request) {
	id, err := s.Tok.Parse(token.PurposeUnsubscribe, r.URL.Query().Get("t"))
	if err != nil {
		httperr.Unauthorized(w)
		return
	}
	sub, err := s.Subs.Get(r.Context(), id)
	switch {
	case errors.Is(err, models.ErrNotFound):
		httperr.WriteBody(w, http.StatusOK, OKResponse{OK: true}) // already gone
	case err != nil:
		s.Log.Error().Err(err).Msg("load subscription")
		httperr.Internal(w)
	default:
		s.remove(w, r, sub)
	}
}

func (s *server) testMe(w http.ResponseWriter, r *http.Request) {
	sub, ok := s.authed(w, r)
	if !ok {
		return
	}
	snd, found := s.Senders[notify.Channel(sub.Channel)]
	if !found || len(sub.Watches) == 0 {
		httperr.BadRequest(w, httperr.MsgChannelDisabled, httperr.CodeChannelDisabled)
		return
	}
	// The first watch of a provider that is enabled here: only its adapter
	// can say where to order.
	i := slices.IndexFunc(sub.Watches, func(w models.Watch) bool { _, enabled := s.Adapters[providerOf(w)]; return enabled })
	if i < 0 {
		httperr.BadRequest(w, httperr.MsgUnknownProvider, httperr.CodeUnknownProvider)
		return
	}
	watch := sub.Watches[i]
	snap := s.Snapshot(providerOf(watch))
	a := dispatch.AlertFor(snap, s.Adapters[snap.Provider], availability.Change{Pair: samplePair(snap, watch), Available: true, At: time.Now(), Alert: true})
	a.Test = true
	a.ManageURL = s.manageURL(sub.ID)
	a.UnsubscribeURL = s.Cfg.APIBaseURL + "/api/v1/unsubscribe?t=" + s.Tok.Token(token.PurposeUnsubscribe, sub.ID)
	d := notify.Destination{ID: sub.ID, Channel: notify.Channel(sub.Channel), Target: sub.Target, Secret: sub.Secret}
	if err := snd.Send(r.Context(), d, a); err != nil {
		s.Log.Info().Err(err).Str("channel", sub.Channel).Msg("test alert failed")
		httperr.Unprocessable(w, httperr.MsgTestFailed, httperr.CodeTestFailed)
		return
	}
	httperr.WriteBody(w, http.StatusOK, OKResponse{OK: true})
}

// providerOf is the watch's provider: Hetzner when it names none.
func providerOf(w models.Watch) provider.ID {
	return provider.ID(cmp.Or(w.Provider, string(provider.Hetzner)))
}

// samplePair resolves a watch to a concrete pair of its provider's board s
// ("*" takes the type's first location).
func samplePair(s availability.Snapshot, w models.Watch) availability.Pair {
	p := availability.Pair{Provider: s.Provider, ServerType: w.ServerType, Location: w.Location}
	if w.Location != "*" {
		return p
	}
	for _, c := range s.Cells {
		if c.ServerType == w.ServerType {
			return c.Pair
		}
	}
	// The type is on no board right now: any place the provider sells in.
	if len(s.Locations) > 0 {
		p.Location = s.Locations[0].Name
	}
	return p
}
