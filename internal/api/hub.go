package api

import (
	"bytes"
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/goccy/go-json"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/httperr"
	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/provider"
)

const (
	heartbeatEvery = 25 * time.Second
	clientBuffer   = 64
)

var sseClients = promauto.NewGauge(prometheus.GaugeOpts{
	Name: "serversnag_sse_clients",
	Help: "Open live availability streams.",
})

// Hub fans availability changes out to SSE clients. A stream follows one
// provider.
type Hub struct {
	maxTotal, maxPerIP int
	snap               func(provider.ID) availability.Snapshot
	adapters           map[provider.ID]provider.Adapter
	now                func() time.Time
	log                *logger.Logger

	mu      sync.Mutex
	clients map[*sseClient]struct{}
	perIP   map[string]int
	wg      sync.WaitGroup
}

type sseClient struct {
	key      string
	provider provider.ID
	ch       chan []byte
}

// NewHub builds a hub capped at maxTotal streams and maxPerIP per client.
func NewHub(maxTotal, maxPerIP int, snap func(provider.ID) availability.Snapshot, adapters map[provider.ID]provider.Adapter, now func() time.Time, log *logger.Logger) *Hub {
	return &Hub{maxTotal: maxTotal, maxPerIP: maxPerIP, snap: snap, adapters: adapters, now: now, log: log,
		clients: map[*sseClient]struct{}{}, perIP: map[string]int{}}
}

// Clients is the number of open streams.
func (h *Hub) Clients() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

// Wait blocks until every stream handler has returned.
func (h *Hub) Wait() { h.wg.Wait() }

// Publish sends each change to every stream of its provider. It never
// blocks: a client whose buffer is full is disconnected.
func (h *Hub) Publish(_ context.Context, changes []availability.Change) {
	msgs := map[provider.ID][][]byte{}
	snaps := map[provider.ID]availability.Snapshot{}
	for _, c := range changes {
		a, ok := h.adapters[c.Provider]
		if !ok {
			continue
		}
		s, ok := snaps[c.Provider]
		if !ok {
			s = h.snap(c.Provider)
			snaps[c.Provider] = s
		}
		cell := CellBodyFor(s, a, c.Pair, h.now())
		cell.Available = c.Available
		cell.State = stateFor(c.Available, provider.Stock(cell.Stock), cell.LeadTime, s.Stale(h.now()))
		if m, err := event("change", cell); err == nil {
			msgs[c.Provider] = append(msgs[c.Provider], m)
		} else {
			h.log.Error().Err(err).Msg("encode change event")
		}
	}
	if len(msgs) == 0 {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
	send:
		for _, m := range msgs[c.provider] {
			select {
			case c.ch <- m:
			default:
				h.dropLocked(c)
				break send
			}
		}
	}
}

func (h *Hub) register(key string, id provider.ID) (*sseClient, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.clients) >= h.maxTotal || h.perIP[key] >= h.maxPerIP {
		return nil, false
	}
	c := &sseClient{key: key, provider: id, ch: make(chan []byte, clientBuffer)}
	h.clients[c] = struct{}{}
	h.perIP[key]++
	sseClients.Set(float64(len(h.clients)))
	return c, true
}

func (h *Hub) unregister(c *sseClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.dropLocked(c)
}

// dropLocked removes c once; closing its channel ends its handler.
func (h *Hub) dropLocked(c *sseClient) {
	if _, ok := h.clients[c]; !ok {
		return
	}
	delete(h.clients, c)
	if h.perIP[c.key]--; h.perIP[c.key] <= 0 {
		delete(h.perIP, c.key)
	}
	close(c.ch)
	sseClients.Set(float64(len(h.clients)))
}

// ServeHTTP is GET /api/v1/availability/stream.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.wg.Add(1)
	defer h.wg.Done()
	a, ok := adapterOf(w, r, h.adapters)
	if !ok {
		return
	}
	c, ok := h.register(RateKey(ClientIP(r)), a.ID())
	if !ok {
		httperr.Unavailable(w, "30")
		return
	}
	defer h.unregister(c)

	hdr := w.Header()
	hdr.Set("Content-Type", "text/event-stream")
	hdr.Set("Cache-Control", "no-cache")
	hdr.Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	write := func(p []byte) bool {
		if _, err := w.Write(p); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	// snapshot sends the whole board and remembers whether it was stale.
	stale := false
	snapshot := func() bool {
		body := AvailabilityBody(h.snap(a.ID()), a, h.now())
		ev, err := event("snapshot", body)
		if err != nil {
			h.log.Error().Err(err).Msg("encode stream snapshot")
			return false
		}
		stale = body.Stale
		return write(ev)
	}
	if !snapshot() {
		return
	}
	beat := time.NewTicker(heartbeatEvery)
	defer beat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case m, open := <-c.ch:
			if !open || !write(m) {
				return
			}
		case <-beat.C:
			// Staleness flips without a change event: no poll lands while a
			// provider is silent, and a recovery may change nothing.
			if h.snap(a.ID()).Stale(h.now()) != stale {
				if !snapshot() {
					return
				}
				continue
			}
			if !write([]byte(": ping\n\n")) {
				return
			}
		}
	}
}

func event(name string, v any) ([]byte, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	b.WriteString("event: ")
	b.WriteString(name)
	b.WriteString("\ndata: ")
	b.Write(data)
	b.WriteString("\n\n")
	return b.Bytes(), nil
}
