package dispatch

import (
	"context"
	"sync"

	"github.com/developer-friendly/serversnag/internal/notify"
)

// pool is one channel's queue and workers. User-chosen hosts get at most
// perHost concurrent requests; extra jobs wait in the host's own list, not
// in a worker.
type pool struct {
	channel notify.Channel
	queue   chan job
	workers int
	perHost int

	mu    sync.Mutex
	hosts map[string]*hostState
}

type hostState struct {
	inflight int
	waiting  []job
}

func newPool(ch notify.Channel, workers, queueSize, perHost int) *pool {
	return &pool{channel: ch, queue: make(chan job, queueSize), workers: workers, perHost: perHost, hosts: map[string]*hostState{}}
}

// acquire reserves a slot for j's host, or parks j and reports false.
func (p *pool) acquire(j job) bool {
	if p.perHost <= 0 || j.host == "" {
		return true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	hs := p.hosts[j.host]
	if hs == nil {
		hs = &hostState{}
		p.hosts[j.host] = hs
	}
	if hs.inflight >= p.perHost {
		hs.waiting = append(hs.waiting, j)
		return false
	}
	hs.inflight++
	return true
}

// release frees j's host slot and returns the next parked job for that host,
// if any. The parked job takes a slot again when a worker runs it.
func (p *pool) release(j job) (job, bool) {
	if p.perHost <= 0 || j.host == "" {
		return job{}, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	hs := p.hosts[j.host]
	hs.inflight--
	if len(hs.waiting) > 0 {
		next := hs.waiting[0]
		hs.waiting = hs.waiting[1:]
		return next, true
	}
	if hs.inflight == 0 {
		delete(p.hosts, j.host)
	}
	return job{}, false
}

func (p *pool) run(ctx context.Context, d *Dispatcher) {
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-p.queue:
			if !p.acquire(j) {
				continue
			}
			d.process(ctx, p, j)
		}
	}
}
