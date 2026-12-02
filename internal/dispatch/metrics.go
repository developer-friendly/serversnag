package dispatch

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Delivery results, also stored in deliveries.status.
const (
	resultSent        = "sent"
	resultFailed      = "failed"
	resultGone        = "gone"
	resultDropped     = "dropped"
	resultCapped      = "capped"
	resultConfigError = "config_error"
	resultThrottled   = "throttled"
)

var results = []string{resultSent, resultFailed, resultGone, resultDropped, resultCapped, resultConfigError, resultThrottled}

var (
	alertsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "serversnag_alerts_total",
		Help: "Alert deliveries by channel and result.",
	}, []string{"channel", "result"})
	alertLatency = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "serversnag_alert_latency_seconds",
		Help:    "From detecting a change to the provider accepting the alert.",
		Buckets: []float64{.1, .25, .5, 1, 2, 3, 5, 10, 30, 60},
	}, []string{"channel"})
)
