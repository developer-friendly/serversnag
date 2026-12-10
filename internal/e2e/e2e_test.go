package e2e

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/app"
	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/config"
	"github.com/developer-friendly/serversnag/internal/e2e/fakehetzner"
	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/provider"
	"github.com/developer-friendly/serversnag/internal/storage"
)

type hit struct {
	at   time.Time
	body []byte
	sig  string
}

type receiver struct {
	mu   sync.Mutex
	hits []hit
}

func (rc *receiver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	rc.mu.Lock()
	rc.hits = append(rc.hits, hit{at: time.Now(), body: b, sig: r.Header.Get("X-ServerSnag-Signature")})
	rc.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (rc *receiver) count() int {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return len(rc.hits)
}

type harness struct {
	fake *fakehetzner.Server
	recv *receiver
	app  *app.App
	cfg  *config.Config
	stop func() // ends Run and waits for it; safe to call twice
}

func start(t *testing.T, watches []models.Watch) *harness {
	t.Helper()
	return startWith(t, watches, nil, nil)
}

// startWith boots the app like start. mutate adjusts the configuration before
// it is validated; seed adds destinations next to the default webhook one.
func startWith(t *testing.T, watches []models.Watch, mutate func(*config.Config), seedMore func(context.Context, *storage.SubStore), opts ...app.Option) *harness {
	t.Helper()
	fixture, err := os.ReadFile("../hcloud/testdata/server_types.json")
	if err != nil {
		t.Fatal(err)
	}
	locs, err := os.ReadFile("../hcloud/testdata/locations.json")
	if err != nil {
		t.Fatal(err)
	}
	fake, err := fakehetzner.New(fixture, locs)
	if err != nil {
		t.Fatal(err)
	}
	hz := httptest.NewServer(fake)
	t.Cleanup(hz.Close)
	recv := &receiver{}
	rs := httptest.NewServer(recv)
	t.Cleanup(rs.Close)

	key := strings.Repeat("k", 32)
	cfg := &config.Config{
		HTTPAddr: "127.0.0.1:0", DatabasePath: filepath.Join(t.TempDir(), "e2e.db"),
		HCloudToken: "t", HCloudAPIBaseURL: hz.URL, PollIntervalSeconds: 1,
		SiteURL: "http://localhost:4173", APIBaseURL: "http://localhost:8080", TelegramAPIBaseURL: "https://api.telegram.org",
		SMTPPort: 587, SMTPTLSPolicy: "mandatory", AltchaHMACKey: key, TokenHMACKey: key, LogLevel: "error", EmailDailyCap: 500, MCPRatePerMinute: 600,
		DevAllowPrivateTargets: true,
	}
	if mutate != nil {
		mutate(cfg)
	}
	if errs := cfg.Validate(); len(errs) > 0 {
		t.Fatalf("config: %v", errs)
	}
	ctx, cancel := context.WithCancel(context.Background())
	a, err := app.New(ctx, cfg, logger.NopPtr(), "e2e", opts...)
	if err != nil {
		t.Fatal(err)
	}
	seed, err := storage.Open(ctx, cfg.DatabasePath)
	if err != nil {
		t.Fatal(err)
	}
	target := rs.URL + "/hook"
	if _, err := storage.NewSubStore(seed).CreateActive(ctx, notify.ChannelWebhook, target, notify.TargetHash(notify.ChannelWebhook, target), "e2e-secret", watches); err != nil {
		t.Fatal(err)
	}
	if seedMore != nil {
		seedMore(ctx, storage.NewSubStore(seed))
	}
	if err := seed.Close(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := a.Run(ctx); err != nil {
			t.Errorf("run: %v", err)
		}
	}()
	stop := sync.OnceFunc(func() {
		cancel()
		<-done
	})
	t.Cleanup(stop)
	return &harness{fake: fake, recv: recv, app: a, cfg: cfg, stop: stop}
}

func waitFor(t *testing.T, d time.Duration, cond func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return cond()
}

var cax21fsn1 = availability.Pair{Provider: provider.Hetzner, ServerType: "cax21", Location: "fsn1"}

func TestEndToEndWebhookAlert(t *testing.T) {
	before := sentCount("webhook")
	h := start(t, []models.Watch{{ServerType: "cax21", Location: "fsn1"}})
	h.fake.Set(cax21fsn1, false)
	if !waitFor(t, 5*time.Second, func() bool { return h.fake.Requests() >= 2 }) {
		t.Fatal("poller never established a baseline")
	}
	h.fake.Set(cax21fsn1, true)
	flipped := time.Now()
	if !waitFor(t, 5*time.Second, func() bool { return h.recv.count() == 1 }) {
		t.Fatal("no alert reached the webhook")
	}
	got := h.recv.hits[0]
	if lag := got.at.Sub(flipped); lag > 3*time.Second {
		t.Fatalf("alert took %v, want <= 3s", lag)
	}
	mac := hmac.New(sha256.New, []byte("e2e-secret"))
	mac.Write(got.body)
	if got.sig != "sha256="+hex.EncodeToString(mac.Sum(nil)) || !strings.Contains(string(got.body), `"type":"availability.available"`) {
		t.Fatalf("event %s sig %s", got.body, got.sig)
	}
	if !waitFor(t, 2*time.Second, func() bool { return sentCount("webhook")-before == 1 }) {
		t.Fatalf("sent metric +%v", sentCount("webhook")-before)
	}
}

func TestEndToEndMassFlipConfirmed(t *testing.T) {
	h := start(t, []models.Watch{{ServerType: "cax21", Location: "*"}})
	var flip []availability.Pair
	for _, typ := range []string{"cax11", "cax21", "cax31", "cax41"} {
		for _, loc := range []string{"fsn1", "nbg1", "hel1"} {
			p := availability.Pair{Provider: provider.Hetzner, ServerType: typ, Location: loc}
			h.fake.Set(p, false)
			flip = append(flip, p)
		}
	}
	if !waitFor(t, 5*time.Second, func() bool { return h.fake.Requests() >= 2 }) {
		t.Fatal("no baseline")
	}
	n := h.fake.Requests()
	for _, p := range flip {
		h.fake.Set(p, true)
	}
	waitFor(t, 3*time.Second, func() bool { return h.fake.Requests() >= n+1 })
	time.Sleep(300 * time.Millisecond)
	if c := h.recv.count(); c != 0 {
		t.Fatalf("12-pair flip alerted %d times before confirmation", c)
	}
	if !waitFor(t, 4*time.Second, func() bool { return h.recv.count() == 3 }) {
		t.Fatalf("after confirmation got %d alerts, want 3 (cax21 in fsn1, nbg1, hel1)", h.recv.count())
	}
}

func TestStartupUnderTenSeconds(t *testing.T) {
	began := time.Now()
	h := start(t, []models.Watch{{ServerType: "cax21", Location: "fsn1"}})
	ok := waitFor(t, 10*time.Second, func() bool {
		rec := httptest.NewRecorder()
		h.app.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		return rec.Code == http.StatusOK && strings.Contains(rec.Body.String(), `"version":"e2e"`)
	})
	if !ok || time.Since(began) > 10*time.Second {
		t.Fatalf("not ready within 10s (took %v)", time.Since(began))
	}
}

// A restart replays undispatched alerts before Hetzner answers again (here it
// never does): the alert must still carry the type's specs and the city, from
// the catalog the previous run saved, and the price, from the pair it saved.
func TestReplayAfterRestartCarriesSpecs(t *testing.T) {
	h := start(t, []models.Watch{{ServerType: "cax21", Location: "fsn1"}})
	ctx := context.Background()
	if !waitFor(t, 5*time.Second, func() bool {
		db, err := storage.Open(ctx, h.cfg.DatabasePath)
		if err != nil {
			return false
		}
		defer func() {
			if err := db.Close(); err != nil {
				t.Error(err)
			}
		}()
		st := storage.NewAvailabilityStore(db)
		c, err := st.LoadCatalog(ctx, provider.Hetzner)
		if err != nil || len(c.Products) == 0 || len(c.Locations) == 0 {
			return false
		}
		cells, err := st.ListPairStates(ctx)
		if err != nil {
			return false
		}
		for _, cell := range cells {
			if cell.Pair == cax21fsn1 && cell.PriceMonthly != "" {
				return true
			}
		}
		return false
	}) {
		t.Fatal("first run never saved the catalog and the pair")
	}
	h.stop()

	db, err := storage.Open(ctx, h.cfg.DatabasePath)
	if err != nil {
		t.Fatal(err)
	}
	ev := availability.Change{EventID: 4242, Pair: cax21fsn1, Available: true, At: time.Now(), Alert: true}
	if err := storage.NewAvailabilityStore(db).SaveChanges(ctx, []availability.Change{ev}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	cfg := *h.cfg
	cfg.HCloudAPIBaseURL = dead.URL
	runCtx, cancel := context.WithCancel(ctx)
	a, err := app.New(runCtx, &cfg, logger.NopPtr(), "e2e")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := a.Run(runCtx); err != nil {
			t.Errorf("run: %v", err)
		}
	}()
	defer func() {
		cancel()
		<-done
	}()

	if !waitFor(t, 5*time.Second, func() bool { return h.recv.count() > 0 }) {
		t.Fatal("no replayed alert")
	}
	h.recv.mu.Lock()
	body := h.recv.hits[0].body
	h.recv.mu.Unlock()
	var got struct {
		City  string `json:"city"`
		Specs string `json:"specs"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got.City != "Falkenstein" || !strings.HasPrefix(got.Specs, "4 vCPU Arm64 · 8 GB RAM · 80 GB disk · €") {
		t.Fatalf("replayed alert %s", body)
	}
}

// Hetzner's board is priced like any other: a price per row, a label per
// cell, and what the price includes, as the account's pricing says.
func TestHetznerBoardIsPriced(t *testing.T) {
	h := start(t, nil)
	ready(t, h)
	var board struct {
		Body struct {
			PriceNote string `json:"price_note"`
			Currency  string `json:"currency"`
			Cells     []struct {
				ServerType   string `json:"server_type"`
				Location     string `json:"location"`
				PriceMonthly string `json:"price_monthly"`
				PriceLabel   string `json:"price_label"`
			} `json:"cells"`
			Groups []struct {
				Priced bool `json:"priced"`
				Rows   []struct {
					Name  string `json:"name"`
					Price string `json:"price"`
				} `json:"rows"`
			} `json:"groups"`
		} `json:"body"`
	}
	if !waitFor(t, 5*time.Second, func() bool {
		raw := call(t, h.app.Handler(), http.MethodGet, "/api/v1/availability", h.cfg.SiteURL)
		return json.Unmarshal(raw, &board) == nil && board.Body.Currency != ""
	}) {
		t.Fatal("Hetzner's board never said what it charges in")
	}
	b := board.Body
	if b.Currency != "EUR" || b.PriceNote != "The price excludes VAT." || len(b.Groups) != 1 || !b.Groups[0].Priced {
		t.Fatalf("currency %q, note %q, groups %+v", b.Currency, b.PriceNote, b.Groups)
	}
	prices := map[string]string{}
	for _, r := range b.Groups[0].Rows {
		prices[r.Name] = r.Price
	}
	// CAX21 costs the same everywhere; CPX22 costs more outside Europe.
	if prices["CAX21"] != "€10.49" || prices["CPX22"] != "from €16.49" {
		t.Fatalf("row prices %v", prices)
	}
	for _, c := range b.Cells {
		if c.PriceLabel == "" || strings.Contains(c.PriceMonthly, "€") {
			t.Fatalf("cell %+v", c)
		}
		if c.ServerType == "cax21" && c.Location == "fsn1" && (c.PriceLabel != "€10.49/mo" || c.PriceMonthly != "10.4900000000000000") {
			t.Fatalf("cax21@fsn1 %+v", c)
		}
	}
}
