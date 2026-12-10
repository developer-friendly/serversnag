package availability

import (
	"sort"
	"time"

	"github.com/developer-friendly/serversnag/internal/provider"
)

// Snapshot is a consistent copy of everything the API and dispatcher read
// about one provider.
type Snapshot struct {
	Provider provider.ID
	// CheckedAt is the start of the last successful poll (zero if none).
	CheckedAt time.Time
	// FreshUntil is when the board stops being current without another
	// successful poll; zero while nothing polls the provider.
	FreshUntil time.Time
	Types      []provider.Product
	Locations  []provider.Location
	// Prices says what the cells' prices mean; zero until the provider said.
	Prices provider.Prices
	Cells  []Cell
}

// Snapshot copies the current state of one provider, cells sorted by type
// then location. A provider that is not enabled has an empty one.
func (t *Tracker) Snapshot(id provider.ID) Snapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := Snapshot{Provider: id, Cells: []Cell{}}
	if b, ok := t.boards[id]; ok {
		s.CheckedAt = b.checkedAt
		if b.freshFor > 0 {
			s.FreshUntil = b.freshFrom.Add(b.freshFor)
		}
		s.Types = append([]provider.Product(nil), b.products...)
		s.Locations = append([]provider.Location(nil), b.locations...)
		s.Prices = b.prices
	}
	for p, c := range t.cells {
		if p.Provider == id {
			s.Cells = append(s.Cells, *c)
		}
	}
	sort.Slice(s.Cells, func(i, j int) bool { return less(s.Cells[i].Pair, s.Cells[j].Pair) })
	return s
}

// Stale reports whether the provider has not answered for too long to vouch
// for this board at now: its availability is unknown.
func (s Snapshot) Stale(now time.Time) bool {
	return !s.FreshUntil.IsZero() && now.After(s.FreshUntil)
}
