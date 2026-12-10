// Package hetzner reads Hetzner Cloud: which server types can be ordered in
// which location right now.
package hetzner

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/developer-friendly/serversnag/internal/hcloud"
	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/provider"
)

const (
	locationsEvery = 6 * time.Hour
	locationsRetry = time.Minute
)

// Client is the Hetzner Cloud API as the adapter needs it.
type Client interface {
	ServerTypes(ctx context.Context) ([]hcloud.ServerType, hcloud.RateLimit, error)
	Locations(ctx context.Context) ([]hcloud.Location, error)
	Pricing(ctx context.Context) (hcloud.Pricing, error)
}

// Adapter is Hetzner Cloud as a provider.
type Adapter struct {
	client Client
	log    *logger.Logger
	now    func() time.Time

	mu            sync.Mutex
	locations     []hcloud.Location
	nextLocations time.Time
	prices        provider.Prices
	nextPrices    time.Time
}

// New builds the adapter.
func New(client Client, log *logger.Logger) *Adapter {
	return &Adapter{client: client, log: log, now: time.Now}
}

// ID is "hetzner".
func (a *Adapter) ID() provider.ID { return provider.Hetzner }

// Name is how Hetzner is called in a sentence.
func (a *Adapter) Name() string { return "Hetzner" }

// Wording speaks of server types, in one list.
func (a *Adapter) Wording() provider.Wording {
	return provider.Wording{Noun: "server types", One: "server type", Within: "within seconds"}
}

// ProductName is the server type's name in capitals: "CAX21".
func (a *Adapter) ProductName(p provider.Product) string { return strings.ToUpper(p.Name) }

// Specs reads "4 vCPU Arm64 · 8 GB RAM · 80 GB disk". The board shows the
// same.
func (a *Adapter) Specs(p provider.Product, _ bool) string {
	arch := "x86"
	if p.Architecture == "arm" {
		arch = "Arm64"
	}
	return fmt.Sprintf("%d vCPU %s · %s GB RAM · %d GB disk", p.Cores, arch, strconv.FormatFloat(p.MemoryGB, 'f', -1, 64), p.DiskGB)
}

// OrderLabel is the text of the button that opens the console.
func (a *Adapter) OrderLabel() string { return "Create in Hetzner Console" }

// OrderURL opens the console's create form with the type and location chosen.
func (a *Adapter) OrderURL(product, location string) string {
	return "https://console.hetzner.com/create/server?type=" + url.QueryEscape(product) + "&location=" + url.QueryEscape(location)
}

// Command is a ready-to-run hcloud CLI line.
func (a *Adapter) Command(product, location string) string {
	return "hcloud server create --type " + product + " --location " + location + " --image debian-13 --name snagged"
}

// Observe fetches the server types and folds in the location names and what
// the prices include, both refreshed every six hours. A failed refresh never
// fails the poll: the last answer is used, or none.
func (a *Adapter) Observe(ctx context.Context) (provider.Observation, error) {
	locations := a.refreshLocations(ctx)
	prices := a.refreshPrices(ctx)
	types, rl, err := a.client.ServerTypes(ctx)
	budget := provider.Budget{Limit: rl.Limit, Remaining: rl.Remaining}
	var rle *hcloud.RateLimitedError
	switch {
	case err == nil:
	case errors.As(err, &rle):
		return provider.Observation{Budget: budget}, &provider.RateLimitedError{Reset: rle.Reset}
	case errors.Is(err, hcloud.ErrEmptyResponse):
		return provider.Observation{Budget: budget}, fmt.Errorf("%w: %w", provider.ErrEmpty, err)
	default:
		return provider.Observation{Budget: budget}, fmt.Errorf("hetzner server types: %w", err)
	}
	obs := FromWire(types, locations)
	obs.Budget = budget
	obs.Prices = prices
	return obs, nil
}

// refreshPrices asks what the prices include, as often as the locations. A
// failure never fails the poll: the last answer is used, or none, and then no
// price is written out until Hetzner says.
func (a *Adapter) refreshPrices(ctx context.Context) provider.Prices {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if now.Before(a.nextPrices) {
		return a.prices
	}
	p, err := a.client.Pricing(ctx)
	if err != nil {
		a.log.Warn().Err(err).Msg("refresh hetzner pricing")
		a.nextPrices = now.Add(locationsRetry)
		return a.prices
	}
	a.prices, a.nextPrices = provider.Prices{}, now.Add(locationsEvery)
	if c := strings.ToUpper(strings.TrimSpace(p.Currency)); c != "" {
		a.prices = provider.Prices{Currency: c, Note: priceNote(p.VATRate)}
	}
	return a.prices
}

// priceNote says whether the gross prices Hetzner gives the account hold VAT.
// A rate that cannot be read says nothing.
func priceNote(vatRate string) string {
	r, err := strconv.ParseFloat(vatRate, 64)
	switch {
	case err != nil || math.IsNaN(r) || math.IsInf(r, 0) || r < 0:
		return ""
	case r == 0:
		return "The price excludes VAT."
	default:
		return "The price includes " + strconv.FormatFloat(r, 'f', -1, 64) + "% VAT."
	}
}

func (a *Adapter) refreshLocations(ctx context.Context) []hcloud.Location {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if now.Before(a.nextLocations) {
		return a.locations
	}
	locs, err := a.client.Locations(ctx)
	if err != nil {
		a.log.Warn().Err(err).Msg("refresh hetzner locations")
		a.nextLocations = now.Add(locationsRetry)
		return a.locations
	}
	a.locations, a.nextLocations = locs, now.Add(locationsEvery)
	return a.locations
}

// FromWire turns Hetzner's own lists into an observation. A deprecated type,
// or a location a type is being withdrawn from, is retired instead of offered.
func FromWire(types []hcloud.ServerType, locs []hcloud.Location) provider.Observation {
	var obs provider.Observation
	for _, l := range locs {
		obs.Locations = append(obs.Locations, provider.Location{Name: l.Name, City: l.City, Country: l.Country})
	}
	for _, st := range types {
		if st.Deprecation != nil {
			for _, l := range st.Locations {
				obs.Retired = append(obs.Retired, provider.Ref{Product: st.Name, Location: l.Name})
			}
			continue
		}
		obs.Products = append(obs.Products, provider.Product{
			Name: st.Name, Description: st.Description, Architecture: st.Architecture, CPUType: st.CPUType, Category: st.Category,
			Cores: st.Cores, MemoryGB: st.Memory, DiskGB: st.Disk,
		})
		prices := make(map[string]string, len(st.Prices))
		for _, p := range st.Prices {
			prices[p.Location] = p.PriceMonthly.Gross
		}
		for _, l := range st.Locations {
			if l.Deprecation != nil {
				obs.Retired = append(obs.Retired, provider.Ref{Product: st.Name, Location: l.Name})
				continue
			}
			stock := provider.StockUnavailable
			if l.Available {
				stock = provider.StockAvailable
			}
			obs.Offers = append(obs.Offers, provider.Offer{
				Product: st.Name, Location: l.Name, Available: l.Available, Stock: stock, PriceMonthly: prices[l.Name],
			})
		}
	}
	return obs
}
