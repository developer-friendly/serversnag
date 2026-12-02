package availability

import (
	"sort"
	"time"

	"github.com/developer-friendly/serversnag/internal/hcloud"
)

// Snapshot is a consistent copy of everything the API and dispatcher read.
type Snapshot struct {
	CheckedAt time.Time
	Types     []hcloud.ServerType
	Locations []hcloud.Location
	Cells     []Cell
}

// SetLocations stores the location list (city and country names).
func (t *Tracker) SetLocations(locs []hcloud.Location) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.locations = locs
}

// Snapshot copies the current state, cells sorted by type then location.
func (t *Tracker) Snapshot() Snapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := Snapshot{
		CheckedAt: t.checkedAt,
		Types:     append([]hcloud.ServerType(nil), t.types...),
		Locations: append([]hcloud.Location(nil), t.locations...),
		Cells:     make([]Cell, 0, len(t.cells)),
	}
	for _, c := range t.cells {
		s.Cells = append(s.Cells, *c)
	}
	sort.Slice(s.Cells, func(i, j int) bool { return less(s.Cells[i].Pair, s.Cells[j].Pair) })
	return s
}
