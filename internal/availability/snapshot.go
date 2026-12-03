package availability

import (
	"sort"
	"time"

	"github.com/developer-friendly/serversnag/internal/provider"
)

// Snapshot is a consistent copy of everything the API and dispatcher read
// about one provider.
type Snapshot struct {
	Provider  provider.ID
	CheckedAt time.Time
	Types     []provider.Product
	Locations []provider.Location
	Cells     []Cell
}

// Snapshot copies the current state of one provider, cells sorted by type
// then location. A provider that is not enabled has an empty one.
func (t *Tracker) Snapshot(id provider.ID) Snapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := Snapshot{Provider: id, Cells: []Cell{}}
	if b, ok := t.boards[id]; ok {
		s.CheckedAt = b.checkedAt
		s.Types = append([]provider.Product(nil), b.products...)
		s.Locations = append([]provider.Location(nil), b.locations...)
	}
	for p, c := range t.cells {
		if p.Provider == id {
			s.Cells = append(s.Cells, *c)
		}
	}
	sort.Slice(s.Cells, func(i, j int) bool { return less(s.Cells[i].Pair, s.Cells[j].Pair) })
	return s
}
