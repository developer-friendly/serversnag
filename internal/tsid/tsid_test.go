package tsid

import (
	"sync"
	"testing"
	"time"

	gotsid "github.com/rushysloth/go-tsid"
)

func TestNew(t *testing.T) {
	id, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if id == 0 {
		t.Fatal("expected non-zero TSID")
	}
}

func TestNewUnique(t *testing.T) {
	seen := make(map[int64]bool, 1000)
	for i := range 1000 {
		id, err := New()
		if err != nil {
			t.Fatalf("New at %d: %v", i, err)
		}
		if seen[id] {
			t.Fatalf("duplicate TSID at iteration %d: %d", i, id)
		}
		seen[id] = true
	}
}

func TestNewMonotonic(t *testing.T) {
	prev, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for range 100 {
		cur, err := New()
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		if cur <= prev {
			t.Fatalf("TSID not monotonic: %d <= %d", cur, prev)
		}
		prev = cur
	}
}

// TestNew_TimestampTracksWallClock is a regression test for the frozen-clock
// defect in rushysloth/go-tsid v1.0.6 (see liveClock in tsid.go).
//
// The default factory clock is a fixed time.Time snapshot whose UnixMilli()
// never advances, so the 42-bit millisecond component of every ID freezes at
// process start and only the counter increments. This test pins the invariant
// that the TIME embedded in a TSID actually moves with the wall clock: it
// generates two IDs across a real time gap and asserts the second carries a
// strictly later embedded timestamp. With the frozen default clock the two
// embedded timestamps are identical and this test fails — which is exactly the
// guard we want so the bug can never silently return.
func TestNew_TimestampTracksWallClock(t *testing.T) {
	embeddedMillis := func(id int64) int64 {
		return gotsid.FromNumber(id).GetUnixMillis()
	}

	wallBefore := time.Now().UnixMilli()

	first, err := New()
	if err != nil {
		t.Fatalf("New (first): %v", err)
	}

	// Sleep well past a millisecond boundary so a live clock is guaranteed to
	// observe a later millisecond. A frozen clock advances regardless of how
	// long we wait.
	time.Sleep(15 * time.Millisecond)

	second, err := New()
	if err != nil {
		t.Fatalf("New (second): %v", err)
	}

	e1, e2 := embeddedMillis(first), embeddedMillis(second)

	if e2 <= e1 {
		t.Fatalf("TSID embedded timestamp did not advance across a 15ms gap: "+
			"first=%d second=%d (frozen-clock regression: the factory clock is "+
			"not reading the live wall clock)", e1, e2)
	}

	// Sanity: the embedded timestamp must reflect real wall-clock time, not a
	// stale process-start prefix. Generous tolerance keeps this non-flaky while
	// still catching a clock that is frozen at some unrelated instant.
	if e1 < wallBefore-1000 || e1 > time.Now().UnixMilli()+1000 {
		t.Fatalf("TSID embedded timestamp %d is not within 1s of wall clock "+
			"[%d, %d]", e1, wallBefore, time.Now().UnixMilli())
	}
}

// TestLiveClock_Advances guards the clock shim itself: its millisecond reading
// must move forward with real time.
func TestLiveClock_Advances(t *testing.T) {
	before := liveClock{}.UnixMilli()
	time.Sleep(5 * time.Millisecond)
	after := liveClock{}.UnixMilli()
	if after <= before {
		t.Fatalf("liveClock did not advance: before=%d after=%d", before, after)
	}
}

func TestEncodeDecode(t *testing.T) {
	id, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	s := Encode(id)
	if s == "" {
		t.Fatal("expected non-empty encoded string")
	}
	decoded, err := Decode(s)
	if err != nil {
		t.Fatalf("decode %q: %v", s, err)
	}
	if decoded != id {
		t.Fatalf("roundtrip mismatch: got %d, want %d", decoded, id)
	}
}

func TestDecodeInvalid(t *testing.T) {
	cases := []string{
		"",
		"!!invalid!!",
		"short",
		"way-too-long-string-for-tsid",
	}
	for _, tc := range cases {
		_, err := Decode(tc)
		if err == nil {
			t.Fatalf("expected error for input %q", tc)
		}
	}
}

func TestEncodeFormat(t *testing.T) {
	id, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	s := Encode(id)
	// Crockford Base32: 13 chars for int64 TSID
	if len(s) != 13 {
		t.Fatalf("encoded TSID wrong length: %q (%d chars, want 13)", s, len(s))
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'A' || c > 'Z') {
			t.Fatalf("unexpected character in encoded TSID: %c in %q", c, s)
		}
	}
}

func TestEncodeZero(t *testing.T) {
	s := Encode(0)
	if s != "0000000000000" {
		t.Fatalf("Encode(0) = %q, want %q", s, "0000000000000")
	}
}

func TestJSONIDMarshal(t *testing.T) {
	raw, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	id := JSONID(raw)
	data, err := id.MarshalJSON()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	s := string(data)
	if s[0] != '"' || s[len(s)-1] != '"' {
		t.Fatalf("expected JSON string, got %s", s)
	}
	// Verify it's valid Base32 inside
	inner := s[1 : len(s)-1]
	if len(inner) != 13 {
		t.Fatalf("expected 13-char Base32 in JSON, got %q", inner)
	}
}

func TestJSONIDUnmarshalString(t *testing.T) {
	orig, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	encoded := `"` + Encode(orig) + `"`
	var id JSONID
	if err := id.UnmarshalJSON([]byte(encoded)); err != nil {
		t.Fatalf("unmarshal string: %v", err)
	}
	if int64(id) != orig {
		t.Fatalf("roundtrip mismatch: got %d, want %d", id, orig)
	}
}

func TestJSONIDUnmarshalNumber(t *testing.T) {
	var id JSONID
	if err := id.UnmarshalJSON([]byte("12345")); err != nil {
		t.Fatalf("unmarshal number: %v", err)
	}
	if int64(id) != 12345 {
		t.Fatalf("got %d, want 12345", id)
	}
}

// TestFactory_NoCollisionUnderLoad stresses the TSID generator with
// a high-concurrency burst and asserts uniqueness. Regression guard
// for the package factory: if a future change swaps libraries or
// removes the upstream mutex, this fails before duplicates ship to
// production. Also serves as the documented evidence that t.Parallel()
// is safe in api/ tests (the historical no-t.Parallel rule traced
// back to suspected TSID racing).
func TestFactory_NoCollisionUnderLoad(t *testing.T) {
	const goroutines = 200
	const perGoroutine = 500
	total := goroutines * perGoroutine

	ids := make(chan int64, total)
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for range goroutines {
		go func() {
			defer wg.Done()
			for range perGoroutine {
				id, err := New()
				if err != nil {
					t.Errorf("New under load: %v", err)
					return
				}
				ids <- id
			}
		}()
	}
	wg.Wait()
	close(ids)

	seen := make(map[int64]struct{}, total)
	for id := range ids {
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate TSID under load: %d (after %d unique)", id, len(seen))
		}
		seen[id] = struct{}{}
	}
	if len(seen) != total {
		t.Fatalf("expected %d unique IDs, got %d", total, len(seen))
	}
}

func BenchmarkNew(b *testing.B) {
	for range b.N {
		//nolint:errcheck // benchmark: result not needed
		New()
	}
}

func BenchmarkEncode(b *testing.B) {
	id, err := New()
	if err != nil {
		b.Fatalf("New: %v", err)
	}
	for range b.N {
		Encode(id)
	}
}

func BenchmarkDecode(b *testing.B) {
	id, err := New()
	if err != nil {
		b.Fatalf("New: %v", err)
	}
	s := Encode(id)
	for range b.N {
		//nolint:errcheck // benchmark: result not needed
		Decode(s)
	}
}
