package api

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/provider"
	"github.com/developer-friendly/serversnag/internal/provider/ovh"
)

var ovhAdapter = ovh.New("", nil, logger.NopPtr())

func ovhCell(t, l string, available bool, price string) availability.Cell {
	return availability.Cell{Pair: availability.Pair{Provider: provider.OVH, ServerType: t, Location: l}, Available: available, PriceMonthly: price}
}

func hetznerCell(t, l string, available bool, price string) availability.Cell {
	return availability.Cell{Pair: pair(t, l), Available: available, PriceMonthly: price}
}

// ks2 is KS-2 as OVHcloud sells it in one region.
func ks2(planCode string) provider.Product {
	return provider.Product{Name: planCode, Description: "KS-2", Architecture: "x86", CPUType: "Intel Core i7", Category: "kimsufi", Cores: 4, MemoryGB: 32, DiskGB: 4000}
}

func ovhLocations(names ...string) []provider.Location {
	locs := make([]provider.Location, 0, len(names))
	for _, n := range names {
		locs = append(locs, provider.Location{Name: n, City: n})
	}
	return locs
}

func marshal(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func rowNames(rows []RowBody) []string {
	names := make([]string, 0, len(rows))
	for _, r := range rows {
		names = append(names, r.Name)
	}
	return names
}

// OVHcloud sells KS-2 under one plan code per region; the board shows it once.
func TestRowsFoldRegionalPlanCodes(t *testing.T) {
	for _, tc := range []struct {
		name               string
		sgp, syd           string
		sgpAvail, sydAvail bool
		price              string
		orderable          bool
	}{
		{name: "prices differ", sgp: "67.64", syd: "70.10", price: "from €67.64"},
		{name: "prices equal", sgp: "67.64", syd: "67.64", price: "€67.64"},
		{name: "one cell available", sgp: "67.64", syd: "70.10", sydAvail: true, price: "from €67.64", orderable: true},
		{name: "one cell unpriced", sgp: "", syd: "70.10", price: "€70.10"},
		{name: "one price unparsable", sgp: "n/a", syd: "70.10", price: "€70.10"},
		{name: "no cell priced", sgp: "", syd: "", price: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := availability.Snapshot{
				Provider:  provider.OVH,
				Prices:    eur,
				Types:     []provider.Product{ks2("24sk202-syd"), ks2("24sk202-sgp")},
				Locations: ovhLocations("sgp", "syd"),
				Cells: []availability.Cell{
					ovhCell("24sk202-sgp", "sgp", tc.sgpAvail, tc.sgp),
					ovhCell("24sk202-syd", "syd", tc.sydAvail, tc.syd),
				},
			}
			rows := buildRows(s, ovhAdapter, false)
			if len(rows) != 1 {
				t.Fatalf("rows = %+v, want one", rows)
			}
			r := rows[0]
			if r.Name != "KS-2" || !slices.Equal(r.ServerTypes, []string{"24sk202-sgp", "24sk202-syd"}) {
				t.Errorf("row %q of %v", r.Name, r.ServerTypes)
			}
			if r.Specs != "Intel Core i7 · 4 cores · 32 GB RAM · 4 TB disk" {
				t.Errorf("Specs = %q", r.Specs)
			}
			if r.Price != tc.price {
				t.Errorf("Price = %q, want %q", r.Price, tc.price)
			}
			if r.Orderable != tc.orderable {
				t.Errorf("Orderable = %v, want %v", r.Orderable, tc.orderable)
			}
		})
	}
}

// Two plan codes of one name in one place cannot share a row: every product
// of that name gets its own, and other names are not affected.
func TestRowsDoNotFoldWhenAPlaceIsShared(t *testing.T) {
	ks1 := provider.Product{Name: "24sk102", Description: "KS-1", Architecture: "x86", CPUType: "Intel Xeon-D 1520", Category: "kimsufi", Cores: 4, MemoryGB: 32, DiskGB: 4000}
	s := availability.Snapshot{
		Provider:  provider.OVH,
		Prices:    eur,
		Types:     []provider.Product{ks2("24sk202-sgp"), ks2("24sk202-syd"), ks1},
		Locations: ovhLocations("gra", "sgp", "syd"),
		Cells: []availability.Cell{
			ovhCell("24sk102", "gra", false, "20.90"),
			ovhCell("24sk102", "sgp", false, "20.90"),
			ovhCell("24sk202-sgp", "sgp", false, "67.64"),
			ovhCell("24sk202-syd", "sgp", false, "70.10"),
			ovhCell("24sk202-syd", "syd", false, "70.10"),
		},
	}
	rows := buildRows(s, ovhAdapter, false)
	want := []RowBody{
		{Name: "KS-1", Price: "€20.90", ServerTypes: []string{"24sk102"}},
		{Name: "KS-2 (24sk202-sgp)", Price: "€67.64", ServerTypes: []string{"24sk202-sgp"}},
		{Name: "KS-2 (24sk202-syd)", Price: "€70.10", ServerTypes: []string{"24sk202-syd"}},
	}
	if len(rows) != len(want) {
		t.Fatalf("rows = %v, want %v", rowNames(rows), rowNames(want))
	}
	for i, w := range want {
		if rows[i].Name != w.Name || rows[i].Price != w.Price || !slices.Equal(rows[i].ServerTypes, w.ServerTypes) {
			t.Errorf("rows[%d] = %+v, want %+v", i, rows[i], w)
		}
	}
}

func rangedSnapshot() availability.Snapshot {
	return availability.Snapshot{
		Provider: provider.OVH,
		Prices:   eur,
		Types: []provider.Product{
			{Name: "24sk102", Description: "KS-1", Category: "kimsufi", CPUType: "Intel Xeon-D 1520", Cores: 4, MemoryGB: 32, DiskGB: 4000},
			{Name: "24sk202", Description: "KS-2", Category: "kimsufi", CPUType: "Intel Core i7", Cores: 4, MemoryGB: 32, DiskGB: 4000},
			{Name: "24sys01", Description: "SYS-1", Category: "soyoustart", CPUType: "Intel Xeon-E 2136", Cores: 6, MemoryGB: 32, DiskGB: 1000},
			{Name: "24rise01", Description: "RISE-1", Category: "rise", CPUType: "Intel Xeon-E 2386G", Cores: 6, MemoryGB: 32, DiskGB: 1000},
			{Name: "24rise02", Description: "RISE-2", Category: "rise", CPUType: "Intel Xeon-E 2388G", Cores: 8, MemoryGB: 32, DiskGB: 1000},
		},
		// Board order, which is not the alphabet's.
		Locations: ovhLocations("rbx", "gra", "fra", "bhs", "sbg"),
		Cells: []availability.Cell{
			// KS-2 is cheaper than KS-1 although its name sorts after; 9.99
			// before 10.50 also tells numbers from strings.
			ovhCell("24sk102", "fra", false, "10.50"),
			ovhCell("24sk202", "gra", true, "9.99"),
			ovhCell("24sys01", "rbx", false, "50.00"),
			ovhCell("24sys01", "gra", false, "50.00"),
			// RISE-1 has no price: it comes last.
			ovhCell("24rise01", "bhs", false, ""),
			ovhCell("24rise02", "gra", false, "90.00"),
		},
	}
}

func TestGroupsByRange(t *testing.T) {
	groups := buildGroups(rangedSnapshot(), ovhAdapter, false)
	want := []struct {
		id, name, summary string
		locations, rows   []string
	}{
		{"kimsufi", "Kimsufi", "2 servers · 1 orderable", []string{"gra", "fra"}, []string{"KS-2", "KS-1"}},
		{"soyoustart", "So you Start", "1 server · 0 orderable", []string{"rbx", "gra"}, []string{"SYS-1"}},
		{"rise", "Rise", "2 servers · 0 orderable", []string{"gra", "bhs"}, []string{"RISE-2", "RISE-1"}},
	}
	if len(groups) != len(want) {
		t.Fatalf("groups = %+v", groups)
	}
	for i, w := range want {
		g := groups[i]
		if g.ID != w.id || g.Name != w.name || g.Summary != w.summary || !g.Priced {
			t.Errorf("group %d = %q %q %q priced %v, want %q %q %q priced", i, g.ID, g.Name, g.Summary, g.Priced, w.id, w.name, w.summary)
		}
		if !slices.Equal(g.Locations, w.locations) {
			t.Errorf("group %q locations = %v, want %v", g.ID, g.Locations, w.locations)
		}
		if got := rowNames(g.Rows); !slices.Equal(got, w.rows) {
			t.Errorf("group %q rows = %v, want %v", g.ID, got, w.rows)
		}
	}
	if p := groups[0].Rows[0].Price; p != "€9.99" {
		t.Errorf("KS-2 price = %q", p)
	}

	t.Run("a range without rows has no group", func(t *testing.T) {
		s := rangedSnapshot()
		s.Cells = slices.DeleteFunc(s.Cells, func(c availability.Cell) bool { return c.ServerType == "24sys01" })
		var ids []string
		for _, g := range buildGroups(s, ovhAdapter, false) {
			ids = append(ids, g.ID)
		}
		if !slices.Equal(ids, []string{"kimsufi", "rise"}) {
			t.Errorf("groups %v", ids)
		}
	})

	t.Run("equal prices order by name as strings", func(t *testing.T) {
		s := availability.Snapshot{
			Provider: provider.OVH,
			Prices:   eur,
			Types: []provider.Product{
				{Name: "24sk20", Description: "KS-2", Category: "kimsufi"},
				{Name: "24sk100", Description: "KS-10", Category: "kimsufi"},
			},
			Cells: []availability.Cell{ovhCell("24sk20", "gra", false, "20.00"), ovhCell("24sk100", "gra", false, "20.00")},
		}
		if got := rowNames(buildRows(s, ovhAdapter, false)); !slices.Equal(got, []string{"KS-10", "KS-2"}) {
			t.Errorf("rows %v", got)
		}
	})
}

// A row whose range the provider does not name, or whose product is missing
// from the catalogue, still reaches the board, after the named ranges.
func TestRowOfUnknownRangeIsKept(t *testing.T) {
	s := availability.Snapshot{
		Provider: provider.OVH,
		Prices:   eur,
		Types: []provider.Product{
			{Name: "25new01", Description: "NEW-1", Category: ""},
			{Name: "24adv01", Description: "ADV-1", Category: "advance"},
			{Name: "24rise01", Description: "RISE-1", Category: "rise"},
		},
		Locations: ovhLocations("gra", "rbx"),
		Cells: []availability.Cell{
			ovhCell("25new01", "gra", true, "30.00"),
			ovhCell("24sk102", "rbx", false, "20.90"), // not in Types
			ovhCell("24adv01", "gra", false, "80.00"),
			ovhCell("24rise01", "rbx", false, "60.00"),
		},
	}
	groups := buildGroups(s, ovhAdapter, false)
	want := []struct {
		id, summary string
		locations   []string
		rows        []string
	}{
		{"rise", "1 server · 0 orderable", []string{"rbx"}, []string{"RISE-1"}},
		{"advance", "1 server · 0 orderable", []string{"gra"}, []string{"ADV-1"}},
		{"other", "2 servers · 1 orderable", []string{"gra", "rbx"}, []string{"24SK102", "NEW-1"}},
	}
	if len(groups) != len(want) {
		t.Fatalf("groups = %+v", groups)
	}
	for i, w := range want {
		g := groups[i]
		if g.ID != w.id || g.Summary != w.summary || !g.Priced {
			t.Errorf("group %d = %q %q priced %v, want %q %q", i, g.ID, g.Summary, g.Priced, w.id, w.summary)
		}
		if i > 0 && g.Name != w.id {
			t.Errorf("trailing group %q is named %q", g.ID, g.Name)
		}
		if !slices.Equal(g.Locations, w.locations) || !slices.Equal(rowNames(g.Rows), w.rows) {
			t.Errorf("group %q: locations %v rows %v, want %v %v", g.ID, g.Locations, rowNames(g.Rows), w.locations, w.rows)
		}
	}
	stub := groups[2].Rows[0]
	if !slices.Equal(stub.ServerTypes, []string{"24sk102"}) || stub.Price != "€20.90" {
		t.Errorf("row of a type missing from Types: %+v", stub)
	}
}

// eur is the basis of a board priced in euros.
var eur = provider.Prices{Currency: "EUR"}

func TestHetznerGroup(t *testing.T) {
	s := availability.Snapshot{
		Provider: provider.Hetzner,
		Prices:   eur,
		Types: []provider.Product{
			{Name: "cx23", Architecture: "x86", Cores: 2, MemoryGB: 4, DiskGB: 40},
			{Name: "cax21", Architecture: "arm", Cores: 4, MemoryGB: 8, DiskGB: 80},
			{Name: "cax11", Architecture: "arm", Cores: 2, MemoryGB: 4, DiskGB: 40},
		},
		Locations: []provider.Location{{Name: "fsn1"}, {Name: "nbg1"}, {Name: "ash"}},
		Cells: []availability.Cell{
			hetznerCell("cax11", "fsn1", true, "3.79"),
			hetznerCell("cax21", "nbg1", false, "6.49"),
			hetznerCell("cx23", "fsn1", false, "3.4900000000000000"),
			hetznerCell("cx23", "nbg1", false, "3.4900000000000000"),
			hetznerCell("cx23", "ash", false, "17.4900000000000000"),
		},
	}
	groups := buildGroups(s, hetznerAdapter, false)
	if len(groups) != 1 {
		t.Fatalf("groups = %+v", groups)
	}
	g := groups[0]
	if g.ID != "" || g.Name != "" || g.Summary != "" || !g.Priced {
		t.Errorf("group = %q %q %q priced %v", g.ID, g.Name, g.Summary, g.Priced)
	}
	// Arm64 first, then by name: the cheapest row (CX23) does not lead.
	if got := rowNames(g.Rows); !slices.Equal(got, []string{"CAX11", "CAX21", "CX23"}) {
		t.Errorf("rows %v", got)
	}
	// The rows follow the board's server_types, as today.
	var types []string
	for _, st := range AvailabilityBody(s, hetznerAdapter, now).ServerTypes {
		types = append(types, st.Name)
	}
	var first []string
	for _, r := range g.Rows {
		first = append(first, r.ServerTypes[0])
	}
	if !slices.Equal(first, types) {
		t.Errorf("rows %v, server_types %v", first, types)
	}
	// A type that costs more in some locations reads "from" its lowest price.
	if got := []string{g.Rows[0].Price, g.Rows[1].Price, g.Rows[2].Price}; !slices.Equal(got, []string{"€3.79", "€6.49", "from €3.49"}) {
		t.Errorf("prices %q", got)
	}
	if got := marshal(t, g.Rows[0]); got != `{"name":"CAX11","specs":"2 vCPU Arm64 · 4 GB RAM · 40 GB disk","price":"€3.79","orderable":true,"server_types":["cax11"]}` {
		t.Errorf("row JSON %s", got)
	}
	if !slices.Equal(g.Locations, []string{"fsn1", "nbg1", "ash"}) {
		t.Errorf("locations %v", g.Locations)
	}
}

// pricedBoard is one Hetzner type sold at two prices.
func pricedBoard(prices provider.Prices) availability.Snapshot {
	return availability.Snapshot{
		Provider:  provider.Hetzner,
		Prices:    prices,
		Types:     []provider.Product{{Name: "cx23", Architecture: "x86", Cores: 2, MemoryGB: 4, DiskGB: 40}},
		Locations: []provider.Location{{Name: "fsn1"}, {Name: "ash"}},
		Cells: []availability.Cell{
			hetznerCell("cx23", "fsn1", true, "5.4900000000000000"),
			hetznerCell("cx23", "ash", true, "17.4900000000000000"),
		},
	}
}

// While the provider has not said what it charges in, no price is written
// out anywhere: a symbol is never guessed. The stored price is still served.
func TestUnknownCurrencyShowsNoPrice(t *testing.T) {
	body := AvailabilityBody(pricedBoard(provider.Prices{}), hetznerAdapter, now)
	if body.Currency != "" || body.PriceNote != "" {
		t.Errorf("currency %q note %q", body.Currency, body.PriceNote)
	}
	for _, g := range body.Groups {
		if g.Priced || g.Rows[0].Price != "" {
			t.Errorf("group priced %v, row price %q", g.Priced, g.Rows[0].Price)
		}
	}
	for _, c := range body.Cells {
		if c.PriceLabel != "" || c.PriceMonthly == "" {
			t.Errorf("%s@%s label %q, price_monthly %q", c.ServerType, c.Location, c.PriceLabel, c.PriceMonthly)
		}
	}
}

// An account billed in dollars reads in dollars, everywhere.
func TestUSDBoard(t *testing.T) {
	body := AvailabilityBody(pricedBoard(provider.Prices{Currency: "USD", Note: "The price includes 8.1% VAT."}), hetznerAdapter, now)
	if body.Currency != "USD" || body.PriceNote != "The price includes 8.1% VAT." {
		t.Errorf("currency %q note %q", body.Currency, body.PriceNote)
	}
	if r := body.Groups[0].Rows[0]; r.Price != "from $5.49" || !body.Groups[0].Priced {
		t.Errorf("row price %q, priced %v", r.Price, body.Groups[0].Priced)
	}
	labels := map[string]string{}
	for _, c := range body.Cells {
		labels[c.Location] = c.PriceLabel
		if c.PriceMonthly == "" || strings.Contains(c.PriceMonthly, "$") {
			t.Errorf("price_monthly %q must stay as stored", c.PriceMonthly)
		}
	}
	if labels["fsn1"] != "$5.49/mo" || labels["ash"] != "$17.49/mo" {
		t.Errorf("labels %v", labels)
	}
}

// A cell without a price is not a different price.
func TestMixedPricesInARow(t *testing.T) {
	for _, tc := range []struct {
		name   string
		prices []string
		want   string
	}{
		{"two tiers among gaps", []string{"", "0", "7.00", "9.00"}, "from €7.00"},
		{"one price and a gap", []string{"", "7.00"}, "€7.00"},
		{"none", []string{"", "0", "abc"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := availability.Snapshot{Provider: provider.Hetzner, Prices: eur, Types: []provider.Product{{Name: "cx23"}}}
			for i, p := range tc.prices {
				s.Cells = append(s.Cells, hetznerCell("cx23", fmt.Sprintf("loc%d", i), false, p))
			}
			g := buildGroups(s, hetznerAdapter, false)[0]
			if g.Rows[0].Price != tc.want || g.Priced != (tc.want != "") {
				t.Errorf("price %q priced %v, want %q", g.Rows[0].Price, g.Priced, tc.want)
			}
		})
	}
}

// The key names are a contract with the site; empty lists are [], never null.
func TestGroupJSON(t *testing.T) {
	s := availability.Snapshot{
		Provider: provider.OVH,
		Prices:   eur,
		Types:    []provider.Product{ks2("24sk202-sgp")},
		// The cell's location is not on the board: the group lists none.
		Cells: []availability.Cell{ovhCell("24sk202-sgp", "sgp", true, "67.64")},
	}
	want := `[{"id":"kimsufi","name":"Kimsufi","summary":"1 server · 1 orderable","priced":true,"locations":[],` +
		`"rows":[{"name":"KS-2","specs":"Intel Core i7 · 4 cores · 32 GB RAM · 4 TB disk","price":"€67.64","orderable":true,"server_types":["24sk202-sgp"]}]}]`
	if got := marshal(t, buildGroups(s, ovhAdapter, false)); got != want {
		t.Errorf("groups JSON\n got %s\nwant %s", got, want)
	}
}

func TestEmptyBoardHasNoGroups(t *testing.T) {
	for _, tc := range []struct {
		name string
		a    provider.Adapter
	}{{"hetzner", hetznerAdapter}, {"ovh", ovhAdapter}} {
		t.Run(tc.name, func(t *testing.T) {
			s := availability.Snapshot{
				Provider:  tc.a.ID(),
				Prices:    eur,
				Types:     []provider.Product{{Name: "cax11"}, ks2("24sk202-sgp")},
				Locations: ovhLocations("fsn1", "sgp"),
				Cells:     []availability.Cell{},
			}
			if got := marshal(t, buildGroups(s, tc.a, false)); got != "[]" {
				t.Errorf("groups %s, want []", got)
			}
			if got := marshal(t, buildRows(s, tc.a, false)); got != "[]" {
				t.Errorf("rows %s, want []", got)
			}
		})
	}
}

// A stale board cannot vouch for any cell: no row is orderable and the
// summaries count none.
func TestStaleBoardHasNoOrderableRow(t *testing.T) {
	s := rangedSnapshot()
	if got := buildGroups(s, ovhAdapter, false)[0].Summary; got != "2 servers · 1 orderable" {
		t.Fatalf("live summary %q", got)
	}
	groups := buildGroups(s, ovhAdapter, true)
	if got := groups[0].Summary; got != "2 servers · 0 orderable" {
		t.Errorf("stale summary %q", got)
	}
	for _, r := range buildRows(s, ovhAdapter, true) {
		if r.Orderable {
			t.Errorf("%s is orderable on a stale board", r.Name)
		}
	}
	h := testSnapshot()
	for _, r := range buildRows(h, hetznerAdapter, true) {
		if r.Orderable {
			t.Errorf("Hetzner %s is orderable on a stale board", r.Name)
		}
	}
}

// The same board gives the same groups, rows and lists whatever order its
// types and cells come in.
func TestGroupsAreDeterministic(t *testing.T) {
	base := rangedSnapshot()
	base.Types = append(base.Types,
		// Folded: three regions of KS-4.
		provider.Product{Name: "24sk402-sgp", Description: "KS-4", Category: "kimsufi"},
		provider.Product{Name: "24sk402-syd", Description: "KS-4", Category: "kimsufi"},
		provider.Product{Name: "24sk402-lon", Description: "KS-4", Category: "kimsufi"},
		// Unfolded: both KS-3 plan codes are sold in gra.
		provider.Product{Name: "24sk300", Description: "KS-3", Category: "kimsufi"},
		provider.Product{Name: "24sk301", Description: "KS-3", Category: "kimsufi"},
		// Two trailing groups and a row in each.
		provider.Product{Name: "25new01", Description: "NEW-1"},
		provider.Product{Name: "24adv01", Description: "ADV-1", Category: "advance"},
		provider.Product{Name: "24zzz01", Description: "ZZZ-1", Category: "zzz"},
	)
	base.Cells = append(base.Cells,
		ovhCell("24sk402-sgp", "sgp", false, "67.64"),
		ovhCell("24sk402-syd", "syd", true, "70.10"),
		ovhCell("24sk402-lon", "lon", false, "9.99"), // ties KS-2 on price
		ovhCell("24sk300", "gra", false, "30.00"),
		ovhCell("24sk301", "gra", false, "30.00"),
		ovhCell("24sk301", "rbx", false, "31.00"),
		ovhCell("25new01", "bhs", false, ""),
		ovhCell("24adv01", "sbg", false, "80.00"),
		ovhCell("24zzz01", "fra", false, "1.00"),
		ovhCell("24nostub", "fra", false, "5.00"), // not in Types
	)
	base.Locations = ovhLocations("rbx", "gra", "lon", "fra", "sgp", "bhs", "syd", "sbg")
	want := marshal(t, buildGroups(base, ovhAdapter, false))
	for i := range 50 {
		s := base
		s.Types, s.Cells = slices.Clone(base.Types), slices.Clone(base.Cells)
		if i%2 == 1 {
			slices.Reverse(s.Types)
			slices.Reverse(s.Cells)
		}
		s.Types = slices.Concat(s.Types[i%len(s.Types):], s.Types[:i%len(s.Types)])
		s.Cells = slices.Concat(s.Cells[i%len(s.Cells):], s.Cells[:i%len(s.Cells)])
		if got := marshal(t, buildGroups(s, ovhAdapter, false)); got != want {
			t.Fatalf("build %d differs:\n got %s\nwant %s", i, got, want)
		}
	}
}

// A row whose plan is not in the snapshot has no specs: they would read zeros.
func TestStubRowHasNoSpecs(t *testing.T) {
	for _, tc := range []struct {
		name string
		a    provider.Adapter
		code string
	}{{"ovh", ovhAdapter, "24sk102"}, {"hetzner", hetznerAdapter, "cx23"}} {
		t.Run(tc.name, func(t *testing.T) {
			real := provider.Product{Name: "known01", Cores: 4, MemoryGB: 32, DiskGB: 480}
			s := availability.Snapshot{
				Provider: tc.a.ID(),
				Prices:   eur,
				Types:    []provider.Product{real},
				Cells: []availability.Cell{
					{Pair: availability.Pair{Provider: tc.a.ID(), ServerType: "known01", Location: "x"}, Available: true},
					{Pair: availability.Pair{Provider: tc.a.ID(), ServerType: tc.code, Location: "y"}},
				},
			}
			var stub, known *RowBody
			rows := buildRows(s, tc.a, false)
			for i := range rows {
				switch rows[i].ServerTypes[0] {
				case tc.code:
					stub = &rows[i]
				case "known01":
					known = &rows[i]
				}
			}
			if stub == nil || known == nil {
				t.Fatalf("rows = %+v", rows)
			}
			if stub.Specs != "" {
				t.Errorf("stub specs = %q", stub.Specs)
			}
			if want := tc.a.Specs(real, true); known.Specs != want || want == "" {
				t.Errorf("real specs = %q, want %q", known.Specs, want)
			}
		})
	}
}

// A price of zero is no price.
func TestZeroPriceIsNoPrice(t *testing.T) {
	s := availability.Snapshot{
		Provider: provider.OVH,
		Prices:   eur,
		Types: []provider.Product{
			{Name: "24zero01", Description: "ZERO-1", Category: "rise"},
			{Name: "24paid01", Description: "PAID-1", Category: "rise"},
			{Name: "24mix01", Description: "MIX-1", Category: "rise"},
		},
		Cells: []availability.Cell{
			ovhCell("24zero01", "gra", true, "0.00"),
			ovhCell("24paid01", "gra", true, "30.00"),
			ovhCell("24mix01", "gra", true, "0"),
			ovhCell("24mix01", "rbx", true, "12.00"),
		},
	}
	rows := buildRows(s, ovhAdapter, false)
	var names, prices []string
	for _, r := range rows {
		names = append(names, r.Name)
		prices = append(prices, r.Price)
	}
	if !slices.Equal(names, []string{"MIX-1", "PAID-1", "ZERO-1"}) || !slices.Equal(prices, []string{"€12.00", "€30.00", ""}) {
		t.Errorf("rows %v prices %q", names, prices)
	}
}

// TestGroupSummaryNumber: one server is "1 server", any other count is plural.
func TestGroupSummaryNumber(t *testing.T) {
	one := availability.Snapshot{
		Provider: provider.OVH,
		Prices:   eur,
		Types:    []provider.Product{ks2("24sk202-sgp")},
		Cells:    []availability.Cell{ovhCell("24sk202-sgp", "sgp", true, "67.64")},
	}
	if got := buildGroups(one, ovhAdapter, false)[0].Summary; got != "1 server · 1 orderable" {
		t.Errorf("one row: summary %q", got)
	}
	// Kimsufi has KS-1 and KS-2, one of them orderable.
	groups := buildGroups(rangedSnapshot(), ovhAdapter, false)
	if got := groups[0].Summary; got != "2 servers · 1 orderable" {
		t.Errorf("two rows: summary %q", got)
	}
}
