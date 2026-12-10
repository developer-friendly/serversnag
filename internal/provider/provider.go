// Package provider is the contract between ServerSnag and the companies whose
// stock it watches. An Adapter reads one provider and reports what it sells,
// where, and whether each offer can be ordered now; everything else in the
// service is the same for every provider.
package provider

import (
	"context"
	"errors"
	"time"
)

// ID names a provider in the database, the API and the configuration.
// Lowercase and never changed once used.
type ID string

// The providers this build knows.
const (
	Hetzner ID = "hetzner"
	OVH     ID = "ovh"
)

// Product is one thing a provider sells: a server type or plan. The JSON
// names are how a catalogue is saved: never rename one.
type Product struct {
	Name         string  `json:"name"`         // the provider's key, lowercase: "cax21", "24sk102"
	Description  string  `json:"description"`  // the name people know it by
	Architecture string  `json:"architecture"` // "arm" or "x86"
	CPUType      string  `json:"cpu_type"`
	Category     string  `json:"category"`
	Cores        int     `json:"cores"`
	MemoryGB     float64 `json:"memory_gb"`
	DiskGB       int     `json:"disk_gb"`
}

// Location is a place a provider sells in. Saved like Product.
type Location struct {
	Name    string `json:"name"`
	City    string `json:"city"`
	Country string `json:"country"`
}

// Ref points at one product in one location.
type Ref struct{ Product, Location string }

// Stock says how much of an offer is left, as far as the provider tells.
type Stock string

// Stock levels.
const (
	StockAvailable   Stock = "available"
	StockLow         Stock = "low"
	StockUnavailable Stock = "unavailable"
	// StockUnknown: the provider did not say. Never read as sold out.
	StockUnknown Stock = "unknown"
)

// Offer is one product in one location as one poll saw it.
type Offer struct {
	Product, Location string
	// Available is the signal alerts follow: orderable now.
	Available bool
	Stock     Stock
	// LeadTime is the provider's own wording when delivery is not immediate
	// ("72H"), empty otherwise.
	LeadTime string
	// PriceMonthly is a decimal string as the provider gives it, empty when
	// unknown.
	PriceMonthly string
}

// Budget is what is left of a provider's request allowance. Zero when the
// provider reports none.
type Budget struct{ Limit, Remaining int }

// Observation is one complete poll of a provider.
type Observation struct {
	Products []Product
	// Locations may be empty, meaning "unchanged since the last observation".
	Locations []Location
	Offers    []Offer
	// Prices says what the offers' prices mean. Zero means "unchanged since
	// the last observation".
	Prices Prices
	// Retired pairs are being withdrawn by the provider: they leave the board
	// at once and never alert.
	Retired []Ref
	// Budget is also set when Observe returns an error.
	Budget Budget
}

// ErrEmpty: the provider answered but listed nothing. A broken response,
// never "everything is sold out".
var ErrEmpty = errors.New("provider returned no products")

// RateLimitedError: the provider asked to slow down. Reset is zero when it
// did not say until when.
type RateLimitedError struct{ Reset time.Time }

func (e *RateLimitedError) Error() string { return "provider rate limit reached" }

// Range is a family of products a provider groups its board by.
type Range struct{ ID, Name string }

// Wording is how a provider speaks about what it sells.
type Wording struct {
	// Noun is what the products are called in a count: "server types".
	Noun string
	// One is what one of them is called: "server", "server type".
	One string
	// Ranges are the groups of the board, in order; none means one list.
	Ranges []Range
	// RowPrices says a board row shows a price.
	RowPrices bool
	// PriceNote qualifies the prices shown, empty when there is nothing to say.
	PriceNote string
	// AlertNote says what an alert means for this provider, empty when it is
	// not worth saying.
	AlertNote string
	// Within is how soon an alert follows the stock: "within seconds". Empty
	// when the provider is read too rarely to promise it.
	Within string
}

// Adapter reads one provider.
type Adapter interface {
	ID() ID
	// Name is how the provider is called in a sentence: "Hetzner".
	Name() string
	Observe(ctx context.Context) (Observation, error)
	// OrderURL is where to order product in location.
	OrderURL(product, location string) string
	// OrderLabel is the text of a button that opens OrderURL.
	OrderLabel() string
	// Command is a one-line way to order from a terminal, empty when the
	// provider has none.
	Command(product, location string) string
	// Wording is how the provider names and groups its products.
	Wording() Wording
	// ProductName is the product's name in a sentence.
	ProductName(p Product) string
	// Specs is the product's specs line; board adds what the board shows.
	Specs(p Product, board bool) string
}
