package api

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/provider"
)

// otherRange is the trailing group of rows that name no range at all.
const otherRange = "other"

// boardRow is a row with what filing and ordering it take.
type boardRow struct {
	RowBody
	category, arch string          // of its first product
	price          float64         // lowest cell price, when priced
	priced         bool            // a cell has a price
	places         map[string]bool // locations where it has a cell
}

// buildRows lists the board's rows, group after group: the servers the
// verdict counts. Never nil.
func buildRows(s availability.Snapshot, a provider.Adapter, stale bool) []RowBody {
	rows := []RowBody{}
	for _, g := range buildGroups(s, a, stale) {
		rows = append(rows, g.Rows...)
	}
	return rows
}

// buildGroups folds the snapshot's products into rows and files the rows
// under the provider's ranges, in drawing order. A row of a range the
// provider does not name trails in a group of its own category ("other" when
// it has none). On a stale board no row is orderable. Never nil: a board
// without cells has no group.
func buildGroups(s availability.Snapshot, a provider.Adapter, stale bool) []GroupBody {
	w := a.Wording()
	rows := foldRows(s, a, w.RowPrices, stale)
	groups := []GroupBody{}
	if len(rows) == 0 {
		return groups
	}
	if len(w.Ranges) == 0 {
		return append(groups, newGroup(s, w, provider.Range{}, rows))
	}
	byRange := map[string][]*boardRow{}
	for _, r := range rows {
		byRange[r.category] = append(byRange[r.category], r)
	}
	for _, rg := range w.Ranges {
		if rs, ok := byRange[rg.ID]; ok {
			groups = append(groups, newGroup(s, w, rg, rs))
			delete(byRange, rg.ID)
		}
	}
	trailing := map[string][]*boardRow{}
	for category, rs := range byRange {
		id := cmp.Or(category, otherRange)
		trailing[id] = append(trailing[id], rs...)
	}
	for _, id := range slices.Sorted(maps.Keys(trailing)) {
		groups = append(groups, newGroup(s, w, provider.Range{ID: id, Name: id}, trailing[id]))
	}
	return groups
}

// foldRows makes one row of every product name among the snapshot's cells,
// its products sorted by plan code. A product missing from the snapshot's
// types is known by its plan code alone. Where two products of one name have
// a cell in one location, each of them is a row of its own, named with its
// plan code.
func foldRows(s availability.Snapshot, a provider.Adapter, prices, stale bool) []*boardRow {
	known := make(map[string]provider.Product, len(s.Types))
	for _, p := range s.Types {
		known[p.Name] = p
	}
	cellsOf := map[string][]availability.Cell{}
	for _, c := range s.Cells {
		cellsOf[c.ServerType] = append(cellsOf[c.ServerType], c)
	}
	byName := map[string][]provider.Product{}
	for _, code := range slices.Sorted(maps.Keys(cellsOf)) {
		p, ok := known[code]
		if !ok {
			p = provider.Product{Name: code}
		}
		name := a.ProductName(p)
		byName[name] = append(byName[name], p)
	}
	var rows []*boardRow
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		products := byName[name]
		if !shareAPlace(products, cellsOf) {
			rows = append(rows, newRow(a, name, products, cellsOf, known, prices, stale))
			continue
		}
		for _, p := range products {
			rows = append(rows, newRow(a, name+" ("+p.Name+")", []provider.Product{p}, cellsOf, known, prices, stale))
		}
	}
	return rows
}

// shareAPlace reports whether two of products have a cell in one location.
func shareAPlace(products []provider.Product, cellsOf map[string][]availability.Cell) bool {
	holder := map[string]string{}
	for _, p := range products {
		for _, c := range cellsOf[p.Name] {
			if h, ok := holder[c.Location]; ok && h != p.Name {
				return true
			}
			holder[c.Location] = p.Name
		}
	}
	return false
}

// newRow is the row of products. Its specs are the first product's, none if
// that is a stub; its
// price, shown when prices is set, the lowest of its cells.
func newRow(a provider.Adapter, name string, products []provider.Product, cellsOf map[string][]availability.Cell, known map[string]provider.Product, prices, stale bool) *boardRow {
	first := products[0]
	specs := ""
	if _, ok := known[first.Name]; ok {
		specs = a.Specs(first, true)
	}
	r := &boardRow{
		RowBody:  RowBody{Name: name, Specs: specs, ServerTypes: make([]string, 0, len(products))},
		category: first.Category, arch: first.Architecture, places: map[string]bool{},
	}
	differ := false
	for _, p := range products {
		r.ServerTypes = append(r.ServerTypes, p.Name)
		for _, c := range cellsOf[p.Name] {
			r.places[c.Location] = true
			r.Orderable = r.Orderable || (c.Available && !stale)
			v, ok := priceOf(c.PriceMonthly)
			if !ok {
				continue
			}
			differ = differ || (r.priced && v != r.price)
			if !r.priced || v < r.price {
				r.price, r.priced = v, true
			}
		}
	}
	if prices && r.priced {
		r.Price = fmt.Sprintf("€%.2f", r.price)
		if differ {
			r.Price = "from " + r.Price
		}
	}
	return r
}

// priceOf reads a cell's monthly price. An empty, unparsable or zero one is none.
func priceOf(s string) (float64, bool) {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0, false
	}
	return v, true
}

// newGroup orders rows and sums them up under rg. Rows of a range go
// cheapest first; a provider without ranges lists them as its board always
// has.
func newGroup(s availability.Snapshot, w provider.Wording, rg provider.Range, rows []*boardRow) GroupBody {
	ranged := len(w.Ranges) > 0
	order := byArchThenName
	if ranged {
		order = byPriceThenName
	}
	slices.SortFunc(rows, order)
	g := GroupBody{ID: rg.ID, Name: rg.Name, Priced: w.RowPrices, Locations: []string{}, Rows: make([]RowBody, 0, len(rows))}
	orderable := 0
	for _, r := range rows {
		g.Rows = append(g.Rows, r.RowBody)
		if r.Orderable {
			orderable++
		}
	}
	for _, l := range s.Locations {
		if slices.ContainsFunc(rows, func(r *boardRow) bool { return r.places[l.Name] }) {
			g.Locations = append(g.Locations, l.Name)
		}
	}
	if ranged {
		noun := w.Noun
		if len(rows) == 1 {
			noun = w.One
		}
		g.Summary = fmt.Sprintf("%d %s · %d orderable", len(rows), noun, orderable)
	}
	return g
}

// byPriceThenName: cheapest first, rows without a price last, then by name
// as plain strings ("KS-10" before "KS-2").
func byPriceThenName(x, y *boardRow) int {
	return cmp.Or(cmp.Compare(unpriced(x), unpriced(y)), cmp.Compare(x.price, y.price), byName(x, y))
}

// byArchThenName: Arm64 first, then by name, as the board has always been.
func byArchThenName(x, y *boardRow) int {
	return cmp.Or(cmp.Compare(archRank(x.arch), archRank(y.arch)), byName(x, y))
}

// byName orders by name, then by first plan code, so that no two rows tie.
func byName(x, y *boardRow) int {
	return cmp.Or(cmp.Compare(x.Name, y.Name), cmp.Compare(x.ServerTypes[0], y.ServerTypes[0]))
}

func unpriced(r *boardRow) int {
	if r.priced {
		return 0
	}
	return 1
}
