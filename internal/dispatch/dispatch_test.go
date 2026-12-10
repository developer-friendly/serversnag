package dispatch

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/provider"
	"github.com/developer-friendly/serversnag/internal/provider/hetzner"
	"github.com/developer-friendly/serversnag/internal/provider/ovh"
	"github.com/developer-friendly/serversnag/internal/token"
)

type watch struct {
	dest     notify.Destination
	typ, loc string
}

type fakeStore struct {
	mu         sync.Mutex
	watches    []watch
	deliveries []models.Delivery
	failures   map[int64]int
	resets     map[int64]int
	disabled   map[int64]int
	dispatched map[int64]int
	replay     []availability.Change
}

func newStore(ws ...watch) *fakeStore {
	return &fakeStore{watches: ws, failures: map[int64]int{}, resets: map[int64]int{}, disabled: map[int64]int{}, dispatched: map[int64]int{}}
}

func (f *fakeStore) MatchDestinations(_ context.Context, _ provider.ID, typ, loc string) ([]notify.Destination, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []notify.Destination
	seen := map[int64]bool{}
	for _, w := range f.watches {
		if w.typ == typ && (w.loc == loc || w.loc == "*") && !seen[w.dest.ID] {
			seen[w.dest.ID] = true
			out = append(out, w.dest)
		}
	}
	return out, nil
}
func (f *fakeStore) RecordDeliveries(_ context.Context, ds []models.Delivery) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deliveries = append(f.deliveries, ds...)
	return nil
}
func (f *fakeStore) RecordFailure(_ context.Context, id int64, _ string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failures[id]++
	return f.failures[id], nil
}
func (f *fakeStore) ResetFailures(_ context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resets[id]++
	return nil
}
func (f *fakeStore) Disable(_ context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disabled[id]++
	return nil
}
func (f *fakeStore) MarkEventDispatched(_ context.Context, id int64, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dispatched[id]++
	return nil
}
func (f *fakeStore) ListUndispatchedAlertEvents(context.Context, time.Time) ([]availability.Change, error) {
	return f.replay, nil
}
func (f *fakeStore) statuses(id int64) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, d := range f.deliveries {
		if d.DestinationID == id {
			out = append(out, d.Status)
		}
	}
	return out
}

// fakeSender records sends; fn decides the result per call.
type fakeSender struct {
	mu    sync.Mutex
	sent  []notify.Alert
	dests []notify.Destination
	at    []time.Time
	fn    func(d notify.Destination, n int) error
}

func (s *fakeSender) Send(_ context.Context, d notify.Destination, a notify.Alert) error {
	s.mu.Lock()
	n := len(s.sent)
	s.sent = append(s.sent, a)
	s.dests = append(s.dests, d)
	s.at = append(s.at, time.Now())
	fn := s.fn
	s.mu.Unlock()
	if fn != nil {
		return fn(d, n)
	}
	return nil
}
func (s *fakeSender) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.sent)
}

// adapters is what the dispatcher under test has enabled: Hetzner alone.
var adapters = map[provider.ID]provider.Adapter{provider.Hetzner: hetzner.New(nil, logger.NopPtr())}

func snap(provider.ID) availability.Snapshot {
	return availability.Snapshot{
		Prices:    provider.Prices{Currency: "EUR"},
		Types:     []provider.Product{{Name: "cax21", Cores: 4, MemoryGB: 8, DiskGB: 80, Architecture: "arm"}},
		Locations: []provider.Location{{Name: "fsn1", City: "Falkenstein"}, {Name: "nbg1", City: "Nuremberg"}, {Name: "hel1", City: "Helsinki"}},
		Cells:     []availability.Cell{{Pair: availability.Pair{Provider: provider.Hetzner, ServerType: "cax21", Location: "fsn1"}, PriceMonthly: "4.49"}},
	}
}

// settle lets the recorder's flush ticker fire, then waits for quiet.
func settle() {
	time.Sleep(time.Second)
	synctest.Wait()
}

func change(id int64, loc string) availability.Change {
	return availability.Change{EventID: id, Pair: availability.Pair{Provider: provider.Hetzner, ServerType: "cax21", Location: loc}, Available: true, At: time.Now(), Alert: true}
}

func dest(id int64, ch notify.Channel, target string) notify.Destination {
	return notify.Destination{ID: id, Channel: ch, Target: target}
}

func start(t *testing.T, store Store, senders map[notify.Channel]Sender, mutate func(*Config)) *Dispatcher {
	t.Helper()
	cfg := DefaultConfig("https://serversnag.com", "https://api.serversnag.com")
	if mutate != nil {
		mutate(&cfg)
	}
	d := New(store, senders, snap, adapters, token.NewDeriver("k"), cfg, logger.NopPtr())
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	d.Start(ctx, &wg)
	t.Cleanup(func() {
		cancel()
		wg.Wait()
	})
	return d
}

func TestHandleOnlyAlertChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &fakeSender{}
		d := start(t, newStore(watch{dest(1, notify.ChannelWebhook, "https://a.example/h"), "cax21", "fsn1"}), map[notify.Channel]Sender{notify.ChannelWebhook: s}, nil)
		c := change(1, "fsn1")
		c.Alert = false
		d.Handle(context.Background(), []availability.Change{c})
		synctest.Wait()
		if s.count() != 0 {
			t.Fatal("non-alert change was sent")
		}
	})
}

func TestCapSixPerHour(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &fakeSender{}
		st := newStore(watch{dest(1, notify.ChannelWebhook, "https://a.example/h"), "cax21", "*"})
		d := start(t, st, map[notify.Channel]Sender{notify.ChannelWebhook: s}, nil)
		for i := int64(1); i <= 7; i++ {
			d.Handle(context.Background(), []availability.Change{change(i, "fsn1")})
			synctest.Wait()
			time.Sleep(time.Minute)
		}
		d.Handle(context.Background(), []availability.Change{change(99, "nbg1")})
		settle()
		if s.count() != 7 {
			t.Fatalf("sent %d, want 6 for fsn1 + 1 for nbg1", s.count())
		}
		capped := 0
		for _, st := range st.statuses(1) {
			if st == "capped" {
				capped++
			}
		}
		if capped != 1 {
			t.Fatalf("capped deliveries %d, want 1", capped)
		}
	})
}

func TestRetryOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &fakeSender{fn: func(_ notify.Destination, n int) error {
			if n == 0 {
				return &notify.RetryableError{After: time.Second}
			}
			return nil
		}}
		st := newStore(watch{dest(1, notify.ChannelWebhook, "https://a.example/h"), "cax21", "fsn1"})
		d := start(t, st, map[notify.Channel]Sender{notify.ChannelWebhook: s}, nil)
		d.Handle(context.Background(), []availability.Change{change(1, "fsn1")})
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if s.count() != 2 || strings.Join(st.statuses(1), ",") != "sent" {
			t.Fatalf("sends %d statuses %v", s.count(), st.statuses(1))
		}
	})
	synctest.Test(t, func(t *testing.T) {
		s := &fakeSender{fn: func(notify.Destination, int) error { return &notify.RetryableError{After: 11 * time.Second} }}
		st := newStore(watch{dest(1, notify.ChannelWebhook, "https://a.example/h"), "cax21", "fsn1"})
		d := start(t, st, map[notify.Channel]Sender{notify.ChannelWebhook: s}, nil)
		d.Handle(context.Background(), []availability.Change{change(1, "fsn1")})
		time.Sleep(20 * time.Second)
		synctest.Wait()
		if s.count() != 1 || strings.Join(st.statuses(1), ",") != "failed" {
			t.Fatalf("sends %d statuses %v", s.count(), st.statuses(1))
		}
	})
}

func TestPermanentDisables(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &fakeSender{fn: func(notify.Destination, int) error { return notify.ErrPermanent }}
		st := newStore(watch{dest(1, notify.ChannelWebhook, "https://a.example/h"), "cax21", "fsn1"})
		d := start(t, st, map[notify.Channel]Sender{notify.ChannelWebhook: s}, nil)
		d.Handle(context.Background(), []availability.Change{change(1, "fsn1")})
		settle()
		if st.disabled[1] != 1 || strings.Join(st.statuses(1), ",") != "gone" {
			t.Fatalf("disabled %d statuses %v", st.disabled[1], st.statuses(1))
		}
	})
}

func TestThreeFailuresDisable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fail := true
		var mu sync.Mutex
		s := &fakeSender{fn: func(notify.Destination, int) error {
			mu.Lock()
			defer mu.Unlock()
			if fail {
				return errors.New("400")
			}
			return nil
		}}
		st := newStore(watch{dest(1, notify.ChannelWebhook, "https://a.example/h"), "cax21", "fsn1"})
		d := start(t, st, map[notify.Channel]Sender{notify.ChannelWebhook: s}, nil)
		for i := int64(1); i <= 2; i++ {
			d.Handle(context.Background(), []availability.Change{change(i, "fsn1")})
			synctest.Wait()
		}
		if st.disabled[1] != 0 {
			t.Fatal("disabled after 2 failures")
		}
		mu.Lock()
		fail = false
		mu.Unlock()
		d.Handle(context.Background(), []availability.Change{change(3, "fsn1")})
		synctest.Wait()
		if st.resets[1] != 1 {
			t.Fatalf("resets %d, want 1 after success", st.resets[1])
		}
		mu.Lock()
		fail = true
		mu.Unlock()
		st.failures[1] = 2
		d.Handle(context.Background(), []availability.Change{change(4, "fsn1")})
		synctest.Wait()
		if st.disabled[1] != 1 {
			t.Fatalf("disabled %d after the third failure", st.disabled[1])
		}
	})
}

func TestSlowChannelDoesNotDelayOthers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		block := make(chan struct{})
		tg := &fakeSender{fn: func(notify.Destination, int) error { <-block; return nil }}
		dc := &fakeSender{}
		st := newStore(
			watch{dest(1, notify.ChannelTelegram, "1"), "cax21", "fsn1"},
			watch{dest(2, notify.ChannelDiscord, "https://discord.com/api/webhooks/1/x"), "cax21", "fsn1"},
		)
		d := start(t, st, map[notify.Channel]Sender{notify.ChannelTelegram: tg, notify.ChannelDiscord: dc}, nil)
		d.Handle(context.Background(), []availability.Change{change(1, "fsn1")})
		synctest.Wait()
		if dc.count() != 1 {
			t.Fatal("discord waited on a blocked telegram send")
		}
		close(block)
	})
}

func TestRetryDoesNotHoldWorker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		var order []string
		s := &fakeSender{fn: func(d notify.Destination, _ int) error {
			mu.Lock()
			defer mu.Unlock()
			u, _ := url.Parse(d.Target)
			order = append(order, u.Host)
			if u.Host == "a.example" && len(order) == 1 {
				return &notify.RetryableError{After: 10 * time.Second}
			}
			return nil
		}}
		st := newStore(
			watch{dest(1, notify.ChannelWebhook, "https://a.example/h"), "cax21", "fsn1"},
			watch{dest(2, notify.ChannelWebhook, "https://b.example/h"), "cax21", "fsn1"},
		)
		d := start(t, st, map[notify.Channel]Sender{notify.ChannelWebhook: s}, func(c *Config) { c.Concurrency[notify.ChannelWebhook] = 1 })
		d.Handle(context.Background(), []availability.Change{change(1, "fsn1")})
		synctest.Wait()
		mu.Lock()
		got := strings.Join(order, ",")
		mu.Unlock()
		if got != "a.example,b.example" && got != "b.example,a.example" {
			t.Fatalf("order %q: b must be sent while a waits for its retry", got)
		}
		time.Sleep(11 * time.Second)
		synctest.Wait()
		if s.count() != 3 {
			t.Fatalf("sends %d, want 3 (a, b, a retry)", s.count())
		}
	})
}

func TestPerHostCap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		released := false
		defer func() {
			if !released {
				close(release)
			}
		}()
		var mu sync.Mutex
		inflight, peak := 0, 0
		s := &fakeSender{fn: func(d notify.Destination, _ int) error {
			if !strings.Contains(d.Target, "same.example") {
				return nil
			}
			mu.Lock()
			inflight++
			if inflight > peak {
				peak = inflight
			}
			mu.Unlock()
			<-release
			mu.Lock()
			inflight--
			mu.Unlock()
			return nil
		}}
		st := newStore(
			watch{dest(1, notify.ChannelWebhook, "https://same.example/1"), "cax21", "fsn1"},
			watch{dest(2, notify.ChannelWebhook, "https://same.example/2"), "cax21", "fsn1"},
			watch{dest(3, notify.ChannelWebhook, "https://same.example/3"), "cax21", "fsn1"},
			watch{dest(4, notify.ChannelWebhook, "https://other.example/4"), "cax21", "fsn1"},
		)
		d := start(t, st, map[notify.Channel]Sender{notify.ChannelWebhook: s}, nil)
		d.Handle(context.Background(), []availability.Change{change(1, "fsn1")})
		synctest.Wait()
		mu.Lock()
		p := peak
		mu.Unlock()
		if p != 2 {
			t.Fatalf("peak in flight to one host %d, want 2", p)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if got := st.statuses(4); len(got) != 1 || got[0] != "sent" {
			t.Fatalf("other host blocked: %v", got)
		}
		released = true
		close(release)
		synctest.Wait()
		if s.count() != 4 {
			t.Fatalf("sends %d, want 4", s.count())
		}
	})
}

func TestFailureCountedOncePerBatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &fakeSender{fn: func(notify.Destination, int) error { return errors.New("400") }}
		st := newStore(watch{dest(1, notify.ChannelWebhook, "https://a.example/h"), "cax21", "*"})
		d := start(t, st, map[notify.Channel]Sender{notify.ChannelWebhook: s}, nil)
		d.Handle(context.Background(), []availability.Change{change(1, "fsn1"), change(2, "nbg1"), change(3, "hel1")})
		synctest.Wait()
		if s.count() != 3 || st.failures[1] != 1 {
			t.Fatalf("sends %d failures recorded %d, want 3 and 1", s.count(), st.failures[1])
		}
	})
}

func TestConfigErrorNotCounted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		before := testutil.ToFloat64(alertsTotal.WithLabelValues("telegram", "config_error"))
		s := &fakeSender{fn: func(notify.Destination, int) error { return notify.ErrConfig }}
		st := newStore(watch{dest(1, notify.ChannelTelegram, "1"), "cax21", "fsn1"})
		d := start(t, st, map[notify.Channel]Sender{notify.ChannelTelegram: s}, nil)
		d.Handle(context.Background(), []availability.Change{change(1, "fsn1")})
		synctest.Wait()
		if st.failures[1] != 0 || st.disabled[1] != 0 {
			t.Fatalf("config error counted: failures %d disabled %d", st.failures[1], st.disabled[1])
		}
		if got := testutil.ToFloat64(alertsTotal.WithLabelValues("telegram", "config_error")) - before; got != 1 {
			t.Fatalf("config_error metric +%v", got)
		}
	})
}

func TestEventMarkedDispatched(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := newStore(
			watch{dest(1, notify.ChannelWebhook, "https://a.example/h"), "cax21", "fsn1"},
			watch{dest(2, notify.ChannelWebhook, "https://b.example/h"), "cax21", "fsn1"},
		)
		d := start(t, st, map[notify.Channel]Sender{notify.ChannelWebhook: &fakeSender{}}, nil)
		d.Handle(context.Background(), []availability.Change{change(42, "fsn1"), change(43, "nbg1")})
		synctest.Wait()
		if st.dispatched[42] != 1 || st.dispatched[43] != 1 {
			t.Fatalf("dispatched %v: an event with jobs and one with none must both be marked once", st.dispatched)
		}
	})
}

func TestReplayUndispatchedOnStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := newStore(watch{dest(1, notify.ChannelWebhook, "https://a.example/h"), "cax21", "fsn1"})
		c := change(7, "fsn1")
		c.At = time.Now().Add(-90 * time.Second)
		st.replay = []availability.Change{c}
		s := &fakeSender{}
		start(t, st, map[notify.Channel]Sender{notify.ChannelWebhook: s}, nil)
		synctest.Wait()
		if s.count() != 1 || s.sent[0].EventID != 7 {
			t.Fatalf("replayed sends %d", s.count())
		}
	})
}

func TestTelegramRateLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &fakeSender{}
		var ws []watch
		for i := int64(1); i <= 50; i++ {
			ws = append(ws, watch{dest(i, notify.ChannelTelegram, strings.Repeat("1", int(i))), "cax21", "fsn1"})
		}
		begin := time.Now()
		d := start(t, newStore(ws...), map[notify.Channel]Sender{notify.ChannelTelegram: s}, nil)
		d.Handle(context.Background(), []availability.Change{change(1, "fsn1")})
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if s.count() != 50 {
			t.Fatalf("sent %d", s.count())
		}
		if last := s.at[len(s.at)-1].Sub(begin); last < 1900*time.Millisecond {
			t.Fatalf("50 messages finished after %v, want >= 1.9s at 25/s", last)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		s := &fakeSender{}
		st := newStore(watch{dest(1, notify.ChannelTelegram, "77"), "cax21", "*"})
		d := start(t, st, map[notify.Channel]Sender{notify.ChannelTelegram: s}, nil)
		d.Handle(context.Background(), []availability.Change{change(1, "fsn1"), change(2, "nbg1")})
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if s.count() != 2 || s.at[1].Sub(s.at[0]) < time.Second {
			t.Fatalf("one chat: %d sends at %v", s.count(), s.at)
		}
	})
}

func TestQueueFullDrops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		block := make(chan struct{})
		defer close(block)
		s := &fakeSender{fn: func(notify.Destination, int) error { <-block; return nil }}
		ws := []watch{{dest(1, notify.ChannelEmail, "a@b.c"), "cax21", "fsn1"}}
		for i := int64(2); i <= 5; i++ {
			ws = append(ws, watch{dest(i, notify.ChannelEmail, "a@b.c"), "cax21", "nbg1"})
		}
		before := testutil.ToFloat64(alertsTotal.WithLabelValues("email", "dropped"))
		d := start(t, newStore(ws...), map[notify.Channel]Sender{notify.ChannelEmail: s}, func(c *Config) {
			c.Concurrency[notify.ChannelEmail] = 1
			c.QueueSize = 2
		})
		d.Handle(context.Background(), []availability.Change{change(1, "fsn1")})
		synctest.Wait() // the only worker is now stuck sending job 1
		d.Handle(context.Background(), []availability.Change{change(2, "nbg1")})
		synctest.Wait()
		if got := testutil.ToFloat64(alertsTotal.WithLabelValues("email", "dropped")) - before; got != 2 {
			t.Fatalf("dropped +%v, want 2 (1 in flight, 2 queued, 2 over)", got)
		}
	})
}

func TestDrainWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &fakeSender{fn: func(notify.Destination, int) error { time.Sleep(time.Second); return nil }}
		var ws []watch
		for i := int64(1); i <= 10; i++ {
			ws = append(ws, watch{dest(i, notify.ChannelEmail, "a@b.c"), "cax21", "fsn1"})
		}
		d := start(t, newStore(ws...), map[notify.Channel]Sender{notify.ChannelEmail: s}, nil)
		d.Handle(context.Background(), []availability.Change{change(1, "fsn1")})
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := d.Drain(ctx); err != nil {
			t.Fatal(err)
		}
		if s.count() != 10 {
			t.Fatalf("drain returned with %d of 10 sent", s.count())
		}
	})
}

func TestLinksFilled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &fakeSender{}
		d := start(t, newStore(watch{dest(812345678901234567, notify.ChannelWebhook, "https://a.example/h"), "cax21", "fsn1"}), map[notify.Channel]Sender{notify.ChannelWebhook: s}, nil)
		d.Handle(context.Background(), []availability.Change{change(1, "fsn1")})
		synctest.Wait()
		tok := token.NewDeriver("k")
		a := s.sent[0]
		if a.ManageURL != "https://serversnag.com/manage/#t="+tok.Token(token.PurposeManage, 812345678901234567) ||
			a.UnsubscribeURL != "https://api.serversnag.com/api/v1/unsubscribe?t="+tok.Token(token.PurposeUnsubscribe, 812345678901234567) {
			t.Fatalf("links %q %q", a.ManageURL, a.UnsubscribeURL)
		}
		if a.City != "Falkenstein" || a.Specs != "4 vCPU Arm64 · 8 GB RAM · 80 GB disk" || a.Price != "€4.49/mo" || a.Name != "CAX21" {
			t.Fatalf("alert facts %+v", a)
		}
	})
}

func TestMetricsPreinitialized(t *testing.T) {
	New(newStore(), nil, snap, adapters, token.NewDeriver("k"), DefaultConfig("https://s", "https://a"), logger.NopPtr())
	if n := testutil.CollectAndCount(alertsTotal); n < len(notify.Channels)*len(results) {
		t.Fatalf("only %d alert series pre-initialized, want %d", n, len(notify.Channels)*len(results))
	}
}

// A provider throttling our one IP (ntfy.sh, Telegram, Discord) says nothing
// about the destination: it must never count toward auto-disable.
func TestThrottleNotCounted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		before := testutil.ToFloat64(alertsTotal.WithLabelValues("ntfy", "throttled"))
		s := &fakeSender{fn: func(notify.Destination, int) error {
			return &notify.RetryableError{Reason: "status 429", Throttled: true}
		}}
		st := newStore(watch{dest(1, notify.ChannelNtfy, "https://ntfy.sh/t"), "cax21", "*"})
		d := start(t, st, map[notify.Channel]Sender{notify.ChannelNtfy: s}, nil)
		for i := range 4 {
			d.Handle(context.Background(), []availability.Change{change(int64(i+1), "fsn1")})
			synctest.Wait()
			time.Sleep(2 * time.Second)
			synctest.Wait()
		}
		if st.failures[1] != 0 || st.disabled[1] != 0 {
			t.Fatalf("throttling counted: failures %d disabled %d", st.failures[1], st.disabled[1])
		}
		if got := testutil.ToFloat64(alertsTotal.WithLabelValues("ntfy", "throttled")) - before; got != 4 {
			t.Fatalf("throttled metric +%v, want 4", got)
		}
	})
}

// An alert carries where and how to order, from the provider that reported it.
func TestAlertForFillsProviderFields(t *testing.T) {
	c := change(1, "fsn1")
	a := AlertFor(snap(provider.Hetzner), adapters[provider.Hetzner], c)
	want := notify.Alert{
		EventID: 1, ServerType: "cax21", Location: "fsn1", City: "Falkenstein", Name: "CAX21", Specs: "4 vCPU Arm64 · 8 GB RAM · 80 GB disk",
		Price: "€4.49/mo", DetectedAt: c.At,
		Provider: "hetzner", ProviderName: "Hetzner",
		OrderURL:   "https://console.hetzner.com/create/server?type=cax21&location=fsn1",
		OrderLabel: "Create in Hetzner Console",
		Command:    "hcloud server create --type cax21 --location fsn1 --image debian-13 --name snagged",
	}
	if a != want {
		t.Fatalf("alert\n got %+v\nwant %+v", a, want)
	}
}

// After a rollback of PROVIDERS, the outbox may hold events of a provider
// this process no longer has: it cannot say where to order, so it stays quiet
// and leaves them for a process that can.
func TestReplaySkipsProviderWithoutAdapter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := newStore(watch{dest(1, notify.ChannelWebhook, "https://a.example/h"), "cax21", "fsn1"})
		theirs := change(7, "fsn1")
		theirs.Provider = "elsewhere"
		st.replay = []availability.Change{theirs, change(8, "fsn1")}
		s := &fakeSender{}
		start(t, st, map[notify.Channel]Sender{notify.ChannelWebhook: s}, nil)
		settle()
		if s.count() != 1 || s.sent[0].EventID != 8 {
			t.Fatalf("sent %d alerts, want only event 8: %+v", s.count(), s.sent)
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		if st.dispatched[7] != 0 {
			t.Fatal("the skipped event was closed as dispatched")
		}
	})
}

// The lead time a provider states for the pair travels with the alert.
func TestAlertForCarriesLeadTime(t *testing.T) {
	s := snap(provider.Hetzner)
	s.Cells[0].LeadTime = "24H"
	if a := AlertFor(s, adapters[provider.Hetzner], change(1, "fsn1")); a.LeadTime != "24H" {
		t.Fatalf("lead time %q", a.LeadTime)
	}
	if a := AlertFor(snap(provider.Hetzner), adapters[provider.Hetzner], change(1, "fsn1")); a.LeadTime != "" {
		t.Fatalf("lead time %q for a pair that states none", a.LeadTime)
	}
}

// ovhSnap is an OVHcloud board with KS-1 in stock in fra.
func ovhSnap() availability.Snapshot {
	return availability.Snapshot{
		Prices:    provider.Prices{Currency: "EUR"},
		Types:     []provider.Product{{Name: "24sk102", Description: "KS-1", CPUType: "Intel Xeon-D 1520", Cores: 4, MemoryGB: 32, DiskGB: 4000, Architecture: "x86"}},
		Locations: []provider.Location{{Name: "fra", City: "Frankfurt"}},
		Cells:     []availability.Cell{{Pair: availability.Pair{Provider: provider.OVH, ServerType: "24sk102", Location: "fra"}, PriceMonthly: "20.90"}},
	}
}

func ovhChange() availability.Change {
	at := time.Date(2026, 11, 11, 14, 2, 7, 0, time.UTC)
	return availability.Change{EventID: 1, Pair: availability.Pair{Provider: provider.OVH, ServerType: "24sk102", Location: "fra"}, Available: true, At: at, Alert: true}
}

// An OVHcloud alert is named and described the way OVHcloud does.
func TestAlertForOVH(t *testing.T) {
	a := AlertFor(ovhSnap(), ovh.New("", nil, logger.NopPtr()), ovhChange())
	if got := notify.Title(a); got != "KS-1 available in fra" {
		t.Errorf("Title = %q", got)
	}
	if got := notify.SpecsLine(a); got != "4 cores x86 · 32 GB RAM · 4 TB disk · €20.90/mo · seen 14:02:07 UTC" {
		t.Errorf("SpecsLine = %q", got)
	}
}

// A Hetzner alert reads exactly as it did before the text moved to the adapter.
func TestAlertForHetznerUnchanged(t *testing.T) {
	c := change(1, "fsn1")
	c.At = time.Date(2026, 11, 11, 14, 2, 7, 0, time.UTC)
	a := AlertFor(snap(provider.Hetzner), adapters[provider.Hetzner], c)
	if got := notify.Title(a); got != "CAX21 available in fsn1" {
		t.Errorf("Title = %q", got)
	}
	if got := notify.SpecsLine(a); got != "4 vCPU Arm64 · 8 GB RAM · 80 GB disk · €4.49/mo · seen 14:02:07 UTC" {
		t.Errorf("SpecsLine = %q", got)
	}
}

// Until its provider has said what it charges in, an alert names no price:
// a symbol is never guessed. In dollars, it reads in dollars.
func TestAlertForUnknownCurrency(t *testing.T) {
	c := change(1, "fsn1")
	c.At = time.Date(2026, 11, 11, 14, 2, 7, 0, time.UTC)
	s := snap(provider.Hetzner)
	s.Prices = provider.Prices{}
	a := AlertFor(s, adapters[provider.Hetzner], c)
	if got := notify.SpecsLine(a); a.Price != "" || got != "4 vCPU Arm64 · 8 GB RAM · 80 GB disk · seen 14:02:07 UTC" {
		t.Errorf("Price = %q, SpecsLine = %q", a.Price, got)
	}
	s.Prices = provider.Prices{Currency: "USD"}
	if a := AlertFor(s, adapters[provider.Hetzner], c); a.Price != "$4.49/mo" {
		t.Errorf("Price in dollars = %q", a.Price)
	}
}

// A plan with no product in the snapshot is still named, from its code.
func TestAlertForTypeWithoutProduct(t *testing.T) {
	hz := AlertFor(availability.Snapshot{}, adapters[provider.Hetzner], change(1, "fsn1"))
	if hz.Name != "CAX21" {
		t.Errorf("Hetzner Name = %q, want CAX21", hz.Name)
	}
	ov := AlertFor(availability.Snapshot{}, ovh.New("", nil, logger.NopPtr()), ovhChange())
	if ov.Name != "24SK102" {
		t.Errorf("OVH Name = %q, want 24SK102", ov.Name)
	}
}
