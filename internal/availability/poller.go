package availability

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/provider"
)

const (
	lowBudget         = 300
	lowBudgetInterval = 10 * time.Second
	minRateLimitWait  = 5 * time.Second
	maxWait           = 60 * time.Second
	errorBackoffBase  = 2 * time.Second
)

// Handler receives the changes of one poll. It must not block: the dispatcher
// and the SSE hub only enqueue.
type Handler func(ctx context.Context, changes []Change)

// Poller asks one provider on an interval and feeds the tracker.
type Poller struct {
	adapter     provider.Adapter
	id          string
	tracker     *Tracker
	interval    time.Duration
	log         *logger.Logger
	handlers    []Handler
	lastSuccess atomic.Int64
}

// NewPoller builds a poller; handlers run in order after each poll with changes.
func NewPoller(a provider.Adapter, t *Tracker, interval time.Duration, log *logger.Logger, handlers ...Handler) *Poller {
	id := string(a.ID())
	for _, r := range []string{"rate_limited", "empty", "request", "panic"} {
		pollErrors.WithLabelValues(id, r)
	}
	return &Poller{adapter: a, id: id, tracker: t, interval: interval, log: log, handlers: handlers}
}

// LastSuccess is the start time of the last successful poll (zero if none).
func (p *Poller) LastSuccess() time.Time {
	n := p.lastSuccess.Load()
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n)
}

// Run polls until ctx ends. The interval runs from the start of one request
// to the start of the next, and requests never overlap. Whatever a poll asks
// to wait (a backoff, a rate limit, a low budget), the provider is never
// asked sooner than its interval.
func (p *Poller) Run(ctx context.Context) error {
	errStreak := 0
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
		}
		start := time.Now()
		wait := max(p.pollOnce(ctx, start, &errStreak), p.interval)
		timer.Reset(max(wait-time.Since(start), 0))
	}
}

// pollOnce fetches and applies one observation and returns how long to wait
// before the next request.
func (p *Poller) pollOnce(ctx context.Context, start time.Time, errStreak *int) time.Duration {
	obs, err := p.observe(ctx)
	if obs.Budget.Limit > 0 {
		rateLimitRemaining.Set(float64(obs.Budget.Remaining))
	}
	var rle *provider.RateLimitedError
	switch {
	case err == nil:
		*errStreak = 0
	case errors.As(err, &rle):
		pollErrors.WithLabelValues(p.id, "rate_limited").Inc()
		p.log.Warn().Str("provider", p.id).Time("reset", rle.Reset).Msg("provider rate limit hit")
		return clamp(time.Until(rle.Reset), minRateLimitWait, maxWait)
	case errors.Is(err, provider.ErrEmpty):
		pollErrors.WithLabelValues(p.id, "empty").Inc()
		*errStreak++
		p.log.Warn().Str("provider", p.id).Msg("provider listed nothing; ignored")
		return backoff(*errStreak)
	case errors.Is(err, errPanic):
		*errStreak++
		return backoff(*errStreak)
	default:
		pollErrors.WithLabelValues(p.id, "request").Inc()
		*errStreak++
		p.log.Warn().Err(err).Str("provider", p.id).Int("streak", *errStreak).Msg("poll provider")
		return backoff(*errStreak)
	}

	changes := p.tracker.Apply(ctx, p.adapter.ID(), obs, start)
	pollDuration.WithLabelValues(p.id).Observe(time.Since(start).Seconds())
	p.lastSuccess.Store(start.UnixNano())
	lastPollSuccess.WithLabelValues(p.id).Set(float64(start.Unix()))
	p.recordPairs(changes)
	if len(changes) > 0 {
		for _, h := range p.handlers {
			h(ctx, changes)
		}
	}
	if obs.Budget.Limit > 0 && obs.Budget.Remaining < lowBudget {
		return lowBudgetInterval
	}
	return p.interval
}

// errPanic marks a poll whose adapter panicked.
var errPanic = errors.New("adapter panicked")

// observe asks the adapter, and turns a panic in it into a failed poll: a
// bug in one provider's adapter must not take the process, and with it every
// other provider's alerts, down.
func (p *Poller) observe(ctx context.Context) (obs provider.Observation, err error) {
	defer func() {
		if r := recover(); r != nil {
			pollErrors.WithLabelValues(p.id, "panic").Inc()
			p.log.Error().Str("provider", p.id).Interface("panic", r).Bytes("stack", debug.Stack()).Msg("provider adapter panicked")
			obs, err = provider.Observation{}, fmt.Errorf("%w: %v", errPanic, r)
		}
	}()
	return p.adapter.Observe(ctx)
}

func (p *Poller) recordPairs(changes []Change) {
	for _, c := range changes {
		dir := "down"
		if c.Available {
			dir = "up"
		}
		availabilityChanges.WithLabelValues(dir).Inc()
	}
	pairAvailable.DeletePartialMatch(prometheus.Labels{"provider": p.id})
	for _, c := range p.tracker.Snapshot(p.adapter.ID()).Cells {
		v := 0.0
		if c.Available {
			v = 1
		}
		pairAvailable.WithLabelValues(p.id, c.ServerType, c.Location).Set(v)
	}
}

// backoff doubles from 2 s per consecutive error, capped at 60 s.
func backoff(streak int) time.Duration {
	d := errorBackoffBase
	for i := 1; i < streak && d < maxWait; i++ {
		d *= 2
	}
	return clamp(d, errorBackoffBase, maxWait)
}

func clamp(d, lo, hi time.Duration) time.Duration {
	switch {
	case d < lo:
		return lo
	case d > hi:
		return hi
	default:
		return d
	}
}
