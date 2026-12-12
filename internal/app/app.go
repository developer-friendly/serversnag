// Package app wires ServerSnag together: storage, poller, dispatcher, bot,
// API and retention, with graceful shutdown.
package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/wneessen/go-mail"

	"github.com/developer-friendly/serversnag/internal/api"
	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/bot"
	"github.com/developer-friendly/serversnag/internal/buildinfo"
	"github.com/developer-friendly/serversnag/internal/config"
	"github.com/developer-friendly/serversnag/internal/dispatch"
	"github.com/developer-friendly/serversnag/internal/hcloud"
	"github.com/developer-friendly/serversnag/internal/httpclient"
	"github.com/developer-friendly/serversnag/internal/jobs"
	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/mailer"
	"github.com/developer-friendly/serversnag/internal/mcp"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/notify/discord"
	"github.com/developer-friendly/serversnag/internal/notify/email"
	"github.com/developer-friendly/serversnag/internal/notify/ntfy"
	"github.com/developer-friendly/serversnag/internal/notify/slack"
	"github.com/developer-friendly/serversnag/internal/notify/telegram"
	"github.com/developer-friendly/serversnag/internal/notify/webhook"
	"github.com/developer-friendly/serversnag/internal/notify/webpush"
	"github.com/developer-friendly/serversnag/internal/provider"
	"github.com/developer-friendly/serversnag/internal/provider/hetzner"
	"github.com/developer-friendly/serversnag/internal/provider/ovh"
	"github.com/developer-friendly/serversnag/internal/storage"
	"github.com/developer-friendly/serversnag/internal/token"
	"github.com/developer-friendly/serversnag/internal/web"
)

const (
	softShutdown = 10 * time.Second
	hardShutdown = 20 * time.Second
	sendTimeout  = 5 * time.Second
	pollTimeout  = 60 * time.Second
	altchaCost   = 5000
	altchaTTL    = 10 * time.Minute
)

// App is the running service.
type App struct {
	cfg        *config.Config
	log        *logger.Logger
	db         *sql.DB
	pollers    []*availability.Poller
	dispatcher *dispatch.Dispatcher
	bot        *bot.Bot
	handler    http.Handler
}

// source is one provider to track and how often to ask it.
type source struct {
	adapter  provider.Adapter
	interval time.Duration
}

// Option adjusts how the app is built.
type Option func(*[]source)

// WithAdapter tracks one more provider, asked every interval. The providers
// of a real run come from PROVIDERS; this is how a test adds its own.
func WithAdapter(a provider.Adapter, interval time.Duration) Option {
	return func(s *[]source) { *s = append(*s, source{a, interval}) }
}

// New opens storage, restores state and builds every component.
func New(ctx context.Context, cfg *config.Config, log *logger.Logger, version string, opts ...Option) (*App, error) {
	digest, err := buildinfo.ExecutableDigest()
	if err != nil {
		log.Warn().Err(err).Msg("executable digest unavailable")
	}
	sqlDB, err := storage.Open(ctx, cfg.DatabasePath)
	if err != nil {
		return nil, err
	}
	switch err := storage.Migrate(sqlDB); {
	case errors.Is(err, storage.ErrSchemaAhead):
		log.Warn().Err(err).Msg("running on a newer schema (rollback); migrations are expand-only")
	case err != nil:
		return nil, errors.Join(err, sqlDB.Close())
	}
	// One adapter per provider PROVIDERS lists and this version knows. Each
	// is polled on its own: a slow or failing one never delays another.
	fixed := httpclient.New(sendTimeout)
	var sources []source
	enabled, unknown := cfg.EnabledProviders()
	for _, id := range unknown {
		log.Warn().Str("provider", string(id)).Msg("PROVIDERS names a provider this version does not know; skipped")
	}
	if !slices.Contains(enabled, provider.Hetzner) {
		// The site and every older client ask without naming a provider,
		// which means Hetzner: say loudly that those requests now get a 404.
		log.Warn().Msg("PROVIDERS does not list hetzner: its board and alerts are off, and requests without ?provider= are answered 404. To add a provider, list it next to hetzner")
	}
	if slices.Contains(enabled, provider.Hetzner) {
		hc := hcloud.New(cfg.HCloudToken, hcloud.WithBaseURL(cfg.HCloudAPIBaseURL), hcloud.WithHTTPClient(fixed))
		sources = append(sources, source{hetzner.New(hc, log), time.Duration(cfg.PollIntervalSeconds) * time.Second})
	}
	if slices.Contains(enabled, provider.OVH) {
		sources = append(sources, source{ovh.New(cfg.OVHAPIBaseURL, cfg.OVHRangeList(), log), time.Duration(cfg.OVHPollIntervalSeconds) * time.Second})
	}
	for _, opt := range opts {
		opt(&sources)
	}
	adapters := map[provider.ID]provider.Adapter{}
	ids := make([]provider.ID, 0, len(sources))
	for _, s := range sources {
		adapters[s.adapter.ID()] = s.adapter
		ids = append(ids, s.adapter.ID())
	}

	pairs := storage.NewAvailabilityStore(sqlDB)
	if err := pairs.BridgeLegacyCatalog(ctx); err != nil {
		return nil, errors.Join(err, sqlDB.Close())
	}
	tracker := availability.NewTracker(pairs, log, ids...)
	if err := tracker.Load(ctx); err != nil {
		return nil, errors.Join(err, sqlDB.Close())
	}
	tok := token.NewDeriver(cfg.TokenHMACKey)

	// User-chosen URLs go through the anti-SSRF client unless a local run
	// (SITE_URL on localhost, enforced by config) asks otherwise.
	userClient := httpclient.NewSafe(sendTimeout)
	if cfg.DevAllowPrivateTargets {
		userClient = httpclient.New(sendTimeout)
	}

	senders := map[notify.Channel]dispatch.Sender{}
	testers := map[notify.Channel]api.Tester{}
	addBoth := func(ch notify.Channel, s interface {
		dispatch.Sender
		api.Tester
	}) {
		senders[ch], testers[ch] = s, s
	}
	addBoth(notify.ChannelDiscord, discord.New(fixed))
	addBoth(notify.ChannelSlack, slack.New(fixed))
	addBoth(notify.ChannelNtfy, ntfy.New(userClient))
	addBoth(notify.ChannelWebhook, webhook.New(userClient))

	a := &App{cfg: cfg, log: log, db: sqlDB}
	if cfg.TelegramEnabled() {
		tg := telegram.NewAPI(fixed, httpclient.New(pollTimeout), cfg.TelegramBotToken, telegram.WithAPIBase(cfg.TelegramAPIBaseURL))
		senders[notify.ChannelTelegram] = telegram.NewSender(tg)
		a.bot = bot.NewBot(tg, storage.NewBotStore(sqlDB), adapters, tok, cfg.SiteURL, log)
	}
	if cfg.PushEnabled() {
		senders[notify.ChannelWebPush] = webpush.New(userClient, cfg.VAPIDPublicKey, cfg.VAPIDPrivateKey, cfg.VAPIDSubject)
	}
	var confirmMailer api.ConfirmMailer
	if cfg.EmailEnabled() {
		policy := mail.TLSMandatory
		if cfg.SMTPTLSPolicy == "opportunistic" {
			policy = mail.TLSOpportunistic
		}
		m, err := mailer.New(mailer.Config{
			Host: cfg.SMTPHost, Port: cfg.SMTPPort, Username: cfg.SMTPUsername, Password: cfg.SMTPPassword,
			From: cfg.MailFrom, ReplyTo: cfg.MailReplyTo, LegalName: cfg.LegalName, PostalAddress: cfg.PostalAddress, SiteURL: cfg.SiteURL,
		}, mailer.WithTLSPolicy(policy))
		if err != nil {
			return nil, errors.Join(err, sqlDB.Close())
		}
		senders[notify.ChannelEmail] = email.New(m)
		confirmMailer = m
	}

	a.dispatcher = dispatch.New(storage.NewDispatchStore(sqlDB), senders, tracker.Snapshot, adapters, tok,
		dispatch.DefaultConfig(cfg.SiteURL, cfg.APIBaseURL), log)
	hub := api.NewHub(2000, 10, tracker.Snapshot, adapters, time.Now, log)
	for _, s := range sources {
		a.pollers = append(a.pollers, availability.NewPoller(s.adapter, tracker, s.interval, log, a.dispatcher.Handle, hub.Publish))
	}

	alertSenders := map[notify.Channel]api.AlertSender{}
	for ch, s := range senders {
		alertSenders[ch] = s
	}
	apiRouter := api.NewRouter(api.Deps{
		Snapshot: tracker.Snapshot,
		Stats:    storage.NewStatsStore(sqlDB),
		Cfg:      cfg,
		Log:      log,
		Hub:      hub,
		Altcha:   api.NewAltcha(api.AltchaConfig{HMACKey: cfg.AltchaHMACKey, TTL: altchaTTL, Cost: altchaCost}, storage.NewAltchaStore(sqlDB)),
		Subs:     storage.NewSubStore(sqlDB),
		Testers:  testers,
		Mailer:   confirmMailer,
		Tok:      tok,
		Adapters: adapters,
		Senders:  alertSenders,
		Ready:    sqlDB.PingContext,
		Version:  version,
		Digest:   digest,
		Web:      web.Handler(),
	})
	// MCP answers on its own host only. Without MCP_BASE_URL the host is empty
	// and Mount returns apiRouter unchanged.
	a.handler = mcp.Mount(cfg.MCPHost(), cfg.MCPRatePerMinute, mcp.Deps{
		Snapshot: tracker.Snapshot,
		Adapters: adapters,
		Stats:    storage.NewStatsStore(sqlDB),
		Cfg:      cfg,
		Log:      log,
		Version:  version,
	}, apiRouter)
	if !cfg.TrustCFConnectingIP {
		a.handler = api.DropClientIPHeader(a.handler)
	}
	return a, nil
}

// Handler is the HTTP handler (for tests and the server).
func (a *App) Handler() http.Handler { return a.handler }

// Run serves until ctx ends, then shuts down: stop polling and HTTP (soft,
// 10 s), drain queued alerts, then stop workers (hard, 20 s).
func (a *App) Run(ctx context.Context) error {
	ln, err := net.Listen("tcp", a.cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", a.cfg.HTTPAddr, err)
	}
	baseCtx, cancelBase := context.WithCancel(context.WithoutCancel(ctx))
	srv := &http.Server{
		Handler:           a.handler,
		ReadHeaderTimeout: 5 * time.Second,
		MaxHeaderBytes:    16 << 10,
		IdleTimeout:       120 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return baseCtx },
	}
	srv.RegisterOnShutdown(cancelBase) // ends SSE streams

	workCtx, cancelWork := context.WithCancel(context.WithoutCancel(ctx))
	var wg sync.WaitGroup
	a.dispatcher.Start(workCtx, &wg)
	wg.Go(func() { jobs.Run(workCtx, storage.NewJobsStore(a.db), a.log) })
	if a.bot != nil {
		wg.Go(func() {
			if err := a.bot.Run(workCtx); err != nil {
				a.log.Error().Err(err).Msg("telegram bot")
			}
		})
	}
	var polls sync.WaitGroup
	for _, p := range a.pollers {
		polls.Go(func() {
			if err := p.Run(ctx); err != nil {
				a.log.Error().Err(err).Msg("poller")
			}
		})
	}
	pollDone := make(chan struct{})
	wg.Go(func() {
		defer close(pollDone)
		polls.Wait()
	})
	serveErr := make(chan error, 1)
	wg.Go(func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	})
	a.log.Info().Str("addr", ln.Addr().String()).Msg("serving")

	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-serveErr:
	}

	soft, cancelSoft := context.WithTimeout(context.Background(), softShutdown)
	defer cancelSoft()
	if err := srv.Shutdown(soft); err != nil {
		a.log.Warn().Err(err).Msg("http shutdown")
	}
	<-pollDone
	if err := a.dispatcher.Drain(soft); err != nil {
		a.log.Warn().Err(err).Msg("drain alerts")
	}
	cancelWork()
	waited := make(chan struct{})
	go func() {
		wg.Wait()
		close(waited)
	}()
	select {
	case <-waited:
	case <-time.After(hardShutdown):
		a.log.Error().Msg("hard shutdown timeout")
	}
	cancelBase()
	return errors.Join(runErr, a.db.Close())
}
