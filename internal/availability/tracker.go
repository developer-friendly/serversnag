// Package availability turns what providers report into per-pair state and
// the changes that alert subscribers.
package availability

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/provider"
	"github.com/developer-friendly/serversnag/internal/tsid"
)

const (
	// Debounce: a pair back within this long of selling out continues the same
	// orderable window and alerts nobody.
	Debounce = 60 * time.Second
	// MassFlipThreshold: more changed pairs than this in one poll of a provider
	// wait for its next poll to confirm, so one glitched response cannot
	// mass-alert.
	MassFlipThreshold = 10
	// StaleAfter: a pair unseen this long leaves the snapshot without an edge,
	// and an orderable pair whose stock the provider has not stated for this
	// long is taken as sold out.
	StaleAfter = time.Hour
	// minFreshFor is the shortest a provider's board stays current without
	// a successful poll. It is above maxWait, the longest the poller waits on
	// its own, so Hetzner's error backoff (2 s doubling to 60 s) never reads
	// as unknown; two 60 s rate-limit waits in a row legitimately do.
	minFreshFor = 90 * time.Second
)

// freshFor is how long a board polled every interval stays current after its
// provider last answered: three polls, and never less than minFreshFor.
func freshFor(interval time.Duration) time.Duration {
	return max(3*interval, minFreshFor)
}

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

	// unknownSince is when the provider stopped stating the stock (zero while
	// it does). Not stored: a restart starts the hour again.
	unknownSince time.Time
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

// Store persists pair state, change events (the alert outbox) and the
// history of every offer.
type Store interface {
	ListPairStates(ctx context.Context) ([]Cell, error)
	SaveChanges(ctx context.Context, changes []Change, cells []Cell, history []Record) error
	// LoadCatalog returns a provider's last saved catalogue (zero when none).
	LoadCatalog(ctx context.Context, id provider.ID) (Catalog, error)
	SaveCatalog(ctx context.Context, id provider.ID, c Catalog) error
}

// Record is one line of an offer's history: what its provider said about it
// from At until the offer's next line. Every change adds one, not only the
// flips that make an event.
type Record struct {
	Pair
	Available    bool
	Stock        provider.Stock
	LeadTime     string
	PriceMonthly string
	At           time.Time
}

// StockWithdrawn is the stock of the line that closes an offer's history: its
// provider stopped listing it.
const StockWithdrawn provider.Stock = "withdrawn"

// Catalog is what one provider sells and where: kept across restarts so the
// board, the type pages and replayed alerts have it before the first poll
// answers.
type Catalog struct {
	Products  []provider.Product  `json:"products"`
	Locations []provider.Location `json:"locations"`
	// Prices is zero in a catalogue saved before prices had a basis.
	Prices provider.Prices `json:"prices"`
}

// name is a pair without its provider: what the store keys a pair by.
type name struct{ serverType, location string }

// board is what the tracker holds per provider besides its cells.
type board struct {
	products  []provider.Product
	locations []provider.Location
	prices    provider.Prices
	checkedAt time.Time
	pending   map[Pair]bool // a held mass flip: pair -> state awaiting confirmation
	saved     []byte        // the catalogue as last saved, to write only on change
	// The board is current from freshFrom for freshFor; zero freshFor while
	// nothing polls the provider.
	freshFor  time.Duration
	freshFrom time.Time
}

// Tracker holds the current state of every pair of every enabled provider.
// Nothing of one provider is touched by another's poll.
type Tracker struct {
	store Store
	log   *logger.Logger

	mu     sync.Mutex
	boards map[provider.ID]*board
	cells  map[Pair]*Cell
	// owner is the provider whose stored row holds each (type, location).
	// Rows are never deleted, so neither are entries: a pair that left the
	// board still belongs to whoever saved it.
	owner    map[name]provider.ID
	collided map[Pair]bool // refused pairs already reported
}

// NewTracker builds an empty tracker for the enabled providers; call Load
// before Apply.
func NewTracker(store Store, log *logger.Logger, ids ...provider.ID) *Tracker {
	t := &Tracker{store: store, log: log, boards: map[provider.ID]*board{},
		cells: map[Pair]*Cell{}, owner: map[name]provider.ID{}, collided: map[Pair]bool{}}
	for _, id := range ids {
		t.boards[id] = &board{}
	}
	return t
}

// Load restores the last known state. Loaded pairs count as seen at their
// provider's first Apply, so a restart never makes them look stale. Pairs of
// a provider that is not enabled stay in the store, unread.
func (t *Tracker) Load(ctx context.Context) error {
	cells, err := t.store.ListPairStates(ctx)
	if err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for id, b := range t.boards {
		cat, err := t.store.LoadCatalog(ctx, id)
		if err != nil {
			return err
		}
		b.products, b.locations, b.prices = cat.Products, cat.Locations, cat.Prices
		if len(cat.Products) > 0 {
			if b.saved, err = json.Marshal(cat); err != nil {
				return fmt.Errorf("encode catalog: %w", err)
			}
		}
	}
	for i := range cells {
		c := cells[i]
		t.owner[name{c.ServerType, c.Location}] = c.Provider
		if _, enabled := t.boards[c.Provider]; !enabled {
			continue
		}
		c.LastSeenAt = time.Time{}
		t.cells[c.Pair] = &c
	}
	return nil
}

// Apply folds one observation of provider id into the state and returns the
// changes. Changes are persisted before they are returned, so the outbox
// always holds an alert before anyone is told about it.
func (t *Tracker) Apply(ctx context.Context, id provider.ID, obs provider.Observation, now time.Time) []Change {
	t.mu.Lock()
	defer t.mu.Unlock()

	b, ok := t.boards[id]
	if !ok {
		b = &board{}
		t.boards[id] = b
	}
	b.products = obs.Products
	if len(obs.Locations) > 0 {
		b.locations = obs.Locations
	}
	if obs.Prices != (provider.Prices{}) {
		b.prices = obs.Prices
	}
	b.checkedAt = now
	t.saveCatalog(ctx, id, b)
	var history []Record
	for _, r := range obs.Retired {
		p := Pair{id, r.Product, r.Location}
		// A retired pair is named on every poll: only the one that removes it
		// closes its history.
		if _, held := t.cells[p]; held {
			history = append(history, Record{Pair: p, Stock: StockWithdrawn, At: now})
		}
		delete(t.cells, p) // on its way out: off the board, no alerts
	}
	for p, c := range t.cells {
		if p.Provider == id && c.LastSeenAt.IsZero() {
			c.LastSeenAt = now // loaded from the store: seen as of this poll
		}
	}

	dirty := map[Pair]struct{}{}
	candidates := map[Pair]bool{}
	offered := map[Pair]provider.Offer{}
	for _, o := range obs.Offers {
		p := Pair{id, o.Product, o.Location}
		if t.refuse(p) {
			continue
		}
		c, ok := t.cells[p]
		if ok && now.Sub(c.LastSeenAt) > StaleAfter {
			ok = false // stale: a reappearance is a fresh baseline
		}
		if !ok {
			nc := &Cell{Pair: p, Available: o.Available, ChangedAt: now, LastSeenAt: now,
				Stock: o.Stock, LeadTime: o.LeadTime, PriceMonthly: o.PriceMonthly}
			if o.Available {
				nc.LastAvailableAt = now
			}
			if o.Stock == provider.StockUnknown {
				nc.unknownSince = now
			}
			t.cells[p] = nc
			t.owner[name{p.ServerType, p.Location}] = id
			dirty[p] = struct{}{}
			continue
		}
		c.LastSeenAt = now
		avail := o.Available
		if o.Stock == provider.StockUnknown {
			// The provider did not say: the pair keeps its state. Orderable
			// and unstated for too long, it is taken as sold out, so that its
			// next real restock is an edge again.
			if c.unknownSince.IsZero() {
				c.unknownSince = now
			}
			avail = c.Available && now.Sub(c.unknownSince) <= StaleAfter
		} else {
			c.unknownSince = time.Time{}
			if c.Available && avail {
				c.LastAvailableAt = now
			}
		}
		if c.Available != avail {
			// Stock, lead time and price follow the flip, once it is confirmed.
			candidates[p], offered[p] = avail, o
			continue
		}
		if describe(c, o) {
			dirty[p] = struct{}{}
		}
	}
	for p, c := range t.cells {
		if p.Provider == id && now.Sub(c.LastSeenAt) > StaleAfter {
			history = append(history, Record{Pair: p, Stock: StockWithdrawn, At: now})
			delete(t.cells, p)
		}
	}

	var changes []Change
	for p, avail := range t.confirm(b, candidates) {
		c := t.cells[p]
		changes = append(changes, t.flip(c, avail, offered[p].Stock != provider.StockUnknown, now))
		describe(c, offered[p])
		dirty[p] = struct{}{}
	}
	sort.Slice(changes, func(i, j int) bool { return less(changes[i].Pair, changes[j].Pair) })

	if len(dirty) > 0 || len(history) > 0 {
		touched := make([]Cell, 0, len(dirty))
		for p := range dirty {
			c := t.cells[p]
			touched = append(touched, *c)
			history = append(history, Record{Pair: p, Available: c.Available, Stock: c.Stock, LeadTime: c.LeadTime, PriceMonthly: c.PriceMonthly, At: now})
		}
		if err := t.store.SaveChanges(ctx, changes, touched, history); err != nil {
			t.log.Error().Err(err).Str("provider", string(id)).Int("changes", len(changes)).Msg("persist availability changes")
		}
	}
	return changes
}

// vouch records that provider id, polled every interval, was current at at:
// when its poller starts, and each time a successful poll lands.
func (t *Tracker) vouch(id provider.ID, interval time.Duration, at time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	b, ok := t.boards[id]
	if !ok {
		b = &board{}
		t.boards[id] = b
	}
	b.freshFor, b.freshFrom = freshFor(interval), at
}

// refuse reports whether p's (type, location) belongs to another provider.
// The store keys a pair by those two alone, so two providers cannot both
// hold one: the provider whose row is stored keeps it.
func (t *Tracker) refuse(p Pair) bool {
	owner, held := t.owner[name{p.ServerType, p.Location}]
	if !held || owner == p.Provider {
		return false
	}
	if !t.collided[p] {
		t.collided[p] = true
		collisions.WithLabelValues(string(p.Provider)).Inc()
		t.log.Error().Str("provider", string(p.Provider)).Str("owner", string(owner)).
			Str("server_type", p.ServerType).Str("location", p.Location).
			Msg("pair name already belongs to another provider; skipped")
	}
	return true
}

// describe copies what the provider said besides "orderable" onto the cell
// and reports whether anything changed.
func describe(c *Cell, o provider.Offer) bool {
	if c.Stock == o.Stock && c.LeadTime == o.LeadTime && c.PriceMonthly == o.PriceMonthly {
		return false
	}
	c.Stock, c.LeadTime, c.PriceMonthly = o.Stock, o.LeadTime, o.PriceMonthly
	return true
}

// saveCatalog persists a provider's products, locations and prices when they changed
// since the last save. Called with t.mu held.
func (t *Tracker) saveCatalog(ctx context.Context, id provider.ID, b *board) {
	cat := Catalog{Products: b.products, Locations: b.locations, Prices: b.prices}
	body, err := json.Marshal(cat)
	if err != nil {
		t.log.Error().Err(err).Msg("encode catalog")
		return
	}
	if bytes.Equal(body, b.saved) {
		return
	}
	if err := t.store.SaveCatalog(ctx, id, cat); err != nil {
		t.log.Error().Err(err).Str("provider", string(id)).Msg("persist catalog")
		return
	}
	b.saved = body
}

// confirm applies the mass-flip rule to one provider: candidates that confirm
// its held batch pass; a new batch larger than the threshold is held for one
// poll.
func (t *Tracker) confirm(b *board, candidates map[Pair]bool) map[Pair]bool {
	pass := map[Pair]bool{}
	fresh := map[Pair]bool{}
	for p, avail := range candidates {
		if held, ok := b.pending[p]; ok && held == avail {
			pass[p] = avail
		} else {
			fresh[p] = avail
		}
	}
	b.pending = nil
	if len(fresh) > MassFlipThreshold {
		b.pending = fresh
		t.log.Warn().Int("pairs", len(fresh)).Msg("mass flip held for confirmation")
		return pass
	}
	for p, avail := range fresh {
		pass[p] = avail
	}
	return pass
}

// flip changes a cell's state. stated is false when the pair falls because
// the provider stopped stating its stock: nobody saw it orderable just now.
func (t *Tracker) flip(c *Cell, avail, stated bool, now time.Time) Change {
	alert := false
	switch {
	case avail:
		alert = c.LastFellAt.IsZero() || now.Sub(c.LastFellAt) >= Debounce
		c.LastAvailableAt = now
	case stated:
		c.LastFellAt = now
		c.LastAvailableAt = now
	default:
		c.LastFellAt = now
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

func less(a, b Pair) bool {
	if a.ServerType != b.ServerType {
		return a.ServerType < b.ServerType
	}
	return a.Location < b.Location
}
