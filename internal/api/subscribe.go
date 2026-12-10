package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/httperr"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/provider"
	"github.com/developer-friendly/serversnag/internal/token"
	"github.com/developer-friendly/serversnag/internal/tsid"
)

const (
	// MaxWatches caps the watches one destination may hold.
	MaxWatches = 50
	// emailsPerAddress is the confirmation emails one inbox gets per day.
	emailsPerAddress = 3
	// maxPerTarget caps the live destinations one host (webhook, ntfy) or one
	// exact target may hold: nobody turns the sender into a flood tool.
	maxPerTarget = 10
	verifyTTL    = 24 * time.Hour
)

// Tester sends a channel's verification message.
type Tester interface {
	SendTest(ctx context.Context, d notify.Destination, text string) error
}

// ConfirmMailer sends the double opt-in and goodbye emails.
type ConfirmMailer interface {
	// reports names who reports what: "Hetzner reports your server types orderable".
	SendConfirm(ctx context.Context, to, confirmURL, reports string) error
	SendGoodbye(ctx context.Context, to string) error
}

// SubStore owns destinations and their watches.
type SubStore interface {
	CreatePending(ctx context.Context, ch notify.Channel, target, targetHash, verifyHash string, expires time.Time, watches []models.Watch) (int64, error)
	// CreateActive always stores a new destination, even for a target that is
	// already subscribed: whether it is must not be observable.
	CreateActive(ctx context.Context, ch notify.Channel, target, targetHash, secret string, watches []models.Watch) (int64, error)
	// CountForTarget counts the live destinations on target's party (host or exact target).
	CountForTarget(ctx context.Context, ch notify.Channel, target string) (int, error)
	// ConfirmEmail activates (or merges) the pending destination; models.ErrNotFound when unknown or expired.
	ConfirmEmail(ctx context.Context, verifyHash string, now time.Time) (int64, error)
	Get(ctx context.Context, id int64) (models.Subscription, error)
	ReplaceWatches(ctx context.Context, id int64, watches []models.Watch) error
	SetPaused(ctx context.Context, id int64, paused bool) error
	Delete(ctx context.Context, id int64) error
	// ReserveEmailSend records a confirmation email to the address behind key
	// and reports whether it fits the per-address and daily limits (persisted).
	ReserveEmailSend(ctx context.Context, key string, now time.Time, perAddress, dailyCap int) (bool, error)
}

// CreateRequest is POST /subscriptions.
type CreateRequest struct {
	Channel string         `json:"channel"`
	Target  string         `json:"target"`
	Watches []models.Watch `json:"watches"`
	Altcha  string         `json:"altcha"`
}

// NextStep tells the site what the user does next.
type NextStep struct {
	Kind string `json:"kind"` // check_email | open_url | done
	URL  string `json:"url"`
}

// CreateResponse answers an alert setup.
type CreateResponse struct {
	ID            tsid.JSONID `json:"id"`
	Status        string      `json:"status"`
	Next          NextStep    `json:"next"`
	ManageURL     string      `json:"manage_url"`
	WebhookSecret string      `json:"webhook_secret"`
}

// ConfirmRequest is POST /subscriptions/confirm.
type ConfirmRequest struct {
	Token string `json:"token"`
}

// ConfirmResponse carries the manage link once ownership is proven.
type ConfirmResponse struct {
	ManageURL string `json:"manage_url"`
}

func (s *server) manageURL(id int64) string {
	return s.Cfg.SiteURL + "/manage/#t=" + s.Tok.Token(token.PurposeManage, id)
}

func (s *server) create(w http.ResponseWriter, r *http.Request) {
	var req CreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	ch, ok := notify.ParseChannel(req.Channel)
	if !ok || !s.channelEnabled(ch) {
		httperr.BadRequest(w, httperr.MsgChannelDisabled, httperr.CodeChannelDisabled)
		return
	}
	watches, msg, code := s.validWatches(req.Watches, nil)
	if code != "" {
		httperr.BadRequest(w, msg, code)
		return
	}
	var target string
	if ch != notify.ChannelTelegram {
		t, err := notify.NormalizeTarget(ch, req.Target)
		if err != nil {
			httperr.BadRequest(w, httperr.MsgInvalidTarget, httperr.CodeInvalidTarget)
			return
		}
		target = t
	}
	// ALTCHA last: a typo above must not spend the user's solved challenge.
	if err := s.Altcha.Verify(r.Context(), req.Altcha); err != nil {
		if !errors.Is(err, ErrAltchaInvalid) && !errors.Is(err, ErrAltchaReplay) {
			s.Log.Error().Err(err).Msg("verify altcha")
		}
		httperr.BadRequest(w, httperr.MsgAltcha, httperr.CodeAltcha)
		return
	}
	switch ch {
	case notify.ChannelTelegram:
		s.createPending(w, r, ch, "", watches)
	case notify.ChannelEmail:
		ok, err := s.Subs.ReserveEmailSend(r.Context(), notify.LimitKey(target), s.Now(), emailsPerAddress, s.Cfg.EmailDailyCap)
		if err != nil {
			s.Log.Error().Err(err).Msg("reserve confirmation email")
			httperr.Internal(w)
			return
		}
		if !ok {
			httperr.TooManyRequests(w)
			return
		}
		s.createPending(w, r, ch, target, watches)
	default:
		s.createActive(w, r, ch, target, watches)
	}
}

// reports names who reports what for these watches, as the set-up messages
// say it: "Hetzner reports your server types orderable".
func (s *server) reports(watches []models.Watch) string {
	ids := make([]provider.ID, len(watches))
	for i, w := range watches {
		ids[i] = provider.ID(w.Provider)
	}
	return provider.SetupFor(s.Adapters, ids).Reports()
}

func (s *server) createPending(w http.ResponseWriter, r *http.Request, ch notify.Channel, target string, watches []models.Watch) {
	plain, hash, err := token.NewVerify()
	if err != nil {
		s.Log.Error().Err(err).Msg("verify token")
		httperr.Internal(w)
		return
	}
	targetHash := ""
	if target != "" {
		targetHash = notify.TargetHash(ch, target)
	}
	id, err := s.Subs.CreatePending(r.Context(), ch, target, targetHash, hash, s.Now().Add(verifyTTL), watches)
	if err != nil {
		s.Log.Error().Err(err).Str("channel", string(ch)).Msg("create pending destination")
		httperr.Internal(w)
		return
	}
	resp := CreateResponse{ID: tsid.JSONID(id), Status: "pending"}
	switch ch {
	case notify.ChannelTelegram:
		resp.Next = NextStep{Kind: "open_url", URL: "https://t.me/" + s.Cfg.TelegramBotUsername + "?start=" + plain}
	default:
		if err := s.Mailer.SendConfirm(r.Context(), target, s.Cfg.SiteURL+"/confirm/#t="+plain, s.reports(watches)); err != nil {
			s.Log.Error().Err(err).Msg("send confirmation email")
			httperr.Internal(w)
			return
		}
		resp.Next = NextStep{Kind: "check_email"}
	}
	httperr.WriteBody(w, http.StatusCreated, resp)
}

func (s *server) createActive(w http.ResponseWriter, r *http.Request, ch notify.Channel, target string, watches []models.Watch) {
	n, err := s.Subs.CountForTarget(r.Context(), ch, target)
	if err != nil {
		s.Log.Error().Err(err).Str("channel", string(ch)).Msg("count destinations for target")
		httperr.Internal(w)
		return
	}
	if n >= maxPerTarget {
		httperr.BadRequest(w, httperr.MsgInvalidTarget, httperr.CodeInvalidTarget)
		return
	}
	var secret string
	if ch == notify.ChannelWebhook {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			httperr.Internal(w)
			return
		}
		secret = hex.EncodeToString(b)
	}
	if t, ok := s.Testers[ch]; ok {
		if err := t.SendTest(r.Context(), notify.Destination{Channel: ch, Target: target, Secret: secret}, notify.TestText(s.reports(watches))); err != nil {
			s.Log.Info().Err(err).Str("channel", string(ch)).Msg("setup test message failed")
			httperr.Unprocessable(w, httperr.MsgTestFailed, httperr.CodeTestFailed)
			return
		}
	}
	id, err := s.Subs.CreateActive(r.Context(), ch, target, notify.TargetHash(ch, target), secret, watches)
	if err != nil {
		s.Log.Error().Err(err).Str("channel", string(ch)).Msg("create destination")
		httperr.Internal(w)
		return
	}
	httperr.WriteBody(w, http.StatusCreated, CreateResponse{
		ID: tsid.JSONID(id), Status: "active", Next: NextStep{Kind: "done"}, ManageURL: s.manageURL(id), WebhookSecret: secret,
	})
}

func (s *server) confirm(w http.ResponseWriter, r *http.Request) {
	var req ConfirmRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	id, err := s.Subs.ConfirmEmail(r.Context(), token.HashVerify(strings.TrimSpace(req.Token)), s.Now())
	switch {
	case errors.Is(err, models.ErrNotFound):
		httperr.Gone(w, httperr.MsgLinkInvalid, httperr.CodeLinkInvalid)
	case err != nil:
		s.Log.Error().Err(err).Msg("confirm email")
		httperr.Internal(w)
	default:
		httperr.WriteBody(w, http.StatusOK, ConfirmResponse{ManageURL: s.manageURL(id)})
	}
}

// validWatches lowercases, dedupes and checks every pair against the live
// board of its provider; it returns the cleaned list or an error message and
// code. A watch without a provider is Hetzner's. A watch of a provider that
// is not enabled here passes only when the destination already holds it
// (held), so that editing alerts never drops one.
func (s *server) validWatches(in, held []models.Watch) (watches []models.Watch, msg, code string) {
	return ValidateWatches(s.Snapshot, s.Adapters, in, held)
}

// ValidateWatches is validWatches for callers outside the HTTP server (MCP):
// snap and adapters are the tracker and the enabled providers.
func ValidateWatches(snap func(provider.ID) availability.Snapshot, adapters map[provider.ID]provider.Adapter, in, held []models.Watch) (watches []models.Watch, msg, code string) {
	if len(in) == 0 {
		return nil, httperr.MsgNoWatches, httperr.CodeNoWatches
	}
	if len(in) > MaxWatches {
		return nil, httperr.MsgTooManyWatches, httperr.CodeTooManyWatches
	}
	type board struct {
		live  map[availability.Pair]bool
		types map[string]bool
	}
	boards := map[provider.ID]board{}
	seen := map[models.Watch]bool{}
	for _, w := range in {
		w = models.Watch{
			Provider:   cmp.Or(strings.ToLower(strings.TrimSpace(w.Provider)), string(provider.Hetzner)),
			ServerType: strings.ToLower(strings.TrimSpace(w.ServerType)),
			Location:   strings.ToLower(strings.TrimSpace(w.Location)),
		}
		id := provider.ID(w.Provider)
		var ok bool
		if _, enabled := adapters[id]; enabled {
			b, loaded := boards[id]
			if !loaded {
				b = board{live: map[availability.Pair]bool{}, types: map[string]bool{}}
				for _, c := range snap(id).Cells {
					b.live[c.Pair] = true
					b.types[c.ServerType] = true
				}
				boards[id] = b
			}
			ok = b.types[w.ServerType] && (w.Location == "*" || b.live[availability.Pair{Provider: id, ServerType: w.ServerType, Location: w.Location}])
		} else {
			ok = slices.Contains(held, w)
		}
		if !ok {
			return nil, httperr.MsgUnknownPair, httperr.CodeUnknownPair
		}
		if !seen[w] {
			seen[w] = true
			watches = append(watches, w)
		}
	}
	return watches, "", ""
}
