package mcp

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var toolCalls = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "serversnag_mcp_tool_calls_total",
	Help: "MCP tool calls by tool and outcome.",
}, []string{"tool", "outcome"})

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
}
