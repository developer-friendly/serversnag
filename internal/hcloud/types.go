package hcloud

import (
	"errors"
	"time"
)

// ServerType is one entry of GET /v1/server_types.
type ServerType struct {
	ID           int64          `json:"id"`
	Name         string         `json:"name"`
	Description  string         `json:"description"`
	Cores        int            `json:"cores"`
	Memory       float64        `json:"memory"`
	Disk         int            `json:"disk"`
	CPUType      string         `json:"cpu_type"`
	Category     string         `json:"category"`
	Architecture string         `json:"architecture"`
	Deprecation  *Deprecation   `json:"deprecation"`
	Locations    []TypeLocation `json:"locations"`
	Prices       []Price        `json:"prices"`
}

// TypeLocation is a location a server type is offered in. Available is
// Hetzner's "orderable now" flag (verified: true means orderable).
type TypeLocation struct {
	ID          int64        `json:"id"`
	Name        string       `json:"name"`
	Available   bool         `json:"available"`
	Recommended bool         `json:"recommended"`
	Deprecation *Deprecation `json:"deprecation"`
}

// Price is a server type's price in one location.
type Price struct {
	Location     string     `json:"location"`
	PriceMonthly PriceValue `json:"price_monthly"`
}

// PriceValue is a decimal string pair as Hetzner returns it.
type PriceValue struct {
	Net   string `json:"net"`
	Gross string `json:"gross"`
}

// Deprecation marks a type or location on its way out.
type Deprecation struct {
	Announced        string `json:"announced"`
	UnavailableAfter string `json:"unavailable_after"`
}

// Location is one entry of GET /v1/locations.
type Location struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	City        string `json:"city"`
	Country     string `json:"country"`
	NetworkZone string `json:"network_zone"`
}

// RateLimit is the project's request budget from the response headers.
type RateLimit struct {
	Limit     int
	Remaining int
	Reset     time.Time
}

// ErrEmptyResponse means the API listed no server types: a broken response,
// never "everything is sold out".
var ErrEmptyResponse = errors.New("hcloud: response contains no server types")

// RateLimitedError is a 429; Reset is zero when Hetzner sent no reset header.
type RateLimitedError struct{ Reset time.Time }

func (e *RateLimitedError) Error() string { return "hcloud: rate limited" }

type serverTypesPage struct {
	ServerTypes []ServerType `json:"server_types"`
	Meta        pageMeta     `json:"meta"`
}

type pageMeta struct {
	Pagination pagination `json:"pagination"`
}

type pagination struct {
	NextPage *int `json:"next_page"`
}

type locationsPage struct {
	Locations []Location `json:"locations"`
}

// Pricing is what the token's account is charged in: Hetzner prices every
// answer in the currency and at the VAT rate of the project's owner.
type Pricing struct {
	Currency string `json:"currency"` // ISO 4217: "EUR"
	VATRate  string `json:"vat_rate"` // percent, a decimal string: "19.00"
}

type pricingPage struct {
	Pricing Pricing `json:"pricing"`
}
