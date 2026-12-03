package e2e

// The v1 contract: what the deployed site, self-hosters and alert receivers
// rely on. Each capture below drives the whole app (a fake Hetzner on one
// side, real HTTP on the other) and compares what comes out with a golden
// under testdata/v1.
//
// The goldens record the behaviour of v1.0.0 (internal/testharness/v1contract).

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/app"
	"github.com/developer-friendly/serversnag/internal/config"
	"github.com/developer-friendly/serversnag/internal/hcloud"
	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/storage"
	"github.com/developer-friendly/serversnag/internal/testharness/smtpfake"
	"github.com/developer-friendly/serversnag/internal/testharness/v1contract"
	"github.com/developer-friendly/serversnag/internal/token"
)

// response is what a client sees of one API call.
type response struct {
	Status int               `json:"status"`
	Header map[string]string `json:"header"`
	Body   json.RawMessage   `json:"body"`
}

var clientVisibleHeaders = []string{"Content-Type", "Cache-Control", "Access-Control-Allow-Origin", "Vary"}

func call(t *testing.T, h http.Handler, method, path, origin string) []byte {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	req.Header.Set("Origin", origin)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	out := response{Status: rec.Code, Header: map[string]string{}, Body: json.RawMessage(v1contract.Normalize(rec.Body.String()))}
	for _, k := range clientVisibleHeaders {
		out.Header[k] = rec.Header().Get(k)
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", method, path, err, rec.Body.String())
	}
	return b
}

func ready(t *testing.T, h *harness) {
	t.Helper()
	if !waitFor(t, 5*time.Second, func() bool { return h.fake.Requests() >= 2 }) {
		t.Fatal("poller never established a baseline")
	}
}

func TestV1API(t *testing.T) {
	h := start(t, []models.Watch{{ServerType: "cax21", Location: "fsn1"}})
	h.fake.Set(cax21fsn1, false)
	ready(t, h)
	for _, c := range []struct{ name, path string }{
		{"availability.json", "/api/v1/availability"},
		{"server-type.json", "/api/v1/server-types/cax21"},
		{"server-type-unknown.json", "/api/v1/server-types/nope"},
		{"meta.json", "/api/v1/meta"},
	} {
		v1contract.Compatible(t, c.name, call(t, h.app.Handler(), http.MethodGet, c.path, h.cfg.SiteURL))
	}
}

// frame reads one server-sent event, comments and heartbeats skipped.
func frame(t *testing.T, r *bufio.Reader) string {
	t.Helper()
	var b strings.Builder
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("stream ended: %v (had %q)", err, b.String())
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if line == "\n" {
			if b.Len() == 0 {
				continue
			}
			return b.String()
		}
		b.WriteString(line)
	}
}

// eventData splits a frame into its event name and JSON data.
func eventData(t *testing.T, f string) (event string, data []byte) {
	t.Helper()
	for _, line := range strings.Split(strings.TrimRight(f, "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = []byte(strings.TrimPrefix(line, "data: "))
		default:
			t.Fatalf("unexpected stream line %q in %q", line, f)
		}
	}
	return event, data
}

func TestV1Stream(t *testing.T) {
	h := start(t, []models.Watch{{ServerType: "cax21", Location: "fsn1"}})
	h.fake.Set(cax21fsn1, false)
	ready(t, h)
	srv := httptest.NewServer(h.app.Handler())
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/availability/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Logf("close stream: %v", err)
		}
	}()
	if ct := resp.Header.Get("Content-Type"); resp.StatusCode != http.StatusOK || ct != "text/event-stream" {
		t.Fatalf("stream answered %d %q", resp.StatusCode, ct)
	}
	r := bufio.NewReader(resp.Body)

	event, data := eventData(t, frame(t, r))
	if event != "snapshot" {
		t.Fatalf("first event is %q, want snapshot", event)
	}
	v1contract.Compatible(t, "stream-snapshot.json", []byte(v1contract.Normalize(string(data))))

	h.fake.Set(cax21fsn1, true)
	event, data = eventData(t, frame(t, r))
	if event != "change" {
		t.Fatalf("second event is %q, want change", event)
	}
	v1contract.Compatible(t, "stream-change.json", []byte(v1contract.Normalize(string(data))))
}

// sent is one request an alert channel made.
type sent struct {
	Method string            `json:"method"`
	Path   string            `json:"path"`
	Header map[string]string `json:"header"`
	Body   string            `json:"body"`
}

var channelHeaders = []string{"Content-Type", "User-Agent", "Title", "Priority", "Tags", "Click", "Actions", "X-Serversnag-Event", "X-Serversnag-Signature"}

// channels stands in for every HTTP alert destination and for Telegram.
type channels struct {
	mu   sync.Mutex
	sent []sent
}

func (c *channels) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/getUpdates") {
		// The bot's long poll: hold it briefly so it does not spin.
		select {
		case <-r.Context().Done():
		case <-time.After(200 * time.Millisecond):
		}
		w.Header().Set("Content-Type", "application/json")
		if _, err := io.WriteString(w, `{"ok":true,"result":[]}`); err != nil {
			return
		}
		return
	}
	s := sent{Method: r.Method, Path: r.URL.Path, Header: map[string]string{}, Body: string(body)}
	for _, k := range channelHeaders {
		if v := r.Header.Get(k); v != "" {
			s.Header[k] = v
		}
	}
	c.mu.Lock()
	c.sent = append(c.sent, s)
	c.mu.Unlock()
	if strings.HasSuffix(r.URL.Path, "/sendMessage") {
		w.Header().Set("Content-Type", "application/json")
		if _, err := io.WriteString(w, `{"ok":true,"result":{"message_id":1}}`); err != nil {
			return
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// to returns the one request whose path contains part.
func (c *channels) to(part string) (sent, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range c.sent {
		if strings.Contains(s.Path, part) {
			return s, true
		}
	}
	return sent{}, false
}

// emailParts returns the headers a reader sees and the decoded text and HTML.
func emailParts(t *testing.T, raw []byte) (headers, text, html string) {
	t.Helper()
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	dec := new(mime.WordDecoder)
	for _, k := range []string{"From", "To", "Reply-To", "Subject", "List-Unsubscribe", "List-Unsubscribe-Post", "X-Mailer"} {
		v, err := dec.DecodeHeader(msg.Header.Get(k))
		if err != nil {
			t.Fatal(err)
		}
		headers += k + ": " + v + "\n"
	}
	_, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	mr := multipart.NewReader(msg.Body, params["boundary"])
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		var body io.Reader = part
		if strings.EqualFold(part.Header.Get("Content-Transfer-Encoding"), "quoted-printable") {
			body = quotedprintable.NewReader(part)
		}
		b, err := io.ReadAll(body)
		if err != nil {
			t.Fatal(err)
		}
		switch ct := part.Header.Get("Content-Type"); {
		case strings.HasPrefix(ct, "text/plain"):
			text = string(b)
		case strings.HasPrefix(ct, "text/html"):
			html = string(b)
		}
	}
	return headers, text, html
}

func TestV1Alerts(t *testing.T) {
	ch := &channels{}
	cs := httptest.NewServer(ch)
	t.Cleanup(cs.Close)
	smtp := smtpfake.New(t)
	watch := []models.Watch{{ServerType: "cax21", Location: "fsn1"}}

	h := startWith(t, watch, func(cfg *config.Config) {
		cfg.TelegramBotToken, cfg.TelegramBotUsername, cfg.TelegramAPIBaseURL = "tg-token", "ServerSnagBot", cs.URL
		cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPTLSPolicy = smtp.Host(), smtp.Port(), "opportunistic"
		cfg.SMTPUsername, cfg.SMTPPassword = smtp.Username(), smtp.Password()
		cfg.MailFrom, cfg.LegalName, cfg.PostalAddress = "ServerSnag <alerts@localhost.test>", "Example OÜ", "1 Example Street, Tallinn"
	}, func(ctx context.Context, subs *storage.SubStore) {
		for _, d := range []struct {
			ch             notify.Channel
			target, secret string
		}{
			{notify.ChannelWebhook, cs.URL + "/webhook", "v1-secret"},
			{notify.ChannelNtfy, cs.URL + "/ntfy/serversnag-v1", ""},
			{notify.ChannelDiscord, cs.URL + "/discord", ""},
			{notify.ChannelSlack, cs.URL + "/slack", ""},
			{notify.ChannelTelegram, "4242", ""},
			{notify.ChannelEmail, "you@example.com", ""},
		} {
			if _, err := subs.CreateActive(ctx, d.ch, d.target, notify.TargetHash(d.ch, d.target), d.secret, watch); err != nil {
				t.Fatal(err)
			}
		}
	})
	h.fake.Set(cax21fsn1, false)
	ready(t, h)
	h.fake.Set(cax21fsn1, true)

	paths := map[string]string{"webhook": "/webhook", "ntfy": "/ntfy/", "discord": "/discord", "slack": "/slack", "telegram": "/sendMessage"}
	arrived := func() bool {
		for _, p := range paths {
			if _, ok := ch.to(p); !ok {
				return false
			}
		}
		return len(smtp.Messages()) > 0
	}
	if !waitFor(t, 10*time.Second, arrived) {
		t.Fatalf("not every channel was alerted: %+v, %d emails", ch.sent, len(smtp.Messages()))
	}

	for name, p := range paths {
		s, _ := ch.to(p)
		s.Path = strings.Replace(s.Path, "tg-token", "<bot-token>", 1)
		for k, v := range s.Header {
			s.Header[k] = v1contract.Normalize(v)
		}
		s.Body = v1contract.Normalize(s.Body)
		if json.Valid([]byte(s.Body)) {
			// JSON bodies may gain keys; everything around them is exact.
			v1contract.Compatible(t, "alert-"+name+"-body.json", []byte(s.Body))
			s.Body = ""
		}
		envelope, err := json.MarshalIndent(s, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		v1contract.Exact(t, "alert-"+name+".json", string(envelope)+"\n")
	}

	headers, text, html := emailParts(t, smtp.Messages()[0].Body)
	v1contract.Exact(t, "alert-email-headers.txt", v1contract.Normalize(headers))
	v1contract.Exact(t, "alert-email.txt", v1contract.Normalize(text))
	v1contract.Exact(t, "alert-email.html", v1contract.Normalize(html))
}

// rerun starts the app again on cfg (the same database) and returns its API.
func rerun(t *testing.T, cfg *config.Config) http.Handler {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	a, err := app.New(ctx, cfg, logger.NopPtr(), "e2e")
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := a.Run(ctx); err != nil {
			t.Errorf("run: %v", err)
		}
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return a.Handler()
}

// unreachable is a Hetzner API address nothing answers on.
func unreachable() string {
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	return dead.URL
}

// TestV1BoardAfterRestart: the board a client gets from a process that has
// just started and cannot reach Hetzner comes from what the last one saved.
func TestV1BoardAfterRestart(t *testing.T) {
	h := start(t, []models.Watch{{ServerType: "cax21", Location: "fsn1"}})
	h.fake.Set(cax21fsn1, false)
	ready(t, h)
	h.stop()

	cfg := *h.cfg
	cfg.HCloudAPIBaseURL = unreachable()
	// Hetzner is unreachable, so no poll ever lands: this is the saved state alone.
	v1contract.Compatible(t, "availability-after-restart.json", call(t, rerun(t, &cfg), http.MethodGet, "/api/v1/availability", cfg.SiteURL))
}

// TestV1BoardAfterUpgrade: the first start of this release on the database
// v1.0.0 left, with Hetzner unreachable, serves the board v1.0.0 would have:
// same golden as TestV1BoardAfterRestart. v1.0.0 kept the catalogue, prices
// included, in one row of its own table, and its pairs carry no price.
func TestV1BoardAfterUpgrade(t *testing.T) {
	h := start(t, []models.Watch{{ServerType: "cax21", Location: "fsn1"}})
	h.fake.Set(cax21fsn1, false)
	ready(t, h)
	h.stop()

	ctx := context.Background()
	var types struct {
		ServerTypes []hcloud.ServerType `json:"server_types"`
	}
	var locs struct {
		Locations []hcloud.Location `json:"locations"`
	}
	for path, into := range map[string]any{"../hcloud/testdata/server_types.json": &types, "../hcloud/testdata/locations.json": &locs} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, into); err != nil {
			t.Fatal(err)
		}
	}
	legacy, err := json.Marshal(struct {
		Types     []hcloud.ServerType `json:"types"`
		Locations []hcloud.Location   `json:"locations"`
	}{types.ServerTypes, locs.Locations})
	if err != nil {
		t.Fatal(err)
	}
	db, err := storage.Open(ctx, h.cfg.DatabasePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`DELETE FROM provider_catalog`, nil},
		{`UPDATE pair_state SET price_monthly = '', stock = '', lead_time = ''`, nil},
		{`INSERT INTO catalog (id, body, updated_at) VALUES (1, ?, '2026-12-01T10:00:00.000Z')`, []any{string(legacy)}},
	} {
		if _, err := db.ExecContext(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("%s: %v", q.sql, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	cfg := *h.cfg
	cfg.HCloudAPIBaseURL = unreachable()
	v1contract.Compatible(t, "availability-after-restart.json", call(t, rerun(t, &cfg), http.MethodGet, "/api/v1/availability", cfg.SiteURL))
}

// TestV1BoardDropsRetiredPairInStore: a pair saved before Hetzner started
// withdrawing it (cpx11 in fsn1, in the fixture) leaves the board with the
// first poll after a restart.
func TestV1BoardDropsRetiredPairInStore(t *testing.T) {
	h := start(t, []models.Watch{{ServerType: "cax21", Location: "fsn1"}})
	h.fake.Set(cax21fsn1, false)
	ready(t, h)
	h.stop()

	ctx := context.Background()
	db, err := storage.Open(ctx, h.cfg.DatabasePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO pair_state (server_type, location, available, changed_at, last_seen_at, price_monthly)
		VALUES ('cpx11', 'fsn1', 1, '2026-11-01T10:00:00.000Z', '2026-11-01T10:00:00.000Z', '5.4900000000000000')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	api := rerun(t, h.cfg)
	polled := h.fake.Requests()
	if !waitFor(t, 5*time.Second, func() bool { return h.fake.Requests() >= polled+2 }) {
		t.Fatal("the restarted app never polled")
	}
	v1contract.Compatible(t, "availability-retired-pair-in-store.json", call(t, api, http.MethodGet, "/api/v1/availability", h.cfg.SiteURL))
}

// TestV1TestAlert: the alert "send me a test" delivers, which is built for a
// sample pair of the destination's first watch.
func TestV1TestAlert(t *testing.T) {
	ch := &channels{}
	cs := httptest.NewServer(ch)
	t.Cleanup(cs.Close)
	watch := []models.Watch{{ServerType: "cax21", Location: "fsn1"}}
	var id int64
	h := startWith(t, watch, nil, func(ctx context.Context, subs *storage.SubStore) {
		target := cs.URL + "/ntfy/serversnag-v1"
		var err error
		if id, err = subs.CreateActive(ctx, notify.ChannelNtfy, target, notify.TargetHash(notify.ChannelNtfy, target), "", watch); err != nil {
			t.Fatal(err)
		}
	})
	h.fake.Set(cax21fsn1, false)
	ready(t, h)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/subscriptions/me/test", nil)
	req.Header.Set("Authorization", "Bearer "+token.NewDeriver(h.cfg.TokenHMACKey).Token(token.PurposeManage, id))
	rec := httptest.NewRecorder()
	h.app.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("test alert answered %d: %s", rec.Code, rec.Body.String())
	}
	s, ok := ch.to("/ntfy/")
	if !ok {
		t.Fatal("the test alert never reached the channel")
	}
	for k, v := range s.Header {
		s.Header[k] = v1contract.Normalize(v)
	}
	s.Body = v1contract.Normalize(s.Body)
	envelope, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	v1contract.Exact(t, "test-alert-ntfy.json", string(envelope)+"\n")
}
