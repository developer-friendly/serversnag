package dispatch

import (
	"sync"
	"time"

	"github.com/developer-friendly/serversnag/internal/availability"
)

type capKey struct {
	dest int64
	pair availability.Pair
}

// capper allows at most limit alerts per destination per pair in a rolling
// hour. ponytail: in memory, so it resets on restart; persist if that matters.
type capper struct {
	mu    sync.Mutex
	limit int
	hits  map[capKey][]time.Time
}

func newCapper(limit int) *capper { return &capper{limit: limit, hits: map[capKey][]time.Time{}} }

// allow records a hit at now and reports whether it fits under the cap.
func (c *capper) allow(k capKey, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	kept := c.hits[k][:0]
	for _, t := range c.hits[k] {
		if now.Sub(t) < time.Hour {
			kept = append(kept, t)
		}
	}
	if len(kept) >= c.limit {
		c.hits[k] = kept
		return false
	}
	c.hits[k] = append(kept, now)
	return true
}
