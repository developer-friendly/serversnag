// Package dispatch fans availability changes out to subscribers: matching,
// caps, per-channel worker pools, retries and dead-destination rules.
package dispatch

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/time/rate"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/provider"
	"github.com/developer-friendly/serversnag/internal/token"
)

// Sender delivers one alert to one destination.
type Sender interface {
	Send(ctx context.Context, d notify.Destination, a notify.Alert) error
}

// Store is what the dispatcher reads and writes.
type Store interface {
	MatchDestinations(ctx context.Context, id provider.ID, serverType, location string) ([]notify.Destination, error)
	RecordDeliveries(ctx context.Context, ds []models.Delivery) error
	RecordFailure(ctx context.Context, id int64, code string) (failCount int, err error)
	ResetFailures(ctx context.Context, id int64) error
	Disable(ctx context.Context, id int64) error
	MarkEventDispatched(ctx context.Context, eventID int64, now time.Time) error
	ListUndispatchedAlertEvents(ctx context.Context, since time.Time) ([]availability.Change, error)
}

// Config tunes the dispatcher.
type Config struct {
	SiteURL               string
	APIBaseURL            string
	Concurrency           map[notify.Channel]int
	PerHost               int
	QueueSize             int
	CapPerHour            int
	FailureLimit          int
	MaxRetryAfter         time.Duration
	ReplayWindow          time.Duration
	TelegramGlobalPerSec  float64
	TelegramPerChatPerSec float64
}

// DefaultConfig returns the production values.
func DefaultConfig(siteURL, apiBaseURL string) Config {
	return Config{
		SiteURL:    siteURL,
		APIBaseURL: apiBaseURL,
		Concurrency: map[notify.Channel]int{
			notify.ChannelTelegram: 4, notify.ChannelWebPush: 32, notify.ChannelEmail: 4,
			// Webhook workers are cheap goroutines: enough that slow strangers,
			// capped per registrable domain, cannot occupy them all.
			notify.ChannelNtfy: 8, notify.ChannelDiscord: 8, notify.ChannelSlack: 8, notify.ChannelWebhook: 64,
		},
		PerHost:               2,
		QueueSize:             4096,
		CapPerHour:            6,
		FailureLimit:          3,
		MaxRetryAfter:         10 * time.Second,
		ReplayWindow:          2 * time.Minute,
		TelegramGlobalPerSec:  25,
		TelegramPerChatPerSec: 1,
	}
}

type job struct {
	dest     notify.Destination
	alert    notify.Alert
	batch    uint64
	attempt  int
	host     string
	reserved bool
}

type outcome struct {
	job    job
	status string
	code   string
	at     time.Time
}

// Dispatcher owns the channel pools.
type Dispatcher struct {
	store    Store
	senders  map[notify.Channel]Sender
	snap     func(provider.ID) availability.Snapshot
	adapters map[provider.ID]provider.Adapter
	tok      *token.Deriver
	cfg      Config
	log      *logger.Logger

	pools    map[notify.Channel]*pool
	caps     *capper
	outcomes chan outcome
	flush    chan chan struct{}
	batchSeq atomic.Uint64
	pending  atomic.Int64

	mu     sync.Mutex
	events map[int64]int // event ID -> unfinished jobs
	timers map[*time.Timer]job

	tgMu     sync.Mutex
	tgGlobal *rate.Limiter
	tgChats  map[string]*rate.Limiter
}

// New builds a dispatcher; only channels present in senders get a pool.
func New(store Store, senders map[notify.Channel]Sender, snap func(provider.ID) availability.Snapshot, adapters map[provider.ID]provider.Adapter, tok *token.Deriver, cfg Config, log *logger.Logger) *Dispatcher {
	for _, ch := range notify.Channels {
		for _, r := range results {
			alertsTotal.WithLabelValues(string(ch), r)
		}
		alertLatency.WithLabelValues(string(ch))
	}
	d := &Dispatcher{
		store: store, senders: senders, snap: snap, adapters: adapters, tok: tok, cfg: cfg, log: log,
		pools:    map[notify.Channel]*pool{},
		caps:     newCapper(cfg.CapPerHour),
		outcomes: make(chan outcome, max(2*cfg.QueueSize, 1024)),
		flush:    make(chan chan struct{}),
		events:   map[int64]int{},
		timers:   map[*time.Timer]job{},
		tgGlobal: rate.NewLimiter(rate.Limit(cfg.TelegramGlobalPerSec), 1),
		tgChats:  map[string]*rate.Limiter{},
	}
	for ch := range senders {
		perHost := 0
		if ch == notify.ChannelWebhook || ch == notify.ChannelNtfy {
			perHost = cfg.PerHost
		}
		d.pools[ch] = newPool(ch, max(cfg.Concurrency[ch], 1), cfg.QueueSize, perHost)
	}
	return d
}

// Start runs the workers and the recorder, then replays undispatched alert
// events from the last ReplayWindow (an outbox left by a crash).
func (d *Dispatcher) Start(ctx context.Context, wg *sync.WaitGroup) {
	for _, p := range d.pools {
		for range p.workers {
			wg.Go(func() { p.run(ctx, d) })
		}
	}
	wg.Go(func() { d.record(ctx) })
	events, err := d.store.ListUndispatchedAlertEvents(ctx, time.Now().Add(-d.cfg.ReplayWindow))
	if err != nil {
		d.log.Error().Err(err).Msg("list undispatched alert events")
		return
	}
	if len(events) > 0 {
		d.log.Warn().Int("events", len(events)).Msg("replaying undispatched alerts")
		for i := range events {
			events[i].Alert = true
		}
		d.Handle(ctx, events)
	}
}

// Handle matches alert-bearing changes to destinations and enqueues jobs.
// It never blocks: a full queue drops the job and counts it.
func (d *Dispatcher) Handle(ctx context.Context, changes []availability.Change) {
	batch := d.batchSeq.Add(1)
	snaps := map[provider.ID]availability.Snapshot{}
	now := time.Now()
	for _, c := range changes {
		if !c.Alert {
			continue
		}
		// An event of a provider that is not enabled here (left in the outbox
		// by a process that had it): nobody can say where to order, so it is
		// left for a process that can.
		adapter, enabled := d.adapters[c.Provider]
		if !enabled {
			d.log.Warn().Int64("event_id", c.EventID).Str("provider", string(c.Provider)).Msg("alert of a provider that is not enabled; skipped")
			continue
		}
		s, ok := snaps[c.Provider]
		if !ok {
			s = d.snap(c.Provider)
			snaps[c.Provider] = s
		}
		dests, err := d.store.MatchDestinations(ctx, c.Provider, c.ServerType, c.Location)
		if err != nil {
			d.log.Error().Err(err).Int64("event_id", c.EventID).Msg("match destinations")
			continue
		}
		base := AlertFor(s, adapter, c)
		var jobs []job
		for _, dst := range dests {
			a := base
			a.ManageURL = d.cfg.SiteURL + "/manage/#t=" + d.tok.Token(token.PurposeManage, dst.ID)
			a.UnsubscribeURL = d.cfg.APIBaseURL + "/api/v1/unsubscribe?t=" + d.tok.Token(token.PurposeUnsubscribe, dst.ID)
			j := job{dest: dst, alert: a, batch: batch, host: notify.HostKey(dst.Channel, dst.Target)}
			if !d.caps.allow(capKey{dest: dst.ID, pair: c.Pair}, now) {
				d.outcome(j, resultCapped, "cap", now)
				continue
			}
			jobs = append(jobs, j)
		}
		d.mu.Lock()
		if len(jobs) > 0 {
			d.events[c.EventID] = len(jobs)
		}
		d.mu.Unlock()
		if len(jobs) == 0 {
			d.markDispatched(c.EventID)
			continue
		}
		for _, j := range jobs {
			d.pending.Add(1)
			d.enqueue(j)
		}
	}
}

func (d *Dispatcher) enqueue(j job) {
	p, ok := d.pools[j.dest.Channel]
	if !ok {
		d.finish(j, resultConfigError, "channel_disabled")
		return
	}
	select {
	case p.queue <- j:
	default:
		d.finish(j, resultDropped, "queue_full")
	}
}

// schedule re-enqueues j after delay without holding a worker.
func (d *Dispatcher) schedule(j job, delay time.Duration) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var t *time.Timer
	t = time.AfterFunc(delay, func() {
		d.mu.Lock()
		_, live := d.timers[t]
		delete(d.timers, t)
		d.mu.Unlock()
		if live {
			d.enqueue(j)
		}
	})
	d.timers[t] = j
}

func (d *Dispatcher) process(ctx context.Context, p *pool, j job) {
	if j.dest.Channel == notify.ChannelTelegram && !j.reserved {
		if delay := d.reserveTelegram(j.dest.Target); delay > 0 {
			j.reserved = true
			d.schedule(j, delay)
			return
		}
	}
	err := d.senders[j.dest.Channel].Send(ctx, j.dest, j.alert)
	if next, ok := p.release(j); ok {
		select {
		case p.queue <- next:
		default:
			d.finish(next, resultDropped, "queue_full")
		}
	}
	var re *notify.RetryableError
	switch {
	case err == nil:
		alertLatency.WithLabelValues(string(j.dest.Channel)).Observe(time.Since(j.alert.DetectedAt).Seconds())
		d.finish(j, resultSent, "")
	case errors.As(err, &re) && j.attempt == 0 && re.After <= d.cfg.MaxRetryAfter:
		j.attempt, j.reserved = 1, false
		d.schedule(j, max(re.After, time.Second))
	case errors.Is(err, notify.ErrConfig):
		d.log.Error().Err(err).Str("channel", string(j.dest.Channel)).Msg("alert rejected by our own configuration")
		d.finish(j, resultConfigError, "config")
	case errors.Is(err, notify.ErrPermanent):
		d.finish(j, resultGone, "permanent")
	case errors.As(err, &re) && re.Throttled:
		d.log.Warn().Str("channel", string(j.dest.Channel)).Str("reason", re.Reason).Msg("provider throttled an alert")
		d.finish(j, resultThrottled, "throttled")
	default:
		d.log.Warn().Err(err).Str("channel", string(j.dest.Channel)).Int64("destination_id", j.dest.ID).Msg("alert delivery failed")
		d.finish(j, resultFailed, "failed")
	}
}

// reserveTelegram books a slot under the global and per-chat limits and
// returns how long to wait for it.
func (d *Dispatcher) reserveTelegram(chat string) time.Duration {
	d.tgMu.Lock()
	defer d.tgMu.Unlock()
	cl, ok := d.tgChats[chat]
	if !ok {
		if len(d.tgChats) > 10000 {
			for k, l := range d.tgChats {
				if l.Tokens() >= 1 {
					delete(d.tgChats, k)
				}
			}
		}
		cl = rate.NewLimiter(rate.Limit(d.cfg.TelegramPerChatPerSec), 1)
		d.tgChats[chat] = cl
	}
	now := time.Now()
	return max(cl.ReserveN(now, 1).DelayFrom(now), d.tgGlobal.ReserveN(now, 1).DelayFrom(now))
}

// finish records a final result for a job that was counted as pending.
func (d *Dispatcher) finish(j job, status, code string) {
	d.outcome(j, status, code, time.Now())
	d.pending.Add(-1)
	d.mu.Lock()
	left, tracked := d.events[j.alert.EventID]
	done := false
	if tracked {
		left--
		if left <= 0 {
			delete(d.events, j.alert.EventID)
			done = true
		} else {
			d.events[j.alert.EventID] = left
		}
	}
	d.mu.Unlock()
	if done {
		d.markDispatched(j.alert.EventID)
	}
}

func (d *Dispatcher) outcome(j job, status, code string, at time.Time) {
	alertsTotal.WithLabelValues(string(j.dest.Channel), status).Inc()
	d.outcomes <- outcome{job: j, status: status, code: code, at: at}
}

func (d *Dispatcher) markDispatched(eventID int64) {
	d.outcomes <- outcome{job: job{alert: notify.Alert{EventID: eventID}}, status: statusDispatched}
}

// Drain waits for queued and in-flight jobs. Delayed retries are dropped and
// their events stay undispatched, so the next start replays them.
func (d *Dispatcher) Drain(ctx context.Context) error {
	d.mu.Lock()
	for t := range d.timers {
		if t.Stop() {
			d.pending.Add(-1)
			delete(d.timers, t)
		}
	}
	d.mu.Unlock()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for d.pending.Load() > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
	done := make(chan struct{})
	select {
	case d.flush <- done:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// AlertFor builds an alert's facts for a change: specs, price and city from
// its provider's snapshot, where and how to order from its provider's adapter.
func AlertFor(s availability.Snapshot, ad provider.Adapter, c availability.Change) notify.Alert {
	a := notify.Alert{
		EventID: c.EventID, ServerType: c.ServerType, Location: c.Location, DetectedAt: c.At,
		Provider: string(ad.ID()), ProviderName: ad.Name(),
		OrderURL: ad.OrderURL(c.ServerType, c.Location), OrderLabel: ad.OrderLabel(), Command: ad.Command(c.ServerType, c.Location),
	}
	// A plan the snapshot has no product for still gets a name from its code.
	p := provider.Product{Name: c.ServerType}
	for _, t := range s.Types {
		if t.Name == c.ServerType {
			p = t
		}
	}
	a.Name, a.Specs = ad.ProductName(p), ad.Specs(p, false)
	for _, cell := range s.Cells {
		if cell.Pair == c.Pair {
			a.Price, a.LeadTime = s.Prices.Monthly(cell.PriceMonthly), cell.LeadTime
		}
	}
	for _, l := range s.Locations {
		if l.Name == c.Location {
			a.City = l.City
		}
	}
	return a
}
