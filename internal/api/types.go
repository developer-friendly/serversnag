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
	// PriceLabel is PriceMonthly as a person reads it, "€5.99/mo". Empty
	// when the cell has no price or the provider's currency is not known.
	PriceLabel string `json:"price_label"`
	Provider   string `json:"provider"`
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

// GroupBody is one range of the board, in drawing order: a heading and the
// rows under it. A provider without ranges has one group, unnamed.
type GroupBody struct {
	// ID is the range's key ("kimsufi"); empty for a provider without ranges.
	ID string `json:"id"`
	// Name is the range's name ("Kimsufi"); empty for a provider without
	// ranges.
	Name string `json:"name"`
	// Summary counts the rows and the orderable ones: "16 servers · 3
	// orderable". Empty for a provider without ranges.
	Summary string `json:"summary"`
	// Priced says a row of the group shows a price.
	Priced bool `json:"priced"`
	// Locations are the codes of the board's locations where any row of the
	// group has a cell, in board order.
	Locations []string  `json:"locations"`
	Rows      []RowBody `json:"rows"`
}

// RowBody is one server as a person reads the board: every plan code sold
// under one name, unless two of them share a location.
type RowBody struct {
	// Name is the product's name in a sentence ("KS-2"). When two plan codes
	// of that name share a location, each is a row of its own that adds its
	// plan code: "KS-2 (24sk202-sgp)".
	Name string `json:"name"`
	// Specs is the board's specs line of the row's first plan code.
	Specs string `json:"specs"`
	// Price is the lowest price among the row's cells, "€20.90", or "from
	// €67.64" when they differ. Empty when no cell has one or the provider's
	// currency is not known.
	Price string `json:"price"`
	// Orderable: a cell of the row is available and the board is not stale.
	Orderable bool `json:"orderable"`
	// ServerTypes are the row's plan codes, ascending.
	ServerTypes []string `json:"server_types"`
}

// BoardBody is everything on the board but its groups: what MCP's
// get_availability answers, since its cells are the filtered list.
type BoardBody struct {
	CheckedAt string `json:"checked_at"`
	// Stale: the provider has not answered for too long to vouch for the
	// board; cells show what it last reported.
	Stale       bool             `json:"stale"`
	Verdict     VerdictBody      `json:"verdict"`
	Locations   []LocationBody   `json:"locations"`
	ServerTypes []ServerTypeBody `json:"server_types"`
	Cells       []CellBody       `json:"cells"`
	Provider    string           `json:"provider"`
	// ProviderName is the provider as a sentence names it ("OVHcloud").
	ProviderName string `json:"provider_name"`
	// OrderLabel is the text of the button that opens a cell's order URL.
	OrderLabel string `json:"order_label"`
	// PriceNote qualifies the prices ("includes Irish VAT"); empty when
	// there is nothing to add.
	PriceNote string `json:"price_note"`
	// Currency is the ISO 4217 code of every price on the board ("EUR");
	// empty while the provider has not said.
	Currency string `json:"currency"`
	// AlertNote says what an alert means for this provider; empty when the
	// provider has nothing to add.
	AlertNote string `json:"alert_note"`
}

// AvailabilityResponse is GET /availability and the SSE snapshot event: the
// board plus its rows filed under the provider's ranges.
type AvailabilityResponse struct {
	BoardBody
	Groups []GroupBody `json:"groups"`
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
