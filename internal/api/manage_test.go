package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/token"
)

type fakeAlertSender struct {
	mu    sync.Mutex
	sent  []notify.Alert
	dests []notify.Destination
}

func (f *fakeAlertSender) Send(_ context.Context, d notify.Destination, a notify.Alert) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, a)
	f.dests = append(f.dests, d)
	return nil
}

func (f *subFixture) seed(ch notify.Channel, target string) int64 {
	f.subs.mu.Lock()
	defer f.subs.mu.Unlock()
	return f.subs.add(&memDest{ch: ch, target: target, secret: "seed-secret", status: "active", watches: []models.Watch{{ServerType: "cax21", Location: "fsn1"}}})
}

func (f *subFixture) do(t *testing.T, method, path, bearer string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var rd *strings.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = strings.NewReader(string(b))
	} else {
		rd = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, rd)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

func newManageFixture(t *testing.T) (*subFixture, *fakeAlertSender) {
	t.Helper()
	f := newSubFixture(t)
	snd := &fakeAlertSender{}
	cfg := testConfig()
	cfg.SMTPHost = "smtp.example.com"
	f.h = testServer(t, func(d *Deps) {
		d.Cfg = cfg
		d.Altcha = testAltcha(0)
		d.Subs = f.subs
		d.Mailer = f.mailer
		d.Tok = f.tok
		d.Senders = map[notify.Channel]AlertSender{notify.ChannelEmail: snd, notify.ChannelWebhook: snd}
	})
	return f, snd
}

func TestManageRequiresToken(t *testing.T) {
	f, _ := newManageFixture(t)
	for _, bearer := range []string{"", "garbage"} {
		if rec := f.do(t, http.MethodGet, "/api/v1/subscriptions/me", bearer, nil); rec.Code != http.StatusUnauthorized {
			t.Fatalf("bearer %q: %d", bearer, rec.Code)
		}
	}
}

func TestUnsubscribeTokenCannotManage(t *testing.T) {
	f, _ := newManageFixture(t)
	id := f.seed(notify.ChannelWebhook, "https://example.com/h")
	if rec := f.do(t, http.MethodGet, "/api/v1/subscriptions/me", f.tok.Token(token.PurposeUnsubscribe, id), nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unsubscribe token managed: %d", rec.Code)
	}
}

func TestGetMasksTarget(t *testing.T) {
	f, _ := newManageFixture(t)
	for _, tt := range []struct {
		ch     notify.Channel
		target string
		label  string
	}{
		{notify.ChannelEmail, "you@example.com", "y***@example.com"},
		{notify.ChannelWebhook, "https://hooks.example.com/secret/path", "hooks.example.com"},
		{notify.ChannelTelegram, "12345", "Telegram chat"},
		{notify.ChannelWebPush, `{"endpoint":"https://fcm.googleapis.com/x"}`, "This browser"},
	} {
		id := f.seed(tt.ch, tt.target)
		rec := f.do(t, http.MethodGet, "/api/v1/subscriptions/me", f.tok.Token(token.PurposeManage, id), nil)
		var m ManageResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || rec.Code != 200 {
			t.Fatalf("%d %v", rec.Code, err)
		}
		if m.TargetLabel != tt.label || m.Channel != string(tt.ch) || len(m.Watches) != 1 || strings.Contains(rec.Body.String(), "secret/path") {
			t.Fatalf("%s: %+v", tt.ch, m)
		}
	}
}

func TestPatchReplacesWatches(t *testing.T) {
	f, _ := newManageFixture(t)
	id := f.seed(notify.ChannelWebhook, "https://example.com/h")
	tok := f.tok.Token(token.PurposeManage, id)
	ws := []models.Watch{{ServerType: "cx23", Location: "fsn1"}, {ServerType: "cax21", Location: "*"}}
	rec := f.do(t, http.MethodPatch, "/api/v1/subscriptions/me", tok, PatchRequest{Watches: &ws})
	if rec.Code != 200 || len(f.subs.dests[id].watches) != 2 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	bad := []models.Watch{{ServerType: "nope", Location: "fsn1"}}
	if rec := f.do(t, http.MethodPatch, "/api/v1/subscriptions/me", tok, PatchRequest{Watches: &bad}); rec.Code != 400 {
		t.Fatalf("bad pair %d", rec.Code)
	}
}

func TestPatchPauseResume(t *testing.T) {
	f, _ := newManageFixture(t)
	id := f.seed(notify.ChannelWebhook, "https://example.com/h")
	tok := f.tok.Token(token.PurposeManage, id)
	yes, no := true, false
	if rec := f.do(t, http.MethodPatch, "/api/v1/subscriptions/me", tok, PatchRequest{Paused: &yes}); rec.Code != 200 || f.subs.dests[id].status != "paused" {
		t.Fatalf("pause %d %s", rec.Code, f.subs.dests[id].status)
	}
	if rec := f.do(t, http.MethodPatch, "/api/v1/subscriptions/me", tok, PatchRequest{Paused: &no}); rec.Code != 200 || f.subs.dests[id].status != "active" {
		t.Fatalf("resume %d", rec.Code)
	}
}

func TestDeleteSendsGoodbyeForEmail(t *testing.T) {
	f, _ := newManageFixture(t)
	id := f.seed(notify.ChannelEmail, "you@example.com")
	if rec := f.do(t, http.MethodDelete, "/api/v1/subscriptions/me", f.tok.Token(token.PurposeManage, id), nil); rec.Code != 200 {
		t.Fatalf("%d", rec.Code)
	}
	if f.subs.count() != 0 || len(f.mailer.goodbyes) != 1 || f.mailer.goodbyes[0] != "you@example.com" {
		t.Fatalf("left %d goodbyes %v", f.subs.count(), f.mailer.goodbyes)
	}
}

func TestOneClickUnsubscribe(t *testing.T) {
	f, _ := newManageFixture(t)
	id := f.seed(notify.ChannelEmail, "you@example.com")
	rec := f.do(t, http.MethodPost, "/api/v1/unsubscribe?t="+f.tok.Token(token.PurposeUnsubscribe, id), "", nil)
	if rec.Code != 200 || f.subs.count() != 0 {
		t.Fatalf("%d left %d", rec.Code, f.subs.count())
	}
	if rec := f.do(t, http.MethodPost, "/api/v1/unsubscribe?t="+f.tok.Token(token.PurposeUnsubscribe, id), "", nil); rec.Code != 200 {
		t.Fatalf("repeat unsubscribe must stay 200, got %d", rec.Code)
	}
	if rec := f.do(t, http.MethodPost, "/api/v1/unsubscribe?t="+f.tok.Token(token.PurposeManage, 1), "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("manage token on unsubscribe %d", rec.Code)
	}
}

// Mail clients without RFC 8058 POST open the List-Unsubscribe URL in a
// browser: the GET lands on a page with a confirm button and changes nothing.
func TestUnsubscribeGETRedirectsToConfirmPage(t *testing.T) {
	f, _ := newManageFixture(t)
	id := f.seed(notify.ChannelEmail, "you@example.com")
	tok := f.tok.Token(token.PurposeUnsubscribe, id)
	rec := f.do(t, http.MethodGet, "/api/v1/unsubscribe?t="+tok, "", nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "https://serversnag.com/unsubscribe/#t="+tok {
		t.Fatalf("GET %d to %q", rec.Code, rec.Header().Get("Location"))
	}
	if f.subs.count() != 1 {
		t.Fatal("GET deleted the subscription")
	}
}

// Gmail and Yahoo send one-click POSTs from shared servers: the unforgeable
// token is the guard, not the caller's IP.
func TestUnsubscribeNotRateLimitedPerIP(t *testing.T) {
	f, _ := newManageFixture(t)
	for i := range 40 {
		if rec := f.do(t, http.MethodPost, "/api/v1/unsubscribe?t=bad", "", nil); rec.Code != http.StatusUnauthorized {
			t.Fatalf("POST %d answered %d", i, rec.Code)
		}
	}
}

func TestSendTestAlert(t *testing.T) {
	f, snd := newManageFixture(t)
	id := f.seed(notify.ChannelWebhook, "https://example.com/h")
	rec := f.do(t, http.MethodPost, "/api/v1/subscriptions/me/test", f.tok.Token(token.PurposeManage, id), nil)
	if rec.Code != 200 || len(snd.sent) != 1 {
		t.Fatalf("%d sent %d", rec.Code, len(snd.sent))
	}
	a := snd.sent[0]
	if !strings.HasPrefix(notify.Title(a), "[Test] CAX21 available in fsn1") || a.City != "Falkenstein" || a.ManageURL == "" {
		t.Fatalf("test alert %+v", a)
	}
	// A webhook receiver checks the signature: the test must use the real secret.
	if snd.dests[0].Secret != "seed-secret" {
		t.Fatalf("test alert signed with %q", snd.dests[0].Secret)
	}
}

// A destination the dispatcher disabled can be resumed from the manage link.
func TestResumeDisabled(t *testing.T) {
	f, _ := newManageFixture(t)
	id := f.seed(notify.ChannelNtfy, "https://ntfy.sh/serversnag-abc")
	f.subs.mu.Lock()
	f.subs.dests[id].status = "disabled"
	f.subs.mu.Unlock()
	rec := f.do(t, http.MethodPatch, "/api/v1/subscriptions/me", f.tok.Token(token.PurposeManage, id), PatchRequest{Paused: new(false)})
	var m ManageResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || rec.Code != 200 || m.Status != "active" {
		t.Fatalf("%d %+v %v", rec.Code, m, err)
	}
}
