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
	"github.com/developer-friendly/serversnag/internal/storage"
	"github.com/developer-friendly/serversnag/internal/token"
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
	poller     *availability.Poller
	dispatcher *dispatch.Dispatcher
	bot        *bot.Bot
	handler    http.Handler
}

// New opens storage, restores state and builds every component.
func New(ctx context.Context, cfg *config.Config, log *logger.Logger, version string) (*App, error) {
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
	pairs := storage.NewAvailabilityStore(sqlDB)
	if err := pairs.BridgeLegacyCatalog(ctx); err != nil {
		return nil, errors.Join(err, sqlDB.Close())
	}
	tracker := availability.NewTracker(pairs, log, provider.Hetzner)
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
	fixed := httpclient.New(sendTimeout)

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
		a.bot = bot.NewBot(tg, storage.NewBotStore(sqlDB), tok, cfg.SiteURL, log)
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

	hc := hcloud.New(cfg.HCloudToken, hcloud.WithBaseURL(cfg.HCloudAPIBaseURL), hcloud.WithHTTPClient(fixed))
	adapters := map[provider.ID]provider.Adapter{provider.Hetzner: hetzner.New(hc, log)}
	snapshot := func() availability.Snapshot { return tracker.Snapshot(provider.Hetzner) }
	a.dispatcher = dispatch.New(storage.NewDispatchStore(sqlDB), senders, tracker.Snapshot, adapters, tok,
		dispatch.DefaultConfig(cfg.SiteURL, cfg.APIBaseURL), log)
	hub := api.NewHub(2000, 10, snapshot, time.Now, log)
	a.poller = availability.NewPoller(adapters[provider.Hetzner], tracker, time.Duration(cfg.PollIntervalSeconds)*time.Second, log,
		a.dispatcher.Handle, hub.Publish)

	alertSenders := map[notify.Channel]api.AlertSender{}
	for ch, s := range senders {
		alertSenders[ch] = s
	}
	a.handler = api.NewRouter(api.Deps{
		Snapshot: snapshot,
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
	})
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
	pollDone := make(chan struct{})
	wg.Go(func() {
		defer close(pollDone)
		if err := a.poller.Run(ctx); err != nil {
			a.log.Error().Err(err).Msg("poller")
		}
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
