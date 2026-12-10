package ovh

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/provider"
)

// site is OVHcloud's Eco shop for the subsidiary whose catalogue is read.
const site = "https://eco.ovhcloud.com/en-ie/"

// catalog is what OVH sells in the tracked ranges, as the adapter needs it.
type catalog struct {
	products  []provider.Product
	locations []provider.Location
	plans     map[string]plan // by plan code
	skipped   []string        // plans left out because their default add-ons could not be read
}

// plan is one product's default configuration: what its advertised price
// buys, and what "available" is judged on.
type plan struct {
	memory, storage, system string // default add-ons, as the catalogue names them
	price                   string // per month, tax included
	page                    string // its page on OVH's site
}

// The catalogue as OVH serves it, trimmed to what is read.
type wireCatalog struct {
	Locale struct {
		CurrencyCode string `json:"currencyCode"`
	} `json:"locale"`
	Plans    []wirePlan    `json:"plans"`
	Products []wireProduct `json:"products"`
}

type wirePlan struct {
	PlanCode      string `json:"planCode"`
	InvoiceName   string `json:"invoiceName"` // "KS-1 | Intel Xeon-D 1520"
	Product       string `json:"product"`
	AddonFamilies []struct {
		Name    string `json:"name"`
		Default string `json:"default"`
	} `json:"addonFamilies"`
	Pricings []struct {
		Capacities   []string `json:"capacities"`
		Commitment   int      `json:"commitment"`
		Interval     int      `json:"interval"`
		IntervalUnit string   `json:"intervalUnit"`
		Price        int64    `json:"price"` // 1e-8 of the currency
		Tax          int64    `json:"tax"`
		Mode         string   `json:"mode"`
	} `json:"pricings"`
	Configurations []struct {
		Name   string   `json:"name"`
		Values []string `json:"values"`
	} `json:"configurations"`
}

type wireProduct struct {
	Name  string `json:"name"`
	Blobs struct {
		Technical struct {
			Server struct {
				Range string `json:"range"`
				CPU   struct {
					Brand  string `json:"brand"`
					Model  string `json:"model"`
					Cores  int    `json:"cores"`
					Number int    `json:"number"`
				} `json:"cpu"`
			} `json:"server"`
		} `json:"technical"`
	} `json:"blobs"`
}

// parseCatalog reads the plans of the given ranges out of OVH's catalogue.
func parseCatalog(body []byte, ranges []string) (*catalog, error) {
	var w wireCatalog
	if err := json.Unmarshal(body, &w); err != nil {
		return nil, fmt.Errorf("decode ovh catalogue: %w", err)
	}
	// Prices are shown and compared as euros.
	if w.Locale.CurrencyCode != "EUR" {
		return nil, fmt.Errorf("ovh catalogue is priced in %q, not EUR", w.Locale.CurrencyCode)
	}
	servers := make(map[string]wireProduct, len(w.Products))
	for _, p := range w.Products {
		servers[p.Name] = p
	}
	cat := &catalog{plans: map[string]plan{}}
	for _, wp := range w.Plans {
		server := servers[wp.Product].Blobs.Technical.Server
		if !slices.Contains(ranges, server.Range) {
			continue
		}
		var pl plan
		for _, f := range wp.AddonFamilies {
			switch f.Name {
			case "memory":
				pl.memory = f.Default
			case "storage":
				pl.storage = f.Default
			case "system-storage":
				pl.system = f.Default
			}
		}
		memory, okMemory := memoryGB(pl.memory)
		disk, okDisk := planDiskGB(pl.storage, pl.system)
		if !okMemory || !okDisk {
			cat.skipped = append(cat.skipped, wp.PlanCode)
			continue
		}
		for _, q := range wp.Pricings {
			if q.Mode == "default" && q.Commitment == 0 && q.Interval == 1 && q.IntervalUnit == "month" && slices.Contains(q.Capacities, "renew") {
				pl.price = strconv.FormatFloat(float64(q.Price+q.Tax)/1e8, 'f', 2, 64)
			}
		}
		name, _, _ := strings.Cut(wp.InvoiceName, " | ")
		name = strings.TrimSpace(name)
		pl.page = page(name, server.Range)
		cat.plans[wp.PlanCode] = pl
		cat.products = append(cat.products, provider.Product{
			Name: wp.PlanCode, Description: name, Architecture: "x86",
			CPUType: strings.TrimSpace(server.CPU.Brand + " " + server.CPU.Model), Category: sectionOf(name, server.Range),
			Cores: server.CPU.Cores * max(server.CPU.Number, 1), MemoryGB: memory, DiskGB: disk,
		})
		for _, c := range wp.Configurations {
			if c.Name != "dedicated_datacenter" {
				continue
			}
			for _, dc := range c.Values {
				if !slices.ContainsFunc(cat.locations, func(l provider.Location) bool { return l.Name == dc }) {
					cat.locations = append(cat.locations, place(dc))
				}
			}
		}
	}
	if len(cat.products) == 0 {
		return nil, errors.New("ovh catalogue has no plan of the tracked ranges")
	}
	return cat, nil
}

// places are OVH's datacenter codes. One it does not know shows as its code.
var places = map[string]provider.Location{
	"gra": {Name: "gra", City: "Gravelines", Country: "FR"},
	"sbg": {Name: "sbg", City: "Strasbourg", Country: "FR"},
	"rbx": {Name: "rbx", City: "Roubaix", Country: "FR"},
	"bhs": {Name: "bhs", City: "Beauharnois", Country: "CA"},
	"waw": {Name: "waw", City: "Warsaw", Country: "PL"},
	"fra": {Name: "fra", City: "Frankfurt", Country: "DE"},
	"lon": {Name: "lon", City: "London", Country: "GB"},
	"sgp": {Name: "sgp", City: "Singapore", Country: "SG"},
	"syd": {Name: "syd", City: "Sydney", Country: "AU"},
	"ynm": {Name: "ynm", City: "Mumbai", Country: "IN"},

	"eu-west-par-a": {Name: "eu-west-par-a", City: "Paris", Country: "FR"},
	"eu-west-par-b": {Name: "eu-west-par-b", City: "Paris", Country: "FR"},
	"eu-west-par-c": {Name: "eu-west-par-c", City: "Paris", Country: "FR"},
}

func place(dc string) provider.Location {
	if l, ok := places[dc]; ok {
		return l
	}
	return provider.Location{Name: dc, City: dc}
}

// sections are where OVH's site files a plan, by the first word of its name.
var sections = map[string]string{"ks": "kimsufi", "sys": "soyoustart", "rise": "rise"}

// sectionOf is the range a plan belongs to. It follows the plan's name, which
// is how OVH's site files it (SYS-6 is listed in the kimsufi range but sold
// as So you Start), and falls back to the catalogue's range.
func sectionOf(name, serverRange string) string {
	first, _, _ := strings.Cut(slugOf(name), "-")
	if section, ok := sections[first]; ok {
		return section
	}
	return serverRange
}

// page is a plan's own page on OVH's site, where it is configured and
// ordered: /<section>/<name>/.
func page(name, serverRange string) string {
	return site + sectionOf(name, serverRange) + "/" + slugOf(name) + "/"
}

// slugOf is a plan's name as it appears in OVH's URLs.
func slugOf(name string) string {
	return strings.ReplaceAll(strings.ToLower(name), " ", "-")
}

var (
	memoryName = regexp.MustCompile(`^ram-(\d+)g(-|$)`)
	diskGroup  = regexp.MustCompile(`(\d+)x(\d+)(?:nvme|ssd|sas|sa)`)
)

// memoryGB reads the size out of a memory add-on's name: "ram-32g-ecc-2133".
func memoryGB(addon string) (float64, bool) {
	m := memoryName.FindStringSubmatch(addon)
	if m == nil {
		return 0, false
	}
	gb, err := strconv.ParseFloat(m[1], 64)
	return gb, err == nil
}

// diskGB sums the disks in a storage add-on's name:
// "hybridsoftraid-2x450nvme-1x4000sa" is 4900. No data disks is 0.
func diskGB(addon string) (int, bool) {
	if noDisks(addon) {
		return 0, true
	}
	groups := diskGroup.FindAllStringSubmatch(addon, -1)
	if groups == nil {
		return 0, false
	}
	total := 0
	for _, g := range groups {
		n, errN := strconv.Atoi(g[1])
		size, errSize := strconv.Atoi(g[2])
		if errN != nil || errSize != nil {
			return 0, false
		}
		total += n * size
	}
	return total, true
}

// planDiskGB is the disk a plan's default configuration comes with. A plan
// sold without data disks boots from its system disks, which then stand in
// for them: 0 only when there are none either.
func planDiskGB(storage, system string) (int, bool) {
	if !noDisks(storage) {
		return diskGB(storage)
	}
	if gb, ok := diskGB(system); ok {
		return gb, true
	}
	// A plan with no data disks and unreadable system storage is still a
	// plan: its specs omit a zero disk.
	return 0, true
}

// noDisks reports a storage add-on that has no data disks. The catalogue and
// the availability list name it differently.
func noDisks(addon string) bool {
	return begins(addon, "softraid-0disk") || begins(addon, "noraid-0")
}

// begins reports whether name is s or s followed by more "-" parts.
func begins(s, name string) bool {
	return s == name || strings.HasPrefix(s, name+"-")
}

// named reports whether the catalogue's add-on def is the one the
// availability list calls name. The catalogue appends the plan it belongs to
// ("softraid-2x2000sa-24sk10"); the list does not.
func named(def, name string) bool {
	return begins(def, name) || (noDisks(def) && noDisks(name))
}
