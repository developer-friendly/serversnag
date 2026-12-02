package availability

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/developer-friendly/serversnag/internal/hcloud"
	"github.com/developer-friendly/serversnag/internal/logger"
)

type step struct {
	types []hcloud.ServerType
	rl    hcloud.RateLimit
	err   error
}

// fakeSource replays steps (the last one repeats) and records call times.
type fakeSource struct {
	mu       sync.Mutex
	steps    []step
	calls    []time.Time
	locCalls []time.Time
}

func (f *fakeSource) ServerTypes(context.Context) ([]hcloud.ServerType, hcloud.RateLimit, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, time.Now())
	i := len(f.calls) - 1
	if i >= len(f.steps) {
		i = len(f.steps) - 1
	}
	s := f.steps[i]
	return s.types, s.rl, s.err
}

func (f *fakeSource) Locations(context.Context) ([]hcloud.Location, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.locCalls = append(f.locCalls, time.Now())
	return []hcloud.Location{{Name: "fsn1", City: "Falkenstein"}}, nil
}

func (f *fakeSource) offsets(start time.Time) []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]time.Duration, len(f.calls))
	for i, c := range f.calls {
		out[i] = c.Sub(start)
	}
	return out
}

var okTypes = types(obs{cax21fsn1: false})

func runPoller(t *testing.T, src *fakeSource, interval, for_ time.Duration, handlers ...Handler) (*Tracker, time.Time) {
	t.Helper()
	tr, _ := newLoaded(t)
	ctx, cancel := context.WithCancel(context.Background())
	start := time.Now()
	p := NewPoller(src, tr, interval, logger.NopPtr(), handlers...)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := p.Run(ctx); err != nil {
			t.Errorf("run: %v", err)
		}
	}()
	time.Sleep(for_)
	cancel()
	<-done
	return tr, start
}

func equalOffsets(t *testing.T, got []time.Duration, want ...time.Duration) {
	t.Helper()
	if len(got) < len(want) {
		t.Fatalf("calls at %v, want prefix %v", got, want)
	}
	for i, w := range want {
		if got[i] != w {
			t.Fatalf("calls at %v, want prefix %v", got, want)
		}
	}
}

func TestPollerInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := &fakeSource{steps: []step{{types: okTypes}}}
		_, start := runPoller(t, src, 2*time.Second, 4500*time.Millisecond)
		got := src.offsets(start)
		if len(got) != 3 {
			t.Fatalf("calls at %v, want 3", got)
		}
		equalOffsets(t, got, 0, 2*time.Second, 4*time.Second)
	})
}

func TestPollerSlowsWhenBudgetLow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := &fakeSource{steps: []step{
			{types: okTypes, rl: hcloud.RateLimit{Limit: 3600, Remaining: 299}},
			{types: okTypes, rl: hcloud.RateLimit{Limit: 3600, Remaining: 300}},
		}}
		_, start := runPoller(t, src, 2*time.Second, 13*time.Second)
		equalOffsets(t, src.offsets(start), 0, 10*time.Second, 12*time.Second)
	})
}

func TestPollerWaitsForReset(t *testing.T) {
	for _, tt := range []struct {
		name  string
		reset time.Duration
		want  time.Duration
	}{{"30s", 30 * time.Second, 30 * time.Second}, {"5m capped", 5 * time.Minute, 60 * time.Second}} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				src := &fakeSource{steps: []step{{err: &hcloud.RateLimitedError{Reset: time.Now().Add(tt.reset)}}, {types: okTypes}}}
				_, start := runPoller(t, src, 2*time.Second, tt.want+time.Second)
				equalOffsets(t, src.offsets(start), 0, tt.want)
			})
		})
	}
}

func TestPollerRateLimitedWithoutReset(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := &fakeSource{steps: []step{{err: &hcloud.RateLimitedError{}}, {types: okTypes}}}
		_, start := runPoller(t, src, 2*time.Second, 6*time.Second)
		equalOffsets(t, src.offsets(start), 0, 5*time.Second)
	})
}

func TestPollerBacksOffOnErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		boom := errors.New("boom")
		src := &fakeSource{steps: []step{{err: boom}, {err: boom}, {err: boom}, {types: okTypes}}}
		_, start := runPoller(t, src, 2*time.Second, 17*time.Second)
		equalOffsets(t, src.offsets(start), 0, 2*time.Second, 6*time.Second, 14*time.Second, 16*time.Second)
	})
}

func TestPollerSkipsEmpty(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		before := testutil.ToFloat64(pollErrors.WithLabelValues("empty"))
		src := &fakeSource{steps: []step{{err: hcloud.ErrEmptyResponse}}}
		tr, _ := runPoller(t, src, 2*time.Second, time.Second)
		if !tr.Snapshot().CheckedAt.IsZero() {
			t.Fatal("empty response must not be applied")
		}
		if got := testutil.ToFloat64(pollErrors.WithLabelValues("empty")) - before; got != 1 {
			t.Fatalf("empty error metric +%v, want +1", got)
		}
	})
}

func TestPollerCallsHandlersOnChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		var got [][]Change
		h := func(_ context.Context, ch []Change) {
			mu.Lock()
			defer mu.Unlock()
			got = append(got, ch)
		}
		src := &fakeSource{steps: []step{
			{types: types(obs{cax21fsn1: false})},
			{types: types(obs{cax21fsn1: true})},
		}}
		runPoller(t, src, 2*time.Second, 5*time.Second, h)
		mu.Lock()
		defer mu.Unlock()
		if len(got) != 1 || len(got[0]) != 1 || !got[0][0].Alert {
			t.Fatalf("handler calls %+v", got)
		}
	})
}

func TestPollerRefreshesLocations(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := &fakeSource{steps: []step{{types: okTypes}}}
		tr, start := runPoller(t, src, time.Minute, 6*time.Hour+30*time.Second)
		src.mu.Lock()
		defer src.mu.Unlock()
		if len(src.locCalls) != 2 || src.locCalls[0] != start || src.locCalls[1].Sub(start) != 6*time.Hour {
			t.Fatalf("location refreshes at %v", src.locCalls)
		}
		if len(tr.Snapshot().Locations) != 1 {
			t.Fatal("locations not stored")
		}
	})
}
