package availability

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/developer-friendly/serversnag/internal/hcloud"
	"github.com/developer-friendly/serversnag/internal/logger"
)

const (
	lowBudget         = 300
	lowBudgetInterval = 10 * time.Second
	minRateLimitWait  = 5 * time.Second
	maxWait           = 60 * time.Second
	errorBackoffBase  = 2 * time.Second
	locationsEvery    = 6 * time.Hour
	locationsRetry    = time.Minute
)

// Source is the Hetzner API as the poller needs it.
type Source interface {
	ServerTypes(ctx context.Context) ([]hcloud.ServerType, hcloud.RateLimit, error)
	Locations(ctx context.Context) ([]hcloud.Location, error)
}

// Handler receives the changes of one poll. It must not block: the dispatcher
// and the SSE hub only enqueue.
type Handler func(ctx context.Context, changes []Change)

// Poller fetches server types on an interval and feeds the tracker.
type Poller struct {
	src         Source
	tracker     *Tracker
	interval    time.Duration
	log         *logger.Logger
	handlers    []Handler
	lastSuccess atomic.Int64
}

// NewPoller builds a poller; handlers run in order after each poll with changes.
func NewPoller(src Source, t *Tracker, interval time.Duration, log *logger.Logger, handlers ...Handler) *Poller {
	return &Poller{src: src, tracker: t, interval: interval, log: log, handlers: handlers}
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
// to the start of the next, and requests never overlap.
func (p *Poller) Run(ctx context.Context) error {
	var nextLocations time.Time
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
		if !start.Before(nextLocations) {
			nextLocations = start.Add(p.refreshLocations(ctx))
		}
		wait := p.pollOnce(ctx, start, &errStreak)
		next := wait - time.Since(start)
		if next < 0 {
			next = 0
		}
		timer.Reset(next)
	}
}

func (p *Poller) refreshLocations(ctx context.Context) time.Duration {
	locs, err := p.src.Locations(ctx)
	if err != nil {
		p.log.Warn().Err(err).Msg("refresh hetzner locations")
		return locationsRetry
	}
	p.tracker.SetLocations(locs)
	return locationsEvery
}

// pollOnce fetches and applies one response and returns how long to wait
// before the next request.
func (p *Poller) pollOnce(ctx context.Context, start time.Time, errStreak *int) time.Duration {
	types, rl, err := p.src.ServerTypes(ctx)
	if rl.Limit > 0 {
		rateLimitRemaining.Set(float64(rl.Remaining))
	}
	var rle *hcloud.RateLimitedError
	switch {
	case err == nil:
		*errStreak = 0
	case errors.As(err, &rle):
		pollErrors.WithLabelValues("rate_limited").Inc()
		p.log.Warn().Time("reset", rle.Reset).Msg("hetzner rate limit hit")
		return clamp(time.Until(rle.Reset), minRateLimitWait, maxWait)
	case errors.Is(err, hcloud.ErrEmptyResponse):
		pollErrors.WithLabelValues("empty").Inc()
		*errStreak++
		p.log.Warn().Msg("hetzner returned no server types; ignored")
		return backoff(*errStreak)
	default:
		pollErrors.WithLabelValues("request").Inc()
		*errStreak++
		p.log.Warn().Err(err).Int("streak", *errStreak).Msg("poll hetzner")
		return backoff(*errStreak)
	}

	changes := p.tracker.Apply(ctx, types, start)
	pollDuration.Observe(time.Since(start).Seconds())
	p.lastSuccess.Store(start.UnixNano())
	lastPollSuccess.Set(float64(start.Unix()))
	p.recordPairs(changes)
	if len(changes) > 0 {
		for _, h := range p.handlers {
			h(ctx, changes)
		}
	}
	if rl.Limit > 0 && rl.Remaining < lowBudget {
		return lowBudgetInterval
	}
	return p.interval
}

func (p *Poller) recordPairs(changes []Change) {
	for _, c := range changes {
		dir := "down"
		if c.Available {
			dir = "up"
		}
		availabilityChanges.WithLabelValues(dir).Inc()
	}
	pairAvailable.Reset()
	for _, c := range p.tracker.Snapshot().Cells {
		v := 0.0
		if c.Available {
			v = 1
		}
		pairAvailable.WithLabelValues(c.ServerType, c.Location).Set(v)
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
