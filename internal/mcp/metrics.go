package mcp

import (
	"net/http"
	"strconv"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var toolCalls = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "serversnag_mcp_tool_calls_total",
	Help: "MCP tool calls by tool and outcome.",
}, []string{"tool", "outcome"})

// requests counts what the MCP endpoint answered; 429 has its own label so
// the rate limit can be tuned on it.
var requests = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "serversnag_mcp_requests_total",
	Help: "MCP endpoint requests by status class, with 429 apart.",
}, []string{"status"})

const (
	outcomeOK        = "ok"
	outcomeToolError = "tool_error"
)

func init() {
	for _, t := range []string{toolAvailability, toolServerType, toolProviders, toolPrepareAlert} {
		for _, o := range []string{outcomeOK, outcomeToolError} {
			toolCalls.WithLabelValues(t, o)
		}
	}
	for _, s := range []string{"2xx", "4xx", "429", "5xx"} {
		requests.WithLabelValues(s)
	}
}

// statusClass is 2xx, 4xx or 5xx, or 429 for a rate-limited request. A
// handler that wrote nothing answered 200.
func statusClass(code int) string {
	switch code {
	case 0:
		return "2xx"
	case http.StatusTooManyRequests:
		return "429"
	}
	return strconv.Itoa(code/100) + "xx"
}
