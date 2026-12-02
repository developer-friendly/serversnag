package api

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	altcha "github.com/altcha-org/altcha-lib-go/v2"
	"github.com/goccy/go-json"
)

type memReplay struct {
	mu   sync.Mutex
	seen map[string]bool
}

func (m *memReplay) MarkUsed(_ context.Context, sig string, _ time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seen == nil {
		m.seen = map[string]bool{}
	}
	if m.seen[sig] {
		return false, nil
	}
	m.seen[sig] = true
	return true, nil
}

func testAltcha(ttl time.Duration) *Altcha {
	return NewAltcha(AltchaConfig{HMACKey: strings.Repeat("k", 32), TTL: ttl, Cost: 1}, &memReplay{})
}

// solvedPayload fetches a challenge from h and solves it like the widget.
func solvedPayload(t *testing.T, h http.Handler) string {
	t.Helper()
	rec := get(t, h, "/api/v1/altcha/challenge")
	if rec.Code != 200 {
		t.Fatalf("challenge %d %s", rec.Code, rec.Body.String())
	}
	var ch altcha.Challenge
	if err := json.Unmarshal(rec.Body.Bytes(), &ch); err != nil {
		t.Fatal(err)
	}
	sol, err := altcha.SolveChallenge(altcha.SolveChallengeOptions{Challenge: ch, DeriveKey: altcha.DeriveKeyPBKDF2(), Timeout: 30 * time.Second})
	if err != nil || sol == nil {
		t.Fatalf("solve: %v", err)
	}
	b, err := json.Marshal(altcha.Payload{Challenge: ch, Solution: *sol})
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func TestAltchaSolveAndVerify(t *testing.T) {
	a := testAltcha(10 * time.Minute)
	h := testServer(t, func(d *Deps) { d.Altcha = a })
	if err := a.Verify(context.Background(), solvedPayload(t, h)); err != nil {
		t.Fatal(err)
	}
}

func TestAltchaReplay(t *testing.T) {
	a := testAltcha(10 * time.Minute)
	h := testServer(t, func(d *Deps) { d.Altcha = a })
	p := solvedPayload(t, h)
	if err := a.Verify(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if err := a.Verify(context.Background(), p); !errors.Is(err, ErrAltchaReplay) {
		t.Fatalf("replay: %v", err)
	}
}

func TestAltchaExpired(t *testing.T) {
	a := testAltcha(-time.Second)
	h := testServer(t, func(d *Deps) { d.Altcha = a })
	if err := a.Verify(context.Background(), solvedPayload(t, h)); !errors.Is(err, ErrAltchaInvalid) {
		t.Fatalf("expired: %v", err)
	}
}

func TestAltchaTampered(t *testing.T) {
	a := testAltcha(10 * time.Minute)
	h := testServer(t, func(d *Deps) { d.Altcha = a })
	raw, _ := base64.StdEncoding.DecodeString(solvedPayload(t, h))
	var p altcha.Payload
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	p.Solution.Counter++
	b, _ := json.Marshal(p)
	if err := a.Verify(context.Background(), base64.StdEncoding.EncodeToString(b)); !errors.Is(err, ErrAltchaInvalid) {
		t.Fatalf("tampered: %v", err)
	}
	for _, junk := range []string{"", "!!!", base64.StdEncoding.EncodeToString([]byte("{}"))} {
		if err := a.Verify(context.Background(), junk); !errors.Is(err, ErrAltchaInvalid) {
			t.Fatalf("junk %q: %v", junk, err)
		}
	}
}

func TestChallengeRateLimited(t *testing.T) {
	h := testServer(t, func(d *Deps) { d.Altcha = testAltcha(time.Minute) })
	code := 0
	for range 61 {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/altcha/challenge", nil)
		req.Header.Set("CF-Connecting-IP", "203.0.113.50")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		code = rec.Code
	}
	if code != http.StatusTooManyRequests {
		t.Fatalf("61st challenge got %d", code)
	}
}
