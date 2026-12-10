package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/token"
)

type memDest struct {
	id         int64
	ch         notify.Channel
	target     string
	hash       string
	secret     string
	status     string
	verifyHash string
	watches    []models.Watch
}

type memSubs struct {
	mu    sync.Mutex
	next  int64
	dests map[int64]*memDest
	sends map[string]int
}

func newMemSubs() *memSubs { return &memSubs{dests: map[int64]*memDest{}} }

func (m *memSubs) add(d *memDest) int64 {
	m.next++
	d.id = m.next
	m.dests[d.id] = d
	return d.id
}

func (m *memSubs) findActive(ch notify.Channel, hash string) *memDest {
	for _, d := range m.dests {
		if d.ch == ch && d.hash == hash && (d.status == "active" || d.status == "paused") {
			return d
		}
	}
	return nil
}

func union(a, b []models.Watch) []models.Watch {
	seen := map[models.Watch]bool{}
	var out []models.Watch
	for _, w := range append(append([]models.Watch{}, a...), b...) {
		if !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

func (m *memSubs) ReserveEmailSend(_ context.Context, key string, _ time.Time, perAddress, dailyCap int) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sends == nil {
		m.sends = map[string]int{}
	}
	total := 0
	for _, n := range m.sends {
		total += n
	}
	if m.sends[key] >= perAddress || total >= dailyCap {
		return false, nil
	}
	m.sends[key]++
	return true, nil
}

func (m *memSubs) CreatePending(_ context.Context, ch notify.Channel, target, hash, verifyHash string, _ time.Time, ws []models.Watch) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.add(&memDest{ch: ch, target: target, hash: hash, status: "pending", verifyHash: verifyHash, watches: ws}), nil
}

func (m *memSubs) CreateActive(_ context.Context, ch notify.Channel, target, hash, secret string, ws []models.Watch) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.add(&memDest{ch: ch, target: target, hash: hash, secret: secret, status: "active", watches: ws}), nil
}

func (m *memSubs) CountForTarget(_ context.Context, ch notify.Channel, target string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key, n := notify.HostKey(ch, target), 0
	for _, d := range m.dests {
		if d.status != "active" && d.status != "paused" {
			continue
		}
		if key != "" && notify.HostKey(d.ch, d.target) == key || key == "" && d.ch == ch && d.hash == notify.TargetHash(ch, target) {
			n++
		}
	}
	return n, nil
}

func (m *memSubs) ConfirmEmail(_ context.Context, verifyHash string, _ time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.dests {
		if d.status == "pending" && d.verifyHash == verifyHash {
			if ex := m.findActive(d.ch, d.hash); ex != nil {
				ex.watches = union(ex.watches, d.watches)
				delete(m.dests, d.id)
				return ex.id, nil
			}
			d.status, d.verifyHash = "active", ""
			return d.id, nil
		}
	}
	return 0, models.ErrNotFound
}

func (m *memSubs) Get(_ context.Context, id int64) (models.Subscription, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.dests[id]
	if !ok {
		return models.Subscription{}, models.ErrNotFound
	}
	return models.Subscription{ID: d.id, Channel: string(d.ch), Target: d.target, Secret: d.secret, Status: d.status, Watches: d.watches}, nil
}

func (m *memSubs) ReplaceWatches(_ context.Context, id int64, ws []models.Watch) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.dests[id]
	if !ok {
		return models.ErrNotFound
	}
	d.watches = ws
	return nil
}

func (m *memSubs) SetPaused(_ context.Context, id int64, paused bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.dests[id]
	if !ok {
		return models.ErrNotFound
	}
	d.status = "active"
	if paused {
		d.status = "paused"
	}
	return nil
}

func (m *memSubs) Delete(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.dests[id]; !ok {
		return models.ErrNotFound
	}
	delete(m.dests, id)
	return nil
}

func (m *memSubs) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.dests)
}

type fakeTester struct {
	mu   sync.Mutex
	err  error
	sent []notify.Destination
	text []string
}

func (f *fakeTester) SendTest(_ context.Context, d notify.Destination, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, d)
	f.text = append(f.text, text)
	return f.err
}

type fakeMailer struct {
	mu       sync.Mutex
	confirms []string // "to|url"
	reports  []string
	goodbyes []string
}

func (f *fakeMailer) SendConfirm(_ context.Context, to, url, reports string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.confirms = append(f.confirms, to+"|"+url)
	f.reports = append(f.reports, reports)
	return nil
}

func (f *fakeMailer) SendGoodbye(_ context.Context, to string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.goodbyes = append(f.goodbyes, to)
	return nil
}

type subFixture struct {
	h      http.Handler
	subs   *memSubs
	tester *fakeTester
	mailer *fakeMailer
	tok    *token.Deriver
}

func newSubFixture(t *testing.T) *subFixture {
	t.Helper()
	f := &subFixture{subs: newMemSubs(), tester: &fakeTester{}, mailer: &fakeMailer{}, tok: token.NewDeriver("tok-key")}
	cfg := testConfig()
	cfg.SMTPHost = "smtp.example.com"
	cfg.EmailDailyCap = 100
	f.h = testServer(t, func(d *Deps) {
		d.Cfg = cfg
		d.Altcha = testAltcha(10 * time.Minute)
		d.Subs = f.subs
		d.Testers = map[notify.Channel]Tester{notify.ChannelDiscord: f.tester, notify.ChannelSlack: f.tester, notify.ChannelNtfy: f.tester, notify.ChannelWebhook: f.tester}
		d.Mailer = f.mailer
		d.Tok = f.tok
	})
	return f
}

func (f *subFixture) post(t *testing.T, path, ip string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("CF-Connecting-IP", ip)
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

func (f *subFixture) create(t *testing.T, ch, target string, watches ...models.Watch) (*httptest.ResponseRecorder, CreateResponse) {
	t.Helper()
	if watches == nil {
		watches = []models.Watch{{ServerType: "cax21", Location: "fsn1"}}
	}
	rec := f.post(t, "/api/v1/subscriptions", "198.51.100.10", CreateRequest{Channel: ch, Target: target, Watches: watches, Altcha: solvedPayload(t, f.h)})
	var resp CreateResponse
	if rec.Code == http.StatusCreated {
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
	}
	return rec, resp
}

const discordURL = "https://discord.com/api/webhooks/123456/abcDEF_ghi-jklmnopqrstuv"

func TestCreateTelegram(t *testing.T) {
	f := newSubFixture(t)
	rec, r := f.create(t, "telegram", "")
	if rec.Code != http.StatusCreated || r.Status != "pending" || r.Next.Kind != "open_url" || r.ManageURL != "" {
		t.Fatalf("%d %+v", rec.Code, r)
	}
	if !regexp.MustCompile(`^https://t\.me/ServerSnagBot\?start=[A-Za-z0-9_-]{43}$`).MatchString(r.Next.URL) {
		t.Fatalf("deep link %q", r.Next.URL)
	}
}

func TestCreateEmailSendsConfirm(t *testing.T) {
	f := newSubFixture(t)
	rec, r := f.create(t, "email", "  You@Example.com ")
	if rec.Code != http.StatusCreated || r.Status != "pending" || r.Next.Kind != "check_email" {
		t.Fatalf("%d %+v", rec.Code, r)
	}
	if len(f.mailer.confirms) != 1 || !strings.HasPrefix(f.mailer.confirms[0], "you@example.com|https://serversnag.com/confirm/#t=") {
		t.Fatalf("confirm mail %v", f.mailer.confirms)
	}
}

func TestCreateDiscordTestFailsNothingStored(t *testing.T) {
	f := newSubFixture(t)
	f.tester.err = errors.New("404")
	rec, _ := f.create(t, "discord", discordURL)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "test_failed") || f.subs.count() != 0 {
		t.Fatalf("%d %s stored=%d", rec.Code, rec.Body.String(), f.subs.count())
	}
}

func TestCreateWebhookReturnsSecret(t *testing.T) {
	f := newSubFixture(t)
	rec, r := f.create(t, "webhook", "https://example.com/hook")
	if rec.Code != http.StatusCreated || r.Status != "active" || r.Next.Kind != "done" {
		t.Fatalf("%d %+v", rec.Code, r)
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(r.WebhookSecret) || !strings.HasPrefix(r.ManageURL, "https://serversnag.com/manage/#t=") {
		t.Fatalf("secret %q manage %q", r.WebhookSecret, r.ManageURL)
	}
	if len(f.tester.sent) != 1 || f.tester.sent[0].Secret != r.WebhookSecret {
		t.Fatal("test post must be signed with the returned secret")
	}
}

func TestCreateWebPushActive(t *testing.T) {
	f := newSubFixture(t)
	sub := `{"endpoint":"https://fcm.googleapis.com/fcm/send/x","keys":{"p256dh":"BPk","auth":"x9Y"}}`
	rec, r := f.create(t, "webpush", sub)
	if rec.Code != http.StatusCreated || r.Status != "active" || r.ManageURL == "" || len(f.tester.sent) != 0 {
		t.Fatalf("%d %+v tests=%d", rec.Code, r, len(f.tester.sent))
	}
}

func TestCreateRejects(t *testing.T) {
	f := newSubFixture(t)
	tooMany := make([]models.Watch, 0, 51)
	for i := 0; i < 51; i++ {
		tooMany = append(tooMany, models.Watch{ServerType: "cax21", Location: "fsn1"})
	}
	tests := []struct {
		name    string
		req     CreateRequest
		altcha  bool
		code    int
		errCode string
	}{
		{"disabled channel", CreateRequest{Channel: "email", Target: "a@b.co"}, true, 400, ""},
		{"unknown channel", CreateRequest{Channel: "sms", Target: "1"}, true, 400, "channel_disabled"},
		{"unknown pair", CreateRequest{Channel: "ntfy", Target: "https://ntfy.sh/abc", Watches: []models.Watch{{ServerType: "cax99", Location: "fsn1"}}}, true, 400, "unknown_pair"},
		{"no watches", CreateRequest{Channel: "ntfy", Target: "https://ntfy.sh/abc", Watches: []models.Watch{}}, true, 400, "no_watches"},
		{"bad target", CreateRequest{Channel: "webhook", Target: "http://x"}, true, 400, "invalid_target"},
		{"bad altcha", CreateRequest{Channel: "ntfy", Target: "https://ntfy.sh/abc"}, false, 400, "altcha_failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.req.Watches == nil {
				tt.req.Watches = []models.Watch{{ServerType: "cax21", Location: "fsn1"}}
			}
			if tt.altcha {
				tt.req.Altcha = solvedPayload(t, f.h)
			} else {
				tt.req.Altcha = "bm9wZQ=="
			}
			h := f.h
			if tt.name == "disabled channel" {
				h = testServer(t, func(d *Deps) { d.Altcha = testAltcha(time.Minute); d.Subs = f.subs; d.Tok = f.tok })
				tt.errCode = "channel_disabled"
			}
			b, _ := json.Marshal(tt.req)
			req := httptest.NewRequest(http.MethodPost, "/api/v1/subscriptions", strings.NewReader(string(b)))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tt.code || !strings.Contains(rec.Body.String(), `"code":"`+tt.errCode+`"`) {
				t.Fatalf("%d %s", rec.Code, rec.Body.String())
			}
		})
	}
	rec := f.post(t, "/api/v1/subscriptions", "198.51.100.11", CreateRequest{Channel: "ntfy", Target: "https://ntfy.sh/abc", Watches: tooMany, Altcha: solvedPayload(t, f.h)})
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "too_many_watches") {
		t.Fatalf("51 distinct-or-not watches: %d %s", rec.Code, rec.Body.String())
	}
}

// A target that is already subscribed must look exactly like a new one: the
// response must not tell whether anyone holds it, and must not touch the
// existing subscription.
func TestCreateExistingTargetIsIndistinguishable(t *testing.T) {
	f := newSubFixture(t)
	rec1, first := f.create(t, "webhook", "https://example.com/hook")
	rec2, second := f.create(t, "webhook", "https://example.com/hook", models.Watch{ServerType: "cx23", Location: "*"})
	if rec1.Code != 201 || rec2.Code != 201 {
		t.Fatalf("%d %d", rec1.Code, rec2.Code)
	}
	if second.ID == first.ID || second.ManageURL == "" || second.ManageURL == first.ManageURL || second.WebhookSecret == "" || second.WebhookSecret == first.WebhookSecret {
		t.Fatalf("second signup must be its own subscription: %+v vs %+v", second, first)
	}
	keys := func(rec *httptest.ResponseRecorder) []string {
		var m map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		var ks []string
		for k := range m {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		return ks
	}
	if strings.Join(keys(rec1), ",") != strings.Join(keys(rec2), ",") || strings.Contains(rec2.Body.String(), "merged") {
		t.Fatalf("bodies differ in shape: %s vs %s", rec1.Body, rec2.Body)
	}
	if f.subs.count() != 2 || len(f.subs.dests[int64(first.ID)].watches) != 1 {
		t.Fatalf("existing subscription changed: %d destinations", f.subs.count())
	}
}

func TestCreateCapsDestinationsPerHost(t *testing.T) {
	f := newSubFixture(t)
	// A fresh IP per signup keeps the per-IP limiter out of the way.
	signup := func(i int, target string) *httptest.ResponseRecorder {
		return f.post(t, "/api/v1/subscriptions", "198.51.100."+strconv.Itoa(20+i), CreateRequest{
			Channel: "webhook", Target: target, Watches: []models.Watch{{ServerType: "cax21", Location: "fsn1"}}, Altcha: solvedPayload(t, f.h),
		})
	}
	for i := 0; i < maxPerTarget; i++ {
		if rec := signup(i, "https://h"+strconv.Itoa(i)+".evil.example/hook"); rec.Code != 201 {
			t.Fatalf("hook %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	before := len(f.tester.sent)
	rec := signup(maxPerTarget, "https://another.evil.example/hook")
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), `"code":"invalid_target"`) {
		t.Fatalf("over the cap: %d %s", rec.Code, rec.Body)
	}
	if len(f.tester.sent) != before {
		t.Fatal("a rejected target must not be sent a test message")
	}
	if rec := signup(maxPerTarget+1, "https://example.com/hook"); rec.Code != 201 {
		t.Fatalf("another party is unaffected: %d", rec.Code)
	}
}

func TestEmailVerificationLimit(t *testing.T) {
	f := newSubFixture(t)
	for i := 0; i < 3; i++ {
		if rec, _ := f.create(t, "email", "J.Doe+"+string(rune('a'+i))+"@gmail.com"); rec.Code != 201 {
			t.Fatalf("send %d: %d", i+1, rec.Code)
		}
	}
	if rec, _ := f.create(t, "email", "jdoe@gmail.com"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("4th to the same inbox: %d", rec.Code)
	}
}

// The limits live in the store, not in the handler: a restart (a new handler
// over the same database) must not hand out fresh allowances.
func TestEmailLimitSurvivesRestart(t *testing.T) {
	f := newSubFixture(t)
	for i := 0; i < emailsPerAddress; i++ {
		if rec, _ := f.create(t, "email", "you@example.com"); rec.Code != 201 {
			t.Fatalf("send %d: %d", i+1, rec.Code)
		}
	}
	restarted := &subFixture{subs: f.subs, tester: f.tester, mailer: f.mailer, tok: f.tok}
	cfg := testConfig()
	cfg.SMTPHost = "smtp.example.com"
	cfg.EmailDailyCap = 100
	restarted.h = testServer(t, func(d *Deps) {
		d.Cfg = cfg
		d.Altcha = testAltcha(10 * time.Minute)
		d.Subs = f.subs
		d.Mailer = f.mailer
		d.Tok = f.tok
	})
	if rec, _ := restarted.create(t, "email", "you@example.com"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("after a restart: %d", rec.Code)
	}
}

func TestEmailDailyCapIsGlobal(t *testing.T) {
	f := newSubFixture(t)
	f.subs.sends = map[string]int{}
	for i := 0; i < 100; i++ {
		f.subs.sends["someone-"+strconv.Itoa(i)] = 1
	}
	rec, _ := f.create(t, "email", "fresh@example.com")
	if rec.Code != http.StatusTooManyRequests || len(f.mailer.confirms) != 0 {
		t.Fatalf("global cap: %d, mails %d", rec.Code, len(f.mailer.confirms))
	}
}

func TestSignupRateLimitedPerIP(t *testing.T) {
	f := newSubFixture(t)
	var code int
	for i := 0; i < 11; i++ {
		code = f.post(t, "/api/v1/subscriptions", "203.0.113.99", CreateRequest{Channel: "ntfy"}).Code
	}
	if code != http.StatusTooManyRequests {
		t.Fatalf("11th signup from one IP got %d", code)
	}
}

func confirmToken(t *testing.T, f *subFixture) string {
	t.Helper()
	if rec, _ := f.create(t, "email", "you@example.com"); rec.Code != 201 {
		t.Fatal(rec.Body.String())
	}
	url := f.mailer.confirms[len(f.mailer.confirms)-1]
	return url[strings.Index(url, "#t=")+3:]
}

func TestConfirm(t *testing.T) {
	f := newSubFixture(t)
	tok := confirmToken(t, f)
	rec := f.post(t, "/api/v1/subscriptions/confirm", "198.51.100.12", ConfirmRequest{Token: tok})
	var r ConfirmResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil || rec.Code != 200 || !strings.HasPrefix(r.ManageURL, "https://serversnag.com/manage/#t=") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if rec := f.post(t, "/api/v1/subscriptions/confirm", "198.51.100.12", ConfirmRequest{Token: tok}); rec.Code != http.StatusGone {
		t.Fatalf("reused token %d", rec.Code)
	}
}

func TestConfirmGETNotAllowed(t *testing.T) {
	f := newSubFixture(t)
	tok := confirmToken(t, f)
	if rec := get(t, f.h, "/api/v1/subscriptions/confirm?token="+tok); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET confirm %d", rec.Code)
	}
	for _, d := range f.subs.dests {
		if d.status != "pending" {
			t.Fatal("a GET confirmed the subscription")
		}
	}
}
