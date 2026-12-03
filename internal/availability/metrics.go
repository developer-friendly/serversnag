package availability

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	pollDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "serversnag_poll_duration_seconds",
		Help:    "Time to fetch and apply one observation of a provider.",
		Buckets: []float64{.1, .25, .5, 1, 1.5, 2, 3, 5},
	}, []string{"provider"})
	pollErrors = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "serversnag_poll_errors_total",
		Help: "Failed polls by provider and reason.",
	}, []string{"provider", "reason"})
	lastPollSuccess = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "serversnag_last_poll_success_timestamp_seconds",
		Help: "Unix time of the last successful poll of a provider.",
	}, []string{"provider"})
	// ponytail: one unlabelled gauge, because Hetzner is the only provider
	// that reports a budget and an alert rule reads this name. Label it when
	// a second provider reports one.
	rateLimitRemaining = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "serversnag_hcloud_ratelimit_remaining",
		Help: "Hetzner API requests left in the project's budget.",
	})
	pairAvailable = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "serversnag_pair_available",
		Help: "1 when the provider reports the server type orderable in the location.",
	}, []string{"provider", "server_type", "location"})
	availabilityChanges = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "serversnag_availability_changes_total",
		Help: "Pair state changes by direction.",
	}, []string{"direction"})
	collisions = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "serversnag_provider_collisions_total",
		Help: "Pairs skipped because another provider already holds the same type and location name.",
	}, []string{"provider"})
)

func init() {
	for _, d := range []string{"up", "down"} {
		availabilityChanges.WithLabelValues(d)
	}
}
