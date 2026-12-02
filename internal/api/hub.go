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
)

const (
	heartbeatEvery = 25 * time.Second
	clientBuffer   = 64
)

var sseClients = promauto.NewGauge(prometheus.GaugeOpts{
	Name: "serversnag_sse_clients",
	Help: "Open live availability streams.",
})

// Hub fans availability changes out to SSE clients.
type Hub struct {
	maxTotal, maxPerIP int
	snap               func() availability.Snapshot
	now                func() time.Time
	log                *logger.Logger

	mu      sync.Mutex
	clients map[*sseClient]struct{}
	perIP   map[string]int
	wg      sync.WaitGroup
}

type sseClient struct {
	key string
	ch  chan []byte
}

// NewHub builds a hub capped at maxTotal streams and maxPerIP per client.
func NewHub(maxTotal, maxPerIP int, snap func() availability.Snapshot, now func() time.Time, log *logger.Logger) *Hub {
	return &Hub{maxTotal: maxTotal, maxPerIP: maxPerIP, snap: snap, now: now, log: log,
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

// Publish sends each change to every stream. It never blocks: a client whose
// buffer is full is disconnected.
func (h *Hub) Publish(_ context.Context, changes []availability.Change) {
	if len(changes) == 0 {
		return
	}
	s := h.snap()
	var msgs [][]byte
	for _, c := range changes {
		cell := CellBodyFor(s, c.Pair)
		cell.Available = c.Available
		if m, err := event("change", cell); err == nil {
			msgs = append(msgs, m)
		} else {
			h.log.Error().Err(err).Msg("encode change event")
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
	send:
		for _, m := range msgs {
			select {
			case c.ch <- m:
			default:
				h.dropLocked(c)
				break send
			}
		}
	}
}

func (h *Hub) register(key string) (*sseClient, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.clients) >= h.maxTotal || h.perIP[key] >= h.maxPerIP {
		return nil, false
	}
	c := &sseClient{key: key, ch: make(chan []byte, clientBuffer)}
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
	c, ok := h.register(RateKey(ClientIP(r)))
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
	snap, err := event("snapshot", AvailabilityBody(h.snap(), h.now()))
	if err != nil || !write(snap) {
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
