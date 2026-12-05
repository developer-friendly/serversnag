package mcp

import (
	"time"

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
	"When `truncated` is true, narrow with provider, location or server_type. " +
	"Agents prepare, the person confirms: prepare_alert creates nothing and returns a link the person opens to review and turn the alert on; " +
	"never ask for or relay a manage link. Alerts exist for Hetzner only. " +
	"Prefer ntfy, email or Telegram; webhook, Discord and Slack targets are secret URLs that pass through chat history."

// NewServer builds the in-process MCP server with the four tools.
func NewServer(d Deps) *sdk.Server {
	s := sdk.NewServer(&sdk.Implementation{Name: "serversnag", Title: "ServerSnag", Version: d.Version}, &sdk.ServerOptions{
		Instructions: instructions,
		Capabilities: &sdk.ServerCapabilities{Tools: &sdk.ToolCapabilities{ListChanged: false}},
	})
	t := &tools{Deps: d}
	sdk.AddTool(s, t.def(toolAvailability, "Availability", descAvailability), t.getAvailability)
	sdk.AddTool(s, t.def(toolServerType, "Server type", descServerType), t.getServerType)
	sdk.AddTool(s, t.def(toolProviders, "Providers", descProviders), t.listProviders)
	sdk.AddTool(s, t.def(toolPrepareAlert, "Prepare an alert", descPrepareAlert), t.prepareAlert)
	return s
}
