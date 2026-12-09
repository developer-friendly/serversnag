package availability

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/provider"
)

type step struct {
	obs   provider.Observation
	err   error
	delay time.Duration // how long the provider takes to answer
}

// fakeSource is an adapter that replays steps (the last one repeats) and
// records call times.
type fakeSource struct {
	id    provider.ID
	mu    sync.Mutex
	steps []step
	calls []time.Time
}

func (f *fakeSource) ID() provider.ID {
	if f.id == "" {
		return provider.Hetzner
	}
	return f.id
}
func (f *fakeSource) Name() string                            { return "Fake" }
func (f *fakeSource) OrderURL(_, _ string) string             { return "" }
func (f *fakeSource) OrderLabel() string                      { return "" }
func (f *fakeSource) Command(_, _ string) string              { return "" }
func (f *fakeSource) Wording() provider.Wording               { return provider.Wording{Noun: "server types"} }
func (f *fakeSource) ProductName(p provider.Product) string   { return strings.ToUpper(p.Name) }
func (f *fakeSource) Specs(p provider.Product, _ bool) string { return p.Name }

func (f *fakeSource) Observe(context.Context) (provider.Observation, error) {
	f.mu.Lock()
	f.calls = append(f.calls, time.Now())
	st := f.steps[min(len(f.calls), len(f.steps))-1]
	f.mu.Unlock()
	time.Sleep(st.delay)
	return st.obs, st.err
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

var okTypes = seen(obs{cax21fsn1: false})

func runPoller(t *testing.T, src *fakeSource, interval, for_ time.Duration, handlers ...Handler) (*Tracker, time.Time) {
	t.Helper()
	tr, _ := newLoadedFor(t, []provider.ID{src.ID()})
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
		src := &fakeSource{steps: []step{{obs: okTypes}}}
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
			{obs: withBudget(okTypes, 299)},
			{obs: withBudget(okTypes, 300)},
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
				src := &fakeSource{steps: []step{{err: &provider.RateLimitedError{Reset: time.Now().Add(tt.reset)}}, {obs: okTypes}}}
				_, start := runPoller(t, src, 2*time.Second, tt.want+time.Second)
				equalOffsets(t, src.offsets(start), 0, tt.want)
			})
		})
	}
}

func TestPollerRateLimitedWithoutReset(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := &fakeSource{steps: []step{{err: &provider.RateLimitedError{}}, {obs: okTypes}}}
		_, start := runPoller(t, src, 2*time.Second, 6*time.Second)
		equalOffsets(t, src.offsets(start), 0, 5*time.Second)
	})
}

func TestPollerBacksOffOnErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		boom := errors.New("boom")
		src := &fakeSource{steps: []step{{err: boom}, {err: boom}, {err: boom}, {obs: okTypes}}}
		_, start := runPoller(t, src, 2*time.Second, 17*time.Second)
		equalOffsets(t, src.offsets(start), 0, 2*time.Second, 6*time.Second, 14*time.Second, 16*time.Second)
	})
}

func TestPollerSkipsEmpty(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		before := testutil.ToFloat64(pollErrors.WithLabelValues("hetzner", "empty"))
		src := &fakeSource{steps: []step{{err: provider.ErrEmpty}}}
		tr, _ := runPoller(t, src, 2*time.Second, time.Second)
		if !tr.Snapshot(provider.Hetzner).CheckedAt.IsZero() {
			t.Fatal("empty response must not be applied")
		}
		if got := testutil.ToFloat64(pollErrors.WithLabelValues("hetzner", "empty")) - before; got != 1 {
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
			{obs: seen(obs{cax21fsn1: false})},
			{obs: seen(obs{cax21fsn1: true})},
		}}
		runPoller(t, src, 2*time.Second, 5*time.Second, h)
		mu.Lock()
		defer mu.Unlock()
		if len(got) != 1 || len(got[0]) != 1 || !got[0][0].Alert {
			t.Fatalf("handler calls %+v", got)
		}
	})
}

func withBudget(o provider.Observation, remaining int) provider.Observation {
	o.Budget = provider.Budget{Limit: 3600, Remaining: remaining}
	return o
}

// A provider polled once a minute must never be asked faster than that,
// whatever went wrong: the waits that suit a 2-second poller would hammer it.
func TestBackoffNeverBeatsInterval(t *testing.T) {
	boom := errors.New("boom")
	tests := []struct {
		name     string
		interval time.Duration
		steps    []step
		runFor   time.Duration
		want     []time.Duration
	}{
		{"errors at 60s", time.Minute, []step{{err: boom}, {err: boom}, {obs: okTypes}}, 181 * time.Second,
			[]time.Duration{0, 60 * time.Second, 120 * time.Second, 180 * time.Second}},
		{"empty at 60s", time.Minute, []step{{err: provider.ErrEmpty}, {obs: okTypes}}, 61 * time.Second,
			[]time.Duration{0, 60 * time.Second}},
		{"rate limited without a reset at 60s", time.Minute, []step{{err: &provider.RateLimitedError{}}, {obs: okTypes}}, 61 * time.Second,
			[]time.Duration{0, 60 * time.Second}},
		{"low budget at 60s", time.Minute, []step{{obs: withBudget(okTypes, 1)}, {obs: okTypes}}, 61 * time.Second,
			[]time.Duration{0, 60 * time.Second}},
		{"errors at 2s back off as before", 2 * time.Second, []step{{err: boom}, {err: boom}, {err: boom}, {obs: okTypes}}, 17 * time.Second,
			[]time.Duration{0, 2 * time.Second, 6 * time.Second, 14 * time.Second, 16 * time.Second}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				src := &fakeSource{steps: tt.steps}
				_, start := runPoller(t, src, tt.interval, tt.runFor)
				got := src.offsets(start)
				if len(got) != len(tt.want) {
					t.Fatalf("calls at %v, want %v", got, tt.want)
				}
				equalOffsets(t, got, tt.want...)
			})
		})
	}
}

// Each poll rewrites the availability gauge of its own provider only.
func TestPollerClearsOnlyItsOwnPairs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tr, _ := newLoadedFor(t, both)
		a := NewPoller(&fakeSource{steps: []step{{obs: seen(obs{cax21fsn1: true})}}}, tr, time.Minute, logger.NopPtr())
		b := NewPoller(&fakeSource{id: other, steps: []step{{obs: offer("plan1", "gra", provider.StockAvailable)}}}, tr, time.Minute, logger.NopPtr())
		streak := 0
		a.pollOnce(context.Background(), time.Now(), &streak)
		b.pollOnce(context.Background(), time.Now(), &streak)
		// WithLabelValues makes a missing series at 0: a 1 proves it survived.
		if got := testutil.ToFloat64(pairAvailable.WithLabelValues("hetzner", "cax21", "fsn1")); got != 1 {
			t.Fatalf("hetzner's pair gauge after the other provider polled: %v, want 1", got)
		}
		if got := testutil.ToFloat64(pairAvailable.WithLabelValues("other", "plan1", "gra")); got != 1 {
			t.Fatalf("the other provider's pair gauge: %v, want 1", got)
		}
		// A pair that left its provider's board leaves the gauge.
		a.adapter = &fakeSource{steps: []step{{obs: provider.Observation{Retired: []provider.Ref{{Product: "cax21", Location: "fsn1"}}}}}}
		a.pollOnce(context.Background(), time.Now(), &streak)
		if n := testutil.CollectAndCount(pairAvailable); n != 1 {
			t.Fatalf("%d pair series after hetzner's only pair was retired, want the other provider's 1", n)
		}
	})
}

// panicky is an adapter with a bug: its first poll panics.
type panicky struct {
	fakeSource
	polls int
}

func (p *panicky) Observe(ctx context.Context) (provider.Observation, error) {
	p.polls++
	if p.polls == 1 {
		panic("a bug in the adapter")
	}
	return p.fakeSource.Observe(ctx)
}

// A bug in one adapter must not take the process, and every other
// provider's alerts, down with it: the poll fails and the next one runs.
func TestPollerSurvivesPanickingAdapter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		before := testutil.ToFloat64(pollErrors.WithLabelValues("hetzner", "panic"))
		src := &panicky{fakeSource: fakeSource{steps: []step{{obs: okTypes}}}}
		tr, _ := newLoaded(t)
		ctx, cancel := context.WithCancel(context.Background())
		p := NewPoller(src, tr, 2*time.Second, logger.NopPtr())
		done := make(chan struct{})
		go func() {
			defer close(done)
			if err := p.Run(ctx); err != nil {
				t.Errorf("run: %v", err)
			}
		}()
		time.Sleep(3 * time.Second)
		cancel()
		<-done
		if src.polls < 2 || tr.Snapshot(provider.Hetzner).CheckedAt.IsZero() {
			t.Fatalf("%d polls, checked at %v: the poll after the panic must run and apply", src.polls, tr.Snapshot(provider.Hetzner).CheckedAt)
		}
		if got := testutil.ToFloat64(pollErrors.WithLabelValues("hetzner", "panic")) - before; got != 1 {
			t.Fatalf("panic error metric +%v, want +1", got)
		}
	})
}

// staleAt runs a poller from now and reports whether its provider's board
// reads stale at each offset from the start.
func staleAt(t *testing.T, src *fakeSource, interval time.Duration, offsets ...time.Duration) ([]bool, *Tracker, time.Time) {
	t.Helper()
	tr, _ := newLoadedFor(t, []provider.ID{src.ID()})
	ctx, cancel := context.WithCancel(context.Background())
	start := time.Now()
	p := NewPoller(src, tr, interval, logger.NopPtr())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := p.Run(ctx); err != nil {
			t.Errorf("run: %v", err)
		}
	}()
	got := make([]bool, len(offsets))
	for i, o := range offsets {
		time.Sleep(time.Until(start.Add(o)))
		synctest.Wait()
		got[i] = tr.Snapshot(src.ID()).Stale(time.Now())
	}
	cancel()
	<-done
	return got, tr, start
}

func TestPollerGoesStaleWhenProviderStopsAnswering(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := &fakeSource{steps: []step{{obs: okTypes}, {err: errors.New("timeout")}}}
		got, tr, start := staleAt(t, src, 2*time.Second, 89*time.Second, 91*time.Second)
		if got[0] || !got[1] {
			t.Fatalf("stale at 89s, 91s = %v, want [false true]", got)
		}
		if at := tr.Snapshot(provider.Hetzner).CheckedAt; !at.Equal(start) {
			t.Fatalf("checked at %v, want the first poll's start %v", at, start)
		}
	})
}

func TestPollerStaleWithoutAnySuccess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := &fakeSource{steps: []step{{err: errors.New("timeout")}}}
		got, tr, _ := staleAt(t, src, 2*time.Second, 89*time.Second, 91*time.Second)
		if got[0] || !got[1] {
			t.Fatalf("stale at 89s, 91s = %v, want [false true]", got)
		}
		if !tr.Snapshot(provider.Hetzner).CheckedAt.IsZero() {
			t.Fatal("a provider that never answered has no check time")
		}
	})
}

// A slow provider that always answers is never unknown: freshness counts
// from when a poll lands, not from when it started.
func TestPollerStaysFreshWhileSlowPollsSucceed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := &fakeSource{steps: []step{{obs: okTypes, delay: 50 * time.Second}}}
		var offsets []time.Duration
		for o := time.Duration(0); o <= 300*time.Second; o += 5 * time.Second {
			offsets = append(offsets, o)
		}
		got, _, _ := staleAt(t, src, 30*time.Second, offsets...)
		for i, stale := range got {
			if stale {
				t.Fatalf("stale at %v although every poll succeeds", offsets[i])
			}
		}
	})
}
