// Package jobs runs the hourly retention cleanup.
package jobs

import (
	"context"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"github.com/developer-friendly/serversnag/internal/logger"
)

const (
	every          = time.Hour
	deliveriesKeep = 30 * 24 * time.Hour
	unverifiedKeep = 24 * time.Hour
	disabledKeep   = 30 * 24 * time.Hour
	historyKeep    = 10 * 365 * 24 * time.Hour // availability events and offer history
)

var destinations = promauto.NewGaugeVec(prometheus.GaugeOpts{
	Name: "serversnag_destinations",
	Help: "Destinations by channel and status.",
}, []string{"channel", "status"})

// DestinationCount is one row of the destinations gauge.
type DestinationCount struct {
	Channel string
	Status  string
	N       int64
}

// Store is what retention touches.
type Store interface {
	PruneDeliveriesBefore(ctx context.Context, cutoff time.Time) (int64, error)
	DeleteUnverifiedBefore(ctx context.Context, cutoff time.Time) (int64, error)
	DeleteDisabledBefore(ctx context.Context, cutoff time.Time) (int64, error)
	PruneEventsBefore(ctx context.Context, cutoff time.Time) (int64, error)
	PruneHistoryBefore(ctx context.Context, cutoff time.Time) (int64, error)
	PruneAltchaUsed(ctx context.Context, now time.Time) (int64, error)
	CountDestinations(ctx context.Context) ([]DestinationCount, error)
}

// Run cleans up now and every hour until ctx ends.
func Run(ctx context.Context, st Store, log *logger.Logger) {
	RunOnce(ctx, st, time.Now(), log)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			RunOnce(ctx, st, now, log)
		}
	}
}

// RunOnce applies every retention rule once.
func RunOnce(ctx context.Context, st Store, now time.Time, log *logger.Logger) {
	steps := []struct {
		name string
		fn   func() (int64, error)
	}{
		{"deliveries", func() (int64, error) { return st.PruneDeliveriesBefore(ctx, now.Add(-deliveriesKeep)) }},
		{"unverified destinations", func() (int64, error) { return st.DeleteUnverifiedBefore(ctx, now.Add(-unverifiedKeep)) }},
		{"disabled destinations", func() (int64, error) { return st.DeleteDisabledBefore(ctx, now.Add(-disabledKeep)) }},
		{"availability events", func() (int64, error) { return st.PruneEventsBefore(ctx, now.Add(-historyKeep)) }},
		{"offer history", func() (int64, error) { return st.PruneHistoryBefore(ctx, now.Add(-historyKeep)) }},
		{"altcha signatures", func() (int64, error) { return st.PruneAltchaUsed(ctx, now) }},
	}
	for _, s := range steps {
		n, err := s.fn()
		if err != nil {
			log.Error().Err(err).Str("step", s.name).Msg("retention")
			continue
		}
		if n > 0 {
			log.Info().Int64("rows", n).Str("step", s.name).Msg("retention")
		}
	}
	counts, err := st.CountDestinations(ctx)
	if err != nil {
		log.Error().Err(err).Msg("count destinations")
		return
	}
	destinations.Reset()
	for _, c := range counts {
		destinations.WithLabelValues(c.Channel, c.Status).Set(float64(c.N))
	}
}
