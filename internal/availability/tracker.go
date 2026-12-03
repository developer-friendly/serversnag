// Package availability turns Hetzner server-type responses into per-pair
// state and the changes that alert subscribers.
package availability

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/hcloud"
	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/provider"
	"github.com/developer-friendly/serversnag/internal/tsid"
)

const (
	// Debounce: a pair back within this long of selling out continues the same
	// orderable window and alerts nobody.
	Debounce = 60 * time.Second
	// MassFlipThreshold: more changed pairs than this in one poll wait for the
	// next poll to confirm, so one glitched response cannot mass-alert.
	MassFlipThreshold = 10
	// StaleAfter: a pair unseen this long leaves the snapshot without an edge.
	StaleAfter = time.Hour
)

// Pair is one server type of one provider in one location.
type Pair struct {
	Provider             provider.ID
	ServerType, Location string
}

// Cell is a pair's state. Zero times mean "never".
type Cell struct {
	Pair
	Available       bool
	ChangedAt       time.Time
	LastAvailableAt time.Time
	LastFellAt      time.Time
	LastSeenAt      time.Time
	// As the provider last reported them; empty when it did not.
	Stock        provider.Stock
	LeadTime     string
	PriceMonthly string
}

// Change is a pair flipping state. Alert is true for rising edges that must
// reach subscribers.
type Change struct {
	EventID int64
	Pair
	Available bool
	At        time.Time
	Alert     bool
}

// Store persists pair state and change events (the alert outbox).
type Store interface {
	ListPairStates(ctx context.Context) ([]Cell, error)
	SaveChanges(ctx context.Context, changes []Change, cells []Cell) error
	// LoadCatalog returns the last saved server types and locations (zero when none).
	LoadCatalog(ctx context.Context) (Catalog, error)
	SaveCatalog(ctx context.Context, c Catalog) error
}

// Catalog is what Hetzner sells and where: kept across restarts so the board,
// the type pages and replayed alerts have it before the first poll answers.
type Catalog struct {
	Types     []hcloud.ServerType `json:"types"`
	Locations []hcloud.Location   `json:"locations"`
}

// Tracker holds the current state of every pair.
type Tracker struct {
	store Store
	log   *logger.Logger

	mu        sync.Mutex
	cells     map[Pair]*Cell
	pending   map[Pair]bool // a held mass flip: pair -> state awaiting confirmation
	types     []hcloud.ServerType
	locations []hcloud.Location
	checkedAt time.Time
	catalog   []byte // the catalog as last saved, to write only on change
}

// NewTracker builds an empty tracker; call Load before Apply.
func NewTracker(store Store, log *logger.Logger) *Tracker {
	return &Tracker{store: store, log: log, cells: map[Pair]*Cell{}}
}

// Load restores the last known state. Loaded pairs count as seen at the
// first Apply, so a restart never makes them look stale.
func (t *Tracker) Load(ctx context.Context) error {
	cells, err := t.store.ListPairStates(ctx)
	if err != nil {
		return err
	}
	cat, err := t.store.LoadCatalog(ctx)
	if err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.types, t.locations = cat.Types, cat.Locations
	if len(cat.Types) > 0 {
		if t.catalog, err = json.Marshal(cat); err != nil {
			return fmt.Errorf("encode catalog: %w", err)
		}
	}
	for i := range cells {
		c := cells[i]
		c.LastSeenAt = time.Time{}
		t.cells[c.Pair] = &c
	}
	return nil
}

// Apply folds one Hetzner response into the state and returns the changes.
// Changes are persisted before they are returned, so the outbox always holds
// an alert before anyone is told about it.
func (t *Tracker) Apply(ctx context.Context, types []hcloud.ServerType, now time.Time) []Change {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.types = types
	t.checkedAt = now
	t.saveCatalog(ctx)
	observed, deprecated := observe(types)
	for p := range deprecated {
		delete(t.cells, p) // on its way out: off the board, no alerts
	}
	for _, c := range t.cells {
		if c.LastSeenAt.IsZero() {
			c.LastSeenAt = now // loaded from the store: seen as of this poll
		}
	}

	var touched []Cell
	candidates := map[Pair]bool{}
	for p, avail := range observed {
		c, ok := t.cells[p]
		if ok && now.Sub(c.LastSeenAt) > StaleAfter {
			ok = false // stale: a reappearance is a fresh baseline
		}
		if !ok {
			nc := &Cell{Pair: p, Available: avail, ChangedAt: now, LastSeenAt: now}
			if avail {
				nc.LastAvailableAt = now
			}
			t.cells[p] = nc
			touched = append(touched, *nc)
			continue
		}
		c.LastSeenAt = now
		if c.Available && avail {
			c.LastAvailableAt = now
		}
		if c.Available != avail {
			candidates[p] = avail
		}
	}
	for p, c := range t.cells {
		if now.Sub(c.LastSeenAt) > StaleAfter {
			delete(t.cells, p)
		}
	}

	var changes []Change
	for p, avail := range t.confirm(candidates) {
		changes = append(changes, t.flip(t.cells[p], avail, now))
		touched = append(touched, *t.cells[p])
	}
	sort.Slice(changes, func(i, j int) bool { return less(changes[i].Pair, changes[j].Pair) })

	if len(changes) > 0 || len(touched) > 0 {
		if err := t.store.SaveChanges(ctx, changes, touched); err != nil {
			t.log.Error().Err(err).Int("changes", len(changes)).Msg("persist availability changes")
		}
	}
	return changes
}

// saveCatalog persists the types and locations when they changed since the
// last save. Called with t.mu held.
func (t *Tracker) saveCatalog(ctx context.Context) {
	cat := Catalog{Types: t.types, Locations: t.locations}
	b, err := json.Marshal(cat)
	if err != nil {
		t.log.Error().Err(err).Msg("encode catalog")
		return
	}
	if bytes.Equal(b, t.catalog) {
		return
	}
	if err := t.store.SaveCatalog(ctx, cat); err != nil {
		t.log.Error().Err(err).Msg("persist catalog")
		return
	}
	t.catalog = b
}

// confirm applies the mass-flip rule: candidates that confirm a held batch
// pass; a new batch larger than the threshold is held for one poll.
func (t *Tracker) confirm(candidates map[Pair]bool) map[Pair]bool {
	pass := map[Pair]bool{}
	fresh := map[Pair]bool{}
	for p, avail := range candidates {
		if held, ok := t.pending[p]; ok && held == avail {
			pass[p] = avail
		} else {
			fresh[p] = avail
		}
	}
	t.pending = nil
	if len(fresh) > MassFlipThreshold {
		t.pending = fresh
		t.log.Warn().Int("pairs", len(fresh)).Msg("mass flip held for confirmation")
		return pass
	}
	for p, avail := range fresh {
		pass[p] = avail
	}
	return pass
}

func (t *Tracker) flip(c *Cell, avail bool, now time.Time) Change {
	alert := false
	if avail {
		alert = c.LastFellAt.IsZero() || now.Sub(c.LastFellAt) >= Debounce
		c.LastAvailableAt = now
	} else {
		c.LastFellAt = now
		c.LastAvailableAt = now
	}
	c.Available = avail
	c.ChangedAt = now
	id, err := tsid.New()
	if err != nil {
		t.log.Error().Err(err).Msg("tsid for availability event; using clock")
		id = now.UnixNano()
	}
	return Change{EventID: id, Pair: c.Pair, Available: avail, At: now, Alert: alert}
}

// observe maps each non-deprecated pair to its orderable flag and lists the
// deprecated pairs separately.
func observe(types []hcloud.ServerType) (live map[Pair]bool, deprecated map[Pair]struct{}) {
	live, deprecated = map[Pair]bool{}, map[Pair]struct{}{}
	for _, st := range types {
		for _, l := range st.Locations {
			p := Pair{Provider: provider.Hetzner, ServerType: st.Name, Location: l.Name}
			if st.Deprecation != nil || l.Deprecation != nil {
				deprecated[p] = struct{}{}
				continue
			}
			live[p] = l.Available
		}
	}
	return live, deprecated
}

func less(a, b Pair) bool {
	if a.ServerType != b.ServerType {
		return a.ServerType < b.ServerType
	}
	return a.Location < b.Location
}
