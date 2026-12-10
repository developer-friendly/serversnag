// Package ovh reads OVHcloud's Eco dedicated servers (Kimsufi, So you Start,
// Rise): which plans can be delivered in which datacenter, from two public
// endpoints that need no account.
//
// A plan counts as available in a datacenter when its default configuration
// (the one its advertised price buys) can be delivered there within 24
// hours. A dearer configuration in stock does not count.
package ovh

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/provider"
)

const (
	// DefaultBaseURL is OVHcloud's European API.
	DefaultBaseURL = "https://eu.api.ovh.com/v1"
	// subsidiary decides the catalogue's plans, currency and tax: Ireland is
	// priced in euros.
	subsidiary = "IE"

	// priceNote is what the catalogue's price for subsidiary holds.
	priceNote = "The price includes Irish VAT. OVHcloud's one-off setup fee is not shown."

	catalogEvery   = 12 * time.Hour
	catalogRetry   = 10 * time.Minute
	requestTimeout = 30 * time.Second
	// The catalogue is about 12 MB and the availability list about 5.
	maxBody       = 32 << 20
	rateLimitWait = time.Minute
)

// Adapter is OVHcloud's Eco ranges as a provider.
type Adapter struct {
	base    string
	ranges  []string
	client  *http.Client
	log     *logger.Logger
	now     func() time.Time
	maxBody int64

	mu          sync.Mutex
	catalog     *catalog
	nextCatalog time.Time
	unlisted    map[string]bool // plans already reported as having no default configuration listed
}

// New builds the adapter for the given ranges ("kimsufi", "soyoustart",
// "rise"). It has its own HTTP client: OVH's answers are far larger and
// slower than what the shared one allows.
func New(baseURL string, ranges []string, log *logger.Logger) *Adapter {
	return &Adapter{
		base: strings.TrimRight(baseURL, "/"), ranges: ranges, log: log, now: time.Now, maxBody: maxBody,
		client: &http.Client{Timeout: requestTimeout}, unlisted: map[string]bool{},
	}
}

// ID is "ovh".
func (a *Adapter) ID() provider.ID { return provider.OVH }

// Name is how OVHcloud is called in a sentence.
func (a *Adapter) Name() string { return "OVHcloud" }

// Wording speaks of servers, grouped by OVHcloud's ranges.
func (a *Adapter) Wording() provider.Wording {
	return provider.Wording{
		Noun: "servers",
		One:  "server",
		Ranges: []provider.Range{
			{ID: "kimsufi", Name: "Kimsufi"},
			{ID: "soyoustart", Name: "So you Start"},
			{ID: "rise", Name: "Rise"},
		},
		RowPrices: true,
		PriceNote: priceNote,
		AlertNote: "An alert means OVHcloud reports the advertised configuration deliverable within 24 hours.",
	}
}

// ProductName is the plan's own name ("KS-1"), or its code in capitals.
func (a *Adapter) ProductName(p provider.Product) string {
	return cmp.Or(p.Description, strings.ToUpper(p.Name))
}

// Specs reads "4 cores x86 · 32 GB RAM · 4 TB disk"; the board swaps the
// architecture for the processor: "Intel Xeon-D 1520 · 4 cores · ...". The
// processor and the disk are left out when unknown.
func (a *Adapter) Specs(p provider.Product, board bool) string {
	var parts []string
	cores := strconv.Itoa(p.Cores) + " cores"
	switch {
	case !board:
		arch := "x86"
		if p.Architecture == "arm" {
			arch = "Arm64"
		}
		parts = append(parts, cores+" "+arch)
	case p.CPUType != "":
		parts = append(parts, p.CPUType, cores)
	default:
		parts = append(parts, cores)
	}
	parts = append(parts, strconv.FormatFloat(p.MemoryGB, 'f', -1, 64)+" GB RAM")
	if p.DiskGB > 0 {
		parts = append(parts, diskText(p.DiskGB)+" disk")
	}
	return strings.Join(parts, " · ")
}

// diskText writes a size in gigabytes as "960 GB", "1.9 TB" or "4 TB".
func diskText(gb int) string {
	if gb < 1000 {
		return strconv.Itoa(gb) + " GB"
	}
	return strings.TrimSuffix(strconv.FormatFloat(float64(gb)/1000, 'f', 1, 64), ".0") + " TB"
}

// OrderLabel is the text of the button that opens a plan's page.
func (a *Adapter) OrderLabel() string { return "Order at OVHcloud" }

// Command is empty: ordering a dedicated server takes an account and a cart.
func (a *Adapter) Command(_, _ string) string { return "" }

// OrderURL is the plan's page on OVH's site, where the datacenter is chosen;
// the shop's home page for a plan the catalogue does not have.
func (a *Adapter) OrderURL(product, _ string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.catalog != nil {
		if pl, ok := a.catalog.plans[product]; ok {
			return pl.page
		}
	}
	return site
}

// entry is one configuration of one plan in OVH's availability list.
type entry struct {
	PlanCode      string `json:"planCode"`
	Memory        string `json:"memory"`
	Storage       string `json:"storage"`
	SystemStorage string `json:"systemStorage"`
	Datacenters   []struct {
		Datacenter   string `json:"datacenter"`
		Availability string `json:"availability"`
	} `json:"datacenters"`
}

// Observe reads the availability list and reports, for every tracked plan,
// its default configuration in each datacenter.
func (a *Adapter) Observe(ctx context.Context) (provider.Observation, error) {
	cat, err := a.currentCatalog(ctx)
	if err != nil {
		return provider.Observation{}, err
	}
	body, err := a.get(ctx, "/dedicated/server/datacenter/availabilities")
	if err != nil {
		return provider.Observation{}, err
	}
	var entries []entry
	if err := json.Unmarshal(body, &entries); err != nil {
		return provider.Observation{}, fmt.Errorf("decode ovh availability: %w", err)
	}
	byPlan := map[string][]entry{}
	for _, e := range entries {
		if _, tracked := cat.plans[e.PlanCode]; tracked {
			byPlan[e.PlanCode] = append(byPlan[e.PlanCode], e)
		}
	}

	// The catalogue is refused unless it is priced in euros.
	obs := provider.Observation{Products: cat.products, Locations: slices.Clone(cat.locations), Prices: provider.Prices{Currency: "EUR", Note: priceNote}}
	for _, p := range cat.products {
		pl := cat.plans[p.Name]
		e, ok := defaultEntry(pl, byPlan[p.Name])
		if !ok {
			a.reportUnlisted(p.Name)
			continue
		}
		for _, dc := range e.Datacenters {
			o := offerFor(dc.Availability)
			o.Product, o.Location, o.PriceMonthly = p.Name, dc.Datacenter, pl.price
			obs.Offers = append(obs.Offers, o)
			if !slices.ContainsFunc(obs.Locations, func(l provider.Location) bool { return l.Name == dc.Datacenter }) {
				obs.Locations = append(obs.Locations, place(dc.Datacenter))
			}
		}
	}
	if len(obs.Offers) == 0 {
		return provider.Observation{}, fmt.Errorf("%w: ovh lists none of the tracked plans", provider.ErrEmpty)
	}
	return obs, nil
}

// defaultEntry picks, among a plan's configurations, the default one. When
// several fit (two that differ by a part the catalogue names more precisely),
// the closest match wins.
func defaultEntry(pl plan, entries []entry) (best entry, found bool) {
	score := -1
	for _, e := range entries {
		if !named(pl.memory, e.Memory) || !named(pl.storage, e.Storage) {
			continue
		}
		if e.SystemStorage != "" && pl.system != "" && !named(pl.system, e.SystemStorage) {
			continue
		}
		if s := len(e.Memory) + len(e.Storage) + len(e.SystemStorage); s > score {
			best, found, score = e, true, s
		}
	}
	return best, found
}

// leadTime is OVH's wording for "deliverable within N hours".
var leadTime = regexp.MustCompile(`^\d+H$`)

// offerFor turns one of OVH's availability words into an offer:
//
//	1H-high             available
//	1H-low              available, low stock
//	24H                 available, delivered within 24 hours
//	72H, 480H, …        not available now; the lead time is passed on
//	unknown, comingSoon OVH does not say: never read as sold out
//	anything else       not available
func offerFor(status string) provider.Offer {
	switch {
	case status == "1H-high":
		return provider.Offer{Available: true, Stock: provider.StockAvailable}
	case status == "1H-low":
		return provider.Offer{Available: true, Stock: provider.StockLow}
	case status == "24H":
		return provider.Offer{Available: true, Stock: provider.StockAvailable, LeadTime: status}
	case leadTime.MatchString(status):
		return provider.Offer{Stock: provider.StockUnavailable, LeadTime: status}
	case status == "unknown" || status == "comingSoon":
		return provider.Offer{Stock: provider.StockUnknown}
	default:
		return provider.Offer{Stock: provider.StockUnavailable}
	}
}

// reportUnlisted says once per plan that its default configuration is not in
// the availability list, so the plan cannot be judged and is not offered.
func (a *Adapter) reportUnlisted(planCode string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.unlisted[planCode] {
		return
	}
	a.unlisted[planCode] = true
	a.log.Warn().Str("plan", planCode).Msg("ovh lists no default configuration for a tracked plan; not offered")
}

// currentCatalog returns the catalogue, refreshed every 12 hours. A failed
// refresh keeps the previous one and is tried again 10 minutes later. With
// none yet it is an error, since availability cannot be read without it, and
// it is asked for again on every poll until there is one.
func (a *Adapter) currentCatalog(ctx context.Context) (*catalog, error) {
	a.mu.Lock()
	cat, due := a.catalog, a.catalog == nil || !a.now().Before(a.nextCatalog)
	a.mu.Unlock()
	if !due {
		return cat, nil
	}
	fresh, err := a.fetchCatalog(ctx)

	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		a.nextCatalog = a.now().Add(catalogRetry)
		if a.catalog == nil {
			return nil, err
		}
		a.log.Warn().Err(err).Msg("refresh ovh catalogue; keeping the previous one")
		return a.catalog, nil
	}
	for _, planCode := range fresh.skipped {
		a.log.Warn().Str("plan", planCode).Msg("ovh plan left out: its default memory or storage could not be read")
	}
	a.catalog, a.nextCatalog = fresh, a.now().Add(catalogEvery)
	return fresh, nil
}

func (a *Adapter) fetchCatalog(ctx context.Context) (*catalog, error) {
	body, err := a.get(ctx, "/order/catalog/public/eco?ovhSubsidiary="+subsidiary)
	if err != nil {
		return nil, err
	}
	return parseCatalog(body, a.ranges)
}

// get fetches one of OVH's public endpoints. Too many requests is reported
// as a rate limit a minute long: OVH states no reset time.
func (a *Adapter) get(ctx context.Context, path string) (body []byte, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.base+path, nil)
	if err != nil {
		return nil, fmt.Errorf("ovh request: %w", err)
	}
	req.Header.Set("User-Agent", notify.UserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ovh %s: %w", req.URL.Path, err)
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("ovh %s: close: %w", req.URL.Path, cerr)
		}
	}()
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, &provider.RateLimitedError{Reset: a.now().Add(rateLimitWait)}
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("ovh %s: status %d", req.URL.Path, resp.StatusCode)
	}
	body, err = io.ReadAll(io.LimitReader(resp.Body, a.maxBody+1))
	if err != nil {
		return nil, fmt.Errorf("ovh %s: read: %w", req.URL.Path, err)
	}
	if int64(len(body)) > a.maxBody {
		return nil, fmt.Errorf("ovh %s: answer larger than %d bytes", req.URL.Path, a.maxBody)
	}
	return body, nil
}
