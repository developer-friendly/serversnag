// Package api serves /api/v1: the availability snapshot and stream, alert setup,
// management and one-click unsubscribe.
package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/cors"
	"github.com/meysam81/x/chimux"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/config"
	"github.com/developer-friendly/serversnag/internal/httperr"
	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/provider"
	"github.com/developer-friendly/serversnag/internal/token"
)

// StatsStore serves the 30-day history on type pages.
type StatsStore interface {
	TypeStats(ctx context.Context, id provider.ID, serverType string, since time.Time) ([]models.LocationStats, error)
}

// Deps is everything the API needs. Later features add their own fields.
type Deps struct {
	Snapshot func(provider.ID) availability.Snapshot
	Stats    StatsStore
	Cfg      *config.Config
	Log      *logger.Logger
	Now      func() time.Time // defaults to time.Now
	Hub      *Hub             // live stream; nil disables the route
	Altcha   *Altcha          // alert-setup proof of work; nil disables the route
	Subs     SubStore
	Testers  map[notify.Channel]Tester
	Mailer   ConfirmMailer // nil when email is off
	Tok      *token.Deriver
	Senders  map[notify.Channel]AlertSender // for test alerts
	// Adapters are the enabled providers: where and how to order comes from them.
	Adapters map[provider.ID]provider.Adapter
	Ready    func(ctx context.Context) error // /readyz: the database answers
	Version  string
	Digest   string
	// Web serves the site for every path the API does not own; nil (a build
	// without the site) leaves those paths a JSON 404.
	Web http.Handler
}

type server struct {
	Deps
	limCreate    *limiter
	limManage    *limiter
	limChallenge *limiter
	limRead      *limiter
}

// NewRouter builds the HTTP handler: /api/v1 plus /healthz and /metrics, and
// the site on every other path when the build carries it.
func NewRouter(d Deps) http.Handler {
	if d.Now == nil {
		d.Now = time.Now
	}
	s := &server{Deps: d, limCreate: newLimiter(10), limManage: newLimiter(30), limChallenge: newLimiter(60),
		// A tab reads every 30-60 s; this caps a scraper at 2 a second.
		limRead: newLimiterPer(120, time.Minute)}
	r := chimux.NewChi(
		chimux.WithLogger(d.Log),
		chimux.WithLoggingMiddleware(),
		// Headers carry the visitor's IP (CF-Connecting-IP): keep it out of logs.
		chimux.WithDisableLogHeaders(),
		chimux.WithMetrics(),
		chimux.WithHealthz(),
		chimux.WithDisableRealIP(),
	)
	withCORS := cors.Handler(cors.Options{
		AllowedOrigins: []string{d.Cfg.SiteURL},
		AllowedMethods: []string{http.MethodGet, http.MethodPost, http.MethodPatch, http.MethodDelete},
		AllowedHeaders: []string{"Authorization", "Content-Type"},
		MaxAge:         600,
	})
	r.Route("/api/v1", func(api chi.Router) {
		api.Use(withCORS, securityHeaders, bodyLimit)
		api.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) { httperr.MethodNotAllowed(w) })
		api.NotFound(notFound)
		s.routes(api)
	})
	r.Get("/readyz", s.readyz)
	r.NotFound(notFound)
	if d.Web != nil {
		// Anything under /api/ stays JSON: an API client never gets a web page.
		r.NotFound(func(w http.ResponseWriter, req *http.Request) {
			if strings.HasPrefix(req.URL.Path, "/api/") || (req.Method != http.MethodGet && req.Method != http.MethodHead) {
				notFound(w, req)
				return
			}
			d.Web.ServeHTTP(w, req)
		})
	}
	if d.Hub == nil {
		return r
	}
	// The live stream bypasses chimux's middleware: its metrics writer cannot
	// flush (no Unwrap), and an hour-long stream does not belong in request
	// latency histograms anyway. serversnag_sse_clients counts the streams.
	top := chi.NewRouter()
	top.With(withCORS, securityHeaders).Get("/api/v1/availability/stream", d.Hub.ServeHTTP)
	top.Mount("/", r)
	return top
}

func notFound(w http.ResponseWriter, _ *http.Request) { httperr.NotFound(w) }

func (s *server) routes(api chi.Router) {
	read := api.With(s.limRead.middleware)
	read.Get("/meta", s.meta)
	read.Get("/availability", s.availability)
	read.Get("/providers", s.providers)
	read.Get("/server-types/{name}", s.serverType)
	if s.Altcha != nil {
		api.With(s.limChallenge.middleware).Get("/altcha/challenge", s.Altcha.Challenge)
	}
	if s.Subs != nil && s.Altcha != nil && s.Tok != nil {
		api.With(s.limCreate.middleware).Post("/subscriptions", s.create)
		api.With(s.limManage.middleware).Post("/subscriptions/confirm", s.confirm)
		api.Group(func(m chi.Router) {
			m.Use(s.limManage.middleware)
			m.Get("/subscriptions/me", s.getMe)
			m.Patch("/subscriptions/me", s.patchMe)
			m.Delete("/subscriptions/me", s.deleteMe)
			m.Post("/subscriptions/me/test", s.testMe)
		})
		// RFC 8058 POSTs come from mail providers' shared servers: the
		// unsubscribe token (an HMAC) is the guard, not a per-IP limit.
		api.Post("/unsubscribe", s.unsubscribe)
		api.Get("/unsubscribe", s.unsubscribePage)
	}
}
