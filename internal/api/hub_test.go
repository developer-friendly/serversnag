package api

import (
	"bufio"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/provider"
)

// sseRecorder is a concurrency-safe ResponseWriter + Flusher.
type sseRecorder struct {
	mu    sync.Mutex
	h     http.Header
	buf   bytes.Buffer
	code  int
	block chan struct{} // when set, Write waits on it
}

func newRec() *sseRecorder { return &sseRecorder{h: http.Header{}} }

func (s *sseRecorder) Header() http.Header { return s.h }
func (s *sseRecorder) WriteHeader(c int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.code == 0 {
		s.code = c
	}
}
func (s *sseRecorder) Write(p []byte) (int, error) {
	if s.block != nil && bytes.Contains(p, []byte("event: change")) {
		<-s.block
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.code == 0 {
		s.code = 200
	}
	return s.buf.Write(p)
}
func (s *sseRecorder) Flush() {}
func (s *sseRecorder) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}
func (s *sseRecorder) Code() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.code
}

func newHub(total, perIP int) *Hub {
	return NewHub(total, perIP, snapshots, bothAdapters(), func() time.Time { return now }, logger.NopPtr())
}

// connect runs one stream; cancel ends it.
func connect(h *Hub, ip string, rec *sseRecorder) (cancel func(), done chan struct{}) {
	return connectTo(h, ip, "/api/v1/availability/stream", rec)
}

func connectTo(h *Hub, ip, path string, rec *sseRecorder) (cancel func(), done chan struct{}) {
	ctx, c := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, path, nil).WithContext(ctx)
	req.Header.Set("CF-Connecting-IP", ip)
	done = make(chan struct{})
	go func() {
		defer close(done)
		h.ServeHTTP(rec, req)
	}()
	return c, done
}

func TestStreamSnapshotFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHub(10, 10)
		rec := newRec()
		cancel, done := connect(h, "203.0.113.1", rec)
		synctest.Wait()
		if !strings.HasPrefix(rec.String(), "event: snapshot\ndata: {") || rec.h.Get("Content-Type") != "text/event-stream" {
			t.Fatalf("stream %q headers %+v", rec.String(), rec.h)
		}
		cancel()
		<-done
	})
}

func TestStreamSnapshotHasGroups(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHub(10, 10)
		rec := newRec()
		cancel, done := connect(h, "203.0.113.1", rec)
		synctest.Wait()
		first, _, _ := strings.Cut(strings.TrimPrefix(rec.String(), "event: snapshot\ndata: "), "\n")
		var snap AvailabilityResponse
		if err := json.Unmarshal([]byte(first), &snap); err != nil {
			t.Fatalf("snapshot %q: %v", first, err)
		}
		if snap.ProviderName != "Hetzner" || len(snap.Groups) != 1 || len(snap.Groups[0].Rows) != 2 || snap.Groups[0].Rows[0].Name != "CAX21" {
			t.Fatalf("snapshot %+v", snap)
		}
		if !strings.Contains(first, `"groups":[{`) || strings.Contains(first, "BoardBody") {
			t.Fatalf("snapshot %q", first)
		}
		cancel()
		<-done
	})
}

func TestStreamChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHub(10, 10)
		rec := newRec()
		cancel, done := connect(h, "203.0.113.1", rec)
		synctest.Wait()
		h.Publish(context.Background(), []availability.Change{{Pair: pair("cax21", "fsn1"), Available: true}})
		synctest.Wait()
		if !strings.Contains(rec.String(), "event: change\ndata: {\"server_type\":\"cax21\",\"location\":\"fsn1\",\"available\":true") {
			t.Fatalf("stream %q", rec.String())
		}
		cancel()
		<-done
	})
}

func TestStreamHeartbeat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHub(10, 10)
		rec := newRec()
		cancel, done := connect(h, "203.0.113.1", rec)
		time.Sleep(25 * time.Second)
		synctest.Wait()
		if !strings.Contains(rec.String(), ": ping\n\n") {
			t.Fatalf("no heartbeat after 25s: %q", rec.String())
		}
		cancel()
		<-done
	})
}

func TestStreamCap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHub(2, 10)
		var cancels []func()
		var dones []chan struct{}
		for i := range 2 {
			c, d := connect(h, "203.0.113."+string(rune('1'+i)), newRec())
			cancels, dones = append(cancels, c), append(dones, d)
		}
		synctest.Wait()
		third := newRec()
		_, d3 := connect(h, "203.0.113.9", third)
		<-d3
		if third.Code() != http.StatusServiceUnavailable || third.h.Get("Retry-After") != "30" {
			t.Fatalf("third stream %d", third.Code())
		}
		for i := range cancels {
			cancels[i]()
			<-dones[i]
		}
	})
}

func TestStreamPerIPCap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHub(2000, 10)
		var cancels []func()
		var dones []chan struct{}
		for range 10 {
			c, d := connect(h, "2001:db8::1", newRec())
			cancels, dones = append(cancels, c), append(dones, d)
		}
		synctest.Wait()
		eleventh := newRec()
		_, d := connect(h, "2001:db8::2", eleventh) // same /64
		<-d
		if eleventh.Code() != http.StatusServiceUnavailable {
			t.Fatalf("11th stream from one /64 got %d", eleventh.Code())
		}
		for i := range cancels {
			cancels[i]()
			<-dones[i]
		}
	})
}

func TestStreamDisconnectStormNoLeak(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHub(2000, 10)
		for i := range 100 {
			cancel, done := connect(h, "198.51.100."+string(rune('0'+i%10)), newRec())
			synctest.Wait()
			cancel()
			<-done
		}
		if h.Clients() != 0 {
			t.Fatalf("clients %d after storm", h.Clients())
		}
		h.Wait()
	})
}

func TestSlowClientDroppedMidBatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHub(10, 10)
		rec := newRec()
		rec.block = make(chan struct{})
		cancel, done := connect(h, "203.0.113.1", rec)
		synctest.Wait()
		batch := make([]availability.Change, 70)
		for i := range batch {
			batch[i] = availability.Change{Pair: pair("cax21", "fsn1"), Available: i%2 == 0}
		}
		h.Publish(context.Background(), batch) // must not send on the dropped client's closed channel
		synctest.Wait()
		if h.Clients() != 0 {
			t.Fatalf("slow client still registered: %d", h.Clients())
		}
		close(rec.block)
		cancel()
		<-done
	})
}

func TestSlowClientDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHub(10, 10)
		rec := newRec()
		rec.block = make(chan struct{})
		cancel, done := connect(h, "203.0.113.1", rec)
		synctest.Wait()
		for range 70 {
			h.Publish(context.Background(), []availability.Change{{Pair: pair("cax21", "fsn1"), Available: true}})
		}
		synctest.Wait()
		if h.Clients() != 0 {
			t.Fatalf("slow client still registered: %d", h.Clients())
		}
		close(rec.block)
		cancel()
		<-done
	})
}

// TestStreamThroughRouter drives the stream through the full middleware stack
// over a real connection: a wrapper that cannot flush ends the stream right
// after the snapshot, which the direct hub tests cannot see.
func TestStreamThroughRouter(t *testing.T) {
	h := newHub(10, 10)
	srv := httptest.NewServer(testServer(t, func(d *Deps) { d.Hub = h }))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/availability/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "https://serversnag.com")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Error(err)
		}
	}()
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "https://serversnag.com" {
		t.Fatalf("CORS origin %q", got)
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("security headers missing: %q", got)
	}

	lines := bufio.NewScanner(resp.Body)
	lines.Buffer(make([]byte, 64<<10), 1<<20)
	readEvent := func() string {
		t.Helper()
		for lines.Scan() {
			if name, ok := strings.CutPrefix(lines.Text(), "event: "); ok {
				return name
			}
		}
		t.Fatalf("stream ended: %v", lines.Err())
		return ""
	}
	if got := readEvent(); got != "snapshot" {
		t.Fatalf("first event %q", got)
	}
	for deadline := time.Now().Add(2 * time.Second); h.Clients() != 1; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("stream closed after the snapshot: %d clients", h.Clients())
		}
	}
	h.Publish(ctx, []availability.Change{{Pair: pair("cax21", "fsn1"), Available: true}})
	if got := readEvent(); got != "change" {
		t.Fatalf("second event %q", got)
	}
}

// A stream learns that its board went stale, and that it recovered, without
// any change event: the heartbeat re-sends the snapshot when staleness flips.
func TestStreamResendsSnapshotWhenStalenessFlips(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var freshUntil atomic.Int64
		setFresh := func(at time.Time) { freshUntil.Store(at.UnixNano()) }
		setFresh(now.Add(time.Hour))
		snap := func(id provider.ID) availability.Snapshot {
			s := snapshots(id)
			s.FreshUntil = time.Unix(0, freshUntil.Load())
			return s
		}
		h := NewHub(10, 10, snap, bothAdapters(), func() time.Time { return now }, logger.NopPtr())
		rec := newRec()
		cancel, done := connect(h, "203.0.113.1", rec)
		synctest.Wait()
		snapshotsSent := func() []string {
			var out []string
			for _, ev := range strings.Split(rec.String(), "\n\n") {
				if data, ok := strings.CutPrefix(ev, "event: snapshot\ndata: "); ok {
					out = append(out, data)
				}
			}
			return out
		}
		if got := snapshotsSent(); len(got) != 1 || !strings.Contains(got[0], `"stale":false`) {
			t.Fatalf("first snapshot %q", got)
		}

		setFresh(now.Add(-time.Second))
		time.Sleep(25 * time.Second)
		synctest.Wait()
		if got := snapshotsSent(); len(got) != 2 || !strings.Contains(got[1], `"stale":true`) {
			t.Fatalf("after going stale: %q", got)
		}

		pings := strings.Count(rec.String(), ": ping\n\n")
		time.Sleep(25 * time.Second)
		synctest.Wait()
		if got := snapshotsSent(); len(got) != 2 || strings.Count(rec.String(), ": ping\n\n") != pings+1 {
			t.Fatalf("no flip must send a ping, not a snapshot: %q", rec.String())
		}

		setFresh(now.Add(time.Hour))
		time.Sleep(25 * time.Second)
		synctest.Wait()
		if got := snapshotsSent(); len(got) != 3 || !strings.Contains(got[2], `"stale":false`) {
			t.Fatalf("after recovering: %q", got)
		}
		cancel()
		<-done
	})
}

// A change event's state follows the change, not the snapshot's older cell.
func TestChangeEventStateFollowsTheChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		snap := func(provider.ID) availability.Snapshot {
			s := testSnapshot()
			s.Cells[0].Stock = provider.StockLow
			return s
		}
		h := NewHub(10, 10, snap, bothAdapters(), func() time.Time { return now }, logger.NopPtr())
		rec := newRec()
		cancel, done := connect(h, "203.0.113.1", rec)
		synctest.Wait()
		h.Publish(context.Background(), []availability.Change{{Pair: pair("cax21", "fsn1"), Available: false}})
		synctest.Wait()
		out := rec.String()
		i := strings.Index(out, "event: change")
		if i < 0 || !strings.Contains(out[i:], `"available":false`) || !strings.Contains(out[i:], `"state":"sold_out"`) || strings.Contains(out[i:], `"state":"low"`) {
			t.Fatalf("stream %q", out)
		}
		cancel()
		<-done
	})
}
