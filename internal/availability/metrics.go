package availability

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	pollDuration = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "serversnag_poll_duration_seconds",
		Help:    "Time to fetch and apply one Hetzner server types response.",
		Buckets: []float64{.1, .25, .5, 1, 1.5, 2, 3, 5},
	})
	pollErrors = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "serversnag_poll_errors_total",
		Help: "Failed polls by reason.",
	}, []string{"reason"})
	lastPollSuccess = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "serversnag_last_poll_success_timestamp_seconds",
		Help: "Unix time of the last successful poll.",
	})
	rateLimitRemaining = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "serversnag_hcloud_ratelimit_remaining",
		Help: "Hetzner API requests left in the project's budget.",
	})
	pairAvailable = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "serversnag_pair_available",
		Help: "1 when Hetzner reports the server type orderable in the location.",
	}, []string{"server_type", "location"})
	availabilityChanges = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "serversnag_availability_changes_total",
		Help: "Pair state changes by direction.",
	}, []string{"direction"})
)

func init() {
	for _, r := range []string{"rate_limited", "empty", "request"} {
		pollErrors.WithLabelValues(r)
	}
	for _, d := range []string{"up", "down"} {
		availabilityChanges.WithLabelValues(d)
	}
}
