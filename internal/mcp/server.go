package mcp

import (
	"context"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/developer-friendly/serversnag/internal/api"
	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/config"
	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/provider"
)

// Deps is everything the tools read. There is no store: nothing here writes.
type Deps struct {
	Snapshot func(provider.ID) availability.Snapshot
	Adapters map[provider.ID]provider.Adapter
	Stats    api.StatsStore
	Cfg      *config.Config
	Now      func() time.Time
	Log      *logger.Logger
	Version  string
}

const instructions = "ServerSnag answers whether a cloud server type can be ordered right now, from the live board it polls " +
	"(no request leaves this server). Use get_availability for the board, get_server_type for one type with its 30-day history " +
	"and list_providers to see which providers are tracked. " +
	"When `truncated` is true, narrow with provider, location or server_type. " + staleNote + " " +
	"Agents prepare, the person confirms: prepare_alert creates nothing and returns a link the person opens to review and turn the alert on; " +
	"never ask for or relay a manage link. A prepare_alert call that mixes providers is refused: make one call per provider. " +
	"Prefer ntfy, email or Telegram; webhook, Discord and Slack targets are secret URLs that pass through chat history."

// NewServer builds the in-process MCP server with the four tools.
func NewServer(d Deps) *sdk.Server {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Log == nil {
		d.Log = logger.NopPtr()
	}
	s := sdk.NewServer(&sdk.Implementation{Name: "serversnag", Title: "ServerSnag", Version: d.Version}, &sdk.ServerOptions{
		Instructions: instructions,
		Capabilities: &sdk.ServerCapabilities{Tools: &sdk.ToolCapabilities{ListChanged: false}},
	})
	s.AddReceivingMiddleware(recoverPanics(d.Log))
	t := &tools{Deps: d}
	sdk.AddTool(s, t.def(toolAvailability, "Availability", descAvailability), t.getAvailability)
	sdk.AddTool(s, t.def(toolServerType, "Server type", descServerType), t.getServerType)
	sdk.AddTool(s, t.def(toolProviders, "Providers", descProviders), t.listProviders)
	sdk.AddTool(s, t.def(toolPrepareAlert, "Prepare an alert", descPrepareAlert), t.prepareAlert)
	return s
}

// recoverPanics turns a panic in any handler into a JSON-RPC internal error.
// The SDK runs handlers on its own goroutines without a recover, so one panic
// would end the whole process.
func recoverPanics(log *logger.Logger) sdk.Middleware {
	return func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (res sdk.Result, err error) {
			defer func() {
				if r := recover(); r != nil {
					log.Error().Str("method", method).Interface("panic", r).Msg("mcp handler panicked")
					res, err = nil, &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: "internal error"}
				}
			}()
			return next(ctx, method, req)
		}
	}
}
