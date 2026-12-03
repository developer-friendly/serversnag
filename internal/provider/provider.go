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

// Product is one thing a provider sells: a server type or plan.
type Product struct {
	Name         string // the provider's key, lowercase: "cax21", "24sk102"
	Description  string // the name people know it by
	Architecture string // "arm" or "x86"
	CPUType      string
	Category     string
	Cores        int
	MemoryGB     float64
	DiskGB       int
}

// Location is a place a provider sells in.
type Location struct{ Name, City, Country string }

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
}
