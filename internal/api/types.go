package api

import "github.com/developer-friendly/serversnag/internal/models"

// VerdictBody is the page's one-sentence answer, written by the backend.
type VerdictBody struct {
	Headline string `json:"headline"`
	Detail   string `json:"detail"`
}

// LocationBody is a board column.
type LocationBody struct {
	Name    string `json:"name"`
	City    string `json:"city"`
	Country string `json:"country"`
}

// ServerTypeBody is a board row.
type ServerTypeBody struct {
	Name         string  `json:"name"`
	Description  string  `json:"description"`
	Cores        int     `json:"cores"`
	MemoryGB     float64 `json:"memory_gb"`
	DiskGB       int     `json:"disk_gb"`
	Architecture string  `json:"architecture"`
	CPUType      string  `json:"cpu_type"`
	Category     string  `json:"category"`
	Provider     string  `json:"provider"`
}

// CellBody is one pair's state.
type CellBody struct {
	ServerType      string  `json:"server_type"`
	Location        string  `json:"location"`
	Available       bool    `json:"available"`
	ChangedAt       string  `json:"changed_at"`
	LastAvailableAt *string `json:"last_available_at"`
	PriceMonthly    string  `json:"price_monthly"`
	Provider        string  `json:"provider"`
	// Stock is available, low, unavailable or unknown; left out when the
	// provider states none.
	Stock string `json:"stock,omitempty"`
	// LeadTime is the provider's wording when delivery is not immediate.
	LeadTime string `json:"lead_time,omitempty"`
	OrderURL string `json:"order_url"`
	// Command is a one-line way to order from a terminal; left out when the
	// provider has none.
	Command string `json:"command,omitempty"`
	// State is what the cell is: in_stock, low, unconfirmed, later, unknown
	// or sold_out. The site draws it as is.
	State CellState `json:"state"`
}

// AvailabilityResponse is GET /availability and the SSE snapshot event.
type AvailabilityResponse struct {
	CheckedAt string `json:"checked_at"`
	// Stale: the provider has not answered for too long to vouch for the
	// board; cells show what it last reported.
	Stale       bool             `json:"stale"`
	Verdict     VerdictBody      `json:"verdict"`
	Locations   []LocationBody   `json:"locations"`
	ServerTypes []ServerTypeBody `json:"server_types"`
	Cells       []CellBody       `json:"cells"`
	Provider    string           `json:"provider"`
}

// ProviderBody is one provider this instance tracks.
type ProviderBody struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	CheckedAt   string `json:"checked_at"`   // empty before its first check
	ServerTypes int    `json:"server_types"` // types on its board
}

// ProvidersResponse is GET /providers.
type ProvidersResponse struct {
	Providers []ProviderBody `json:"providers"`
}

// MetaResponse tells the site which channels it may offer.
type MetaResponse struct {
	Channels       []string `json:"channels"`
	VapidPublicKey string   `json:"vapid_public_key"`
	TelegramBot    string   `json:"telegram_bot"`
}

// ServerTypeResponse is GET /server-types/{name}.
type ServerTypeResponse struct {
	ServerType ServerTypeBody         `json:"server_type"`
	Cells      []CellBody             `json:"cells"`
	Stats      []models.LocationStats `json:"stats"`
	CheckedAt  string                 `json:"checked_at"` // empty before the first check
	Stale      bool                   `json:"stale"`
}
