package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/provider"
	"github.com/developer-friendly/serversnag/internal/provider/hetzner"
	"github.com/developer-friendly/serversnag/internal/token"
)

// elsewhere is a second provider next to Hetzner: one plan, one place, no
// one-line command.
const elsewhere provider.ID = "elsewhere"

type elsewhereAdapter struct{}

func (elsewhereAdapter) ID() provider.ID            { return elsewhere }
func (elsewhereAdapter) Name() string               { return "Elsewhere" }
func (elsewhereAdapter) OrderLabel() string         { return "Order at Elsewhere" }
func (elsewhereAdapter) Command(_, _ string) string { return "" }
func (elsewhereAdapter) Wording() provider.Wording {
	return provider.Wording{Noun: "server types", One: "server type"}
}
func (elsewhereAdapter) ProductName(p provider.Product) string   { return strings.ToUpper(p.Name) }
func (elsewhereAdapter) Specs(p provider.Product, _ bool) string { return p.Name }
func (elsewhereAdapter) OrderURL(product, location string) string {
	return "https://elsewhere.example/order/" + product + "?in=" + location
}
func (elsewhereAdapter) Observe(context.Context) (provider.Observation, error) {
	return provider.Observation{}, nil
}

var hetznerAdapter = hetzner.New(nil, logger.NopPtr())

func bothAdapters() map[provider.ID]provider.Adapter {
	return map[provider.ID]provider.Adapter{provider.Hetzner: hetznerAdapter, elsewhere: elsewhereAdapter{}}
}

func withElsewhere(d *Deps) { d.Adapters = bothAdapters() }

func elsewherePair(t, l string) availability.Pair {
	return availability.Pair{Provider: elsewhere, ServerType: t, Location: l}
}

func elsewhereSnapshot() availability.Snapshot {
	return availability.Snapshot{
		Provider:  elsewhere,
		Prices:    provider.Prices{Currency: "USD"},
		CheckedAt: now.Add(-40 * time.Second),
		Types:     []provider.Product{{Name: "plan1", Description: "Plan One", Cores: 8, MemoryGB: 32, DiskGB: 960, Architecture: "x86", Category: "budget"}},
		Locations: []provider.Location{{Name: "gra", City: "Gravelines", Country: "FR"}},
		Cells: []availability.Cell{
			{Pair: elsewherePair("plan1", "gra"), Available: true, ChangedAt: now.Add(-time.Hour), LastAvailableAt: now,
				Stock: provider.StockLow, LeadTime: "24H", PriceMonthly: "12.29"},
		},
	}
}

// snapshots is the tracker as the API sees it: one board per provider.
func snapshots(id provider.ID) availability.Snapshot {
	switch id {
	case provider.Hetzner:
		return testSnapshot()
	case elsewhere:
		return elsewhereSnapshot()
	default:
		return availability.Snapshot{Provider: id}
	}
}

func decode[T any](t *testing.T, body []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("%v\n%s", err, body)
	}
	return v
}

func errorCode(t *testing.T, body []byte) string {
	t.Helper()
	return decode[struct {
		Code string `json:"code"`
	}](t, body).Code
}

func TestProviderParam(t *testing.T) {
	h := testServer(t, withElsewhere)

	// No parameter is Hetzner: what the deployed site asks for.
	plain, named := get(t, h, "/api/v1/availability"), get(t, h, "/api/v1/availability?provider=hetzner")
	if plain.Code != http.StatusOK || plain.Body.String() != named.Body.String() {
		t.Fatalf("no provider (%d) and provider=hetzner (%d) differ", plain.Code, named.Code)
	}
	if got := decode[AvailabilityResponse](t, plain.Body.Bytes()); got.Provider != "hetzner" || len(got.ServerTypes) != 2 {
		t.Fatalf("default board: provider %q, %d types", got.Provider, len(got.ServerTypes))
	}

	// Another provider's board holds its own types, places and cells only.
	rec := get(t, h, "/api/v1/availability?provider=elsewhere")
	got := decode[AvailabilityResponse](t, rec.Body.Bytes())
	if rec.Code != http.StatusOK || got.Provider != "elsewhere" || len(got.ServerTypes) != 1 || got.ServerTypes[0].Name != "plan1" ||
		len(got.Locations) != 1 || got.Locations[0].Name != "gra" || len(got.Cells) != 1 || got.Cells[0].ServerType != "plan1" {
		t.Fatalf("elsewhere board (%d): %+v", rec.Code, got)
	}
	if !strings.HasPrefix(got.Verdict.Detail, "Elsewhere reports 1 of 1 server types orderable somewhere.") {
		t.Fatalf("verdict %q", got.Verdict.Detail)
	}

	for path, want := range map[string]struct {
		status int
		code   string
	}{
		"/api/v1/availability?provider=nope":            {http.StatusNotFound, "unknown_provider"},
		"/api/v1/server-types/cax21?provider=nope":      {http.StatusNotFound, "unknown_provider"},
		"/api/v1/server-types/plan1?provider=elsewhere": {http.StatusOK, ""},
		"/api/v1/server-types/plan1":                    {http.StatusNotFound, "not_found"}, // not one of Hetzner's
		"/api/v1/server-types/cax21?provider=elsewhere": {http.StatusNotFound, "not_found"},
		"/api/v1/server-types/cax21?provider=hetzner":   {http.StatusOK, ""},
	} {
		rec := get(t, h, path)
		if rec.Code != want.status || (want.code != "" && errorCode(t, rec.Body.Bytes()) != want.code) {
			t.Errorf("%s: %d %s, want %d %s", path, rec.Code, rec.Body.String(), want.status, want.code)
		}
	}

	// A provider this process does not have enabled is unknown to it.
	if rec := get(t, testServer(t, nil), "/api/v1/availability?provider=elsewhere"); rec.Code != http.StatusNotFound || errorCode(t, rec.Body.Bytes()) != "unknown_provider" {
		t.Fatalf("a provider that is not enabled: %d %s", rec.Code, rec.Body.String())
	}
}

func TestProvidersEndpoint(t *testing.T) {
	rec := get(t, testServer(t, withElsewhere), "/api/v1/providers")
	got := decode[ProvidersResponse](t, rec.Body.Bytes())
	want := []ProviderBody{
		{ID: "elsewhere", Name: "Elsewhere", CheckedAt: now.Add(-40 * time.Second).UTC().Format(time.RFC3339), ServerTypes: 1},
		{ID: "hetzner", Name: "Hetzner", CheckedAt: now.Add(-3 * time.Second).UTC().Format(time.RFC3339), ServerTypes: 2},
	}
	if rec.Code != http.StatusOK || len(got.Providers) != 2 || got.Providers[0] != want[0] || got.Providers[1] != want[1] {
		t.Fatalf("providers (%d): %+v, want %+v", rec.Code, got.Providers, want)
	}
	one := decode[ProvidersResponse](t, get(t, testServer(t, nil), "/api/v1/providers").Body.Bytes())
	if len(one.Providers) != 1 || one.Providers[0].ID != "hetzner" {
		t.Fatalf("with Hetzner alone: %+v", one.Providers)
	}
}

// What the UI needs to stop building Hetzner links itself.
func TestNewFieldsPresent(t *testing.T) {
	h := testServer(t, withElsewhere)
	raw := get(t, h, "/api/v1/availability").Body.String()
	got := decode[AvailabilityResponse](t, []byte(raw))
	cell := got.Cells[0]
	if cell.ServerType != "cax21" || cell.Location != "fsn1" || cell.Provider != "hetzner" ||
		cell.OrderURL != "https://console.hetzner.com/create/server?type=cax21&location=fsn1" ||
		cell.Command != "hcloud server create --type cax21 --location fsn1 --image debian-13 --name snagged" {
		t.Fatalf("hetzner cell %+v", cell)
	}
	if got.ServerTypes[0].Provider != "hetzner" {
		t.Fatalf("type %+v", got.ServerTypes[0])
	}
	// Every board says what it charges in, and every cell reads its price.
	if got.Currency != "EUR" || cell.PriceLabel == "" || strings.Count(raw, `"price_label"`) != len(got.Cells) || !strings.Contains(raw, `"currency":"EUR"`) {
		t.Errorf("hetzner: currency %q, label %q, %d labels for %d cells", got.Currency, cell.PriceLabel, strings.Count(raw, `"price_label"`), len(got.Cells))
	}
	// Nothing to say is said by leaving the key out.
	for _, key := range []string{`"lead_time"`, `"stock"`} {
		if strings.Contains(raw, key) {
			t.Errorf("hetzner's board has %s though no cell states one", key)
		}
	}

	raw = get(t, h, "/api/v1/availability?provider=elsewhere").Body.String()
	got = decode[AvailabilityResponse](t, []byte(raw))
	cell = got.Cells[0]
	if got.Currency != "USD" || got.PriceNote != "" || cell.PriceLabel != "$12.29/mo" || got.Groups[0].Rows[0].Price != "$12.29" || !got.Groups[0].Priced {
		t.Errorf("elsewhere: currency %q, note %q, label %q, group %+v", got.Currency, got.PriceNote, cell.PriceLabel, got.Groups[0])
	}
	if cell.Provider != "elsewhere" || cell.Stock != "low" || cell.LeadTime != "24H" || cell.PriceMonthly != "12.29" ||
		cell.OrderURL != "https://elsewhere.example/order/plan1?in=gra" || cell.Command != "" {
		t.Fatalf("elsewhere cell %+v", cell)
	}
	if strings.Contains(raw, `"command"`) {
		t.Error("a provider without a command still has the key")
	}
}

func TestStreamIsPerProvider(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHub(10, 10)
		ours, theirs := newRec(), newRec()
		cancelA, doneA := connect(h, "203.0.113.1", ours)
		cancelB, doneB := connectTo(h, "203.0.113.2", "/api/v1/availability/stream?provider=elsewhere", theirs)
		synctest.Wait()
		if !strings.Contains(ours.String(), `"cax21"`) || strings.Contains(ours.String(), `"plan1"`) {
			t.Fatalf("the default stream's snapshot: %q", ours.String())
		}
		if !strings.Contains(theirs.String(), `"plan1"`) || strings.Contains(theirs.String(), `"cax21"`) {
			t.Fatalf("the other provider's snapshot: %q", theirs.String())
		}
		h.Publish(context.Background(), []availability.Change{
			{Pair: pair("cax21", "nbg1"), Available: true},
			{Pair: elsewherePair("plan1", "gra"), Available: false},
		})
		synctest.Wait()
		a, b := ours.String(), theirs.String()
		if strings.Count(a, "event: change") != 1 || !strings.Contains(a, `event: change`+"\n"+`data: {"server_type":"cax21","location":"nbg1","available":true`) {
			t.Fatalf("the default stream got: %q", a)
		}
		if strings.Count(b, "event: change") != 1 || !strings.Contains(b, `event: change`+"\n"+`data: {"server_type":"plan1","location":"gra","available":false`) {
			t.Fatalf("the other provider's stream got: %q", b)
		}
		cancelA()
		cancelB()
		<-doneA
		<-doneB

		unknown := newRec()
		_, done := connectTo(h, "203.0.113.3", "/api/v1/availability/stream?provider=nope", unknown)
		<-done
		if unknown.Code() != http.StatusNotFound || !strings.Contains(unknown.String(), "unknown_provider") {
			t.Fatalf("a stream of an unknown provider: %d %q", unknown.Code(), unknown.String())
		}
	})
}

func subFixtureWith(t *testing.T, mutate func(*Deps)) (*subFixture, *fakeAlertSender) {
	t.Helper()
	f := newSubFixture(t)
	snd := &fakeAlertSender{}
	cfg := testConfig()
	cfg.SMTPHost = "smtp.example.com"
	f.h = testServer(t, func(d *Deps) {
		d.Cfg = cfg
		d.Altcha = testAltcha(10 * time.Minute)
		d.Subs = f.subs
		d.Mailer = f.mailer
		d.Tok = f.tok
		d.Testers = map[notify.Channel]Tester{notify.ChannelWebhook: f.tester}
		d.Senders = map[notify.Channel]AlertSender{notify.ChannelEmail: snd, notify.ChannelWebhook: snd}
		if mutate != nil {
			mutate(d)
		}
	})
	return f, snd
}

func (f *subFixture) watchesOf(id int64) []models.Watch {
	f.subs.mu.Lock()
	defer f.subs.mu.Unlock()
	return append([]models.Watch(nil), f.subs.dests[id].watches...)
}

func (f *subFixture) only(t *testing.T) int64 {
	t.Helper()
	f.subs.mu.Lock()
	defer f.subs.mu.Unlock()
	if len(f.subs.dests) != 1 {
		t.Fatalf("%d destinations stored, want 1", len(f.subs.dests))
	}
	for id := range f.subs.dests {
		return id
	}
	return 0
}

// The deployed site sends watches without a provider. They are Hetzner's.
func TestSubscribeWithoutProvider(t *testing.T) {
	f, _ := subFixtureWith(t, withElsewhere)
	rec, _ := f.create(t, "webhook", "https://example.com/hook", models.Watch{ServerType: "cax21", Location: "fsn1"}, models.Watch{Provider: "elsewhere", ServerType: "plan1", Location: "*"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	got := f.watchesOf(f.only(t))
	want := []models.Watch{{Provider: "hetzner", ServerType: "cax21", Location: "fsn1"}, {Provider: "elsewhere", ServerType: "plan1", Location: "*"}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("stored watches %+v, want %+v", got, want)
	}
}

// A pair exists under its own provider only.
func TestSubscribeUnknownPairOfOtherProvider(t *testing.T) {
	for name, w := range map[string]models.Watch{
		"hetzner's pair under another provider": {Provider: "elsewhere", ServerType: "cax21", Location: "fsn1"},
		"another provider's pair under hetzner": {Provider: "hetzner", ServerType: "plan1", Location: "gra"},
		"another provider's pair, no provider":  {ServerType: "plan1", Location: "gra"},
		"a provider nobody has":                 {Provider: "nope", ServerType: "cax21", Location: "fsn1"},
		"another provider's type, any location": {Provider: "elsewhere", ServerType: "cax21", Location: "*"},
	} {
		f, _ := subFixtureWith(t, withElsewhere)
		rec, _ := f.create(t, "webhook", "https://example.com/hook", w)
		if rec.Code != http.StatusBadRequest || errorCode(t, rec.Body.Bytes()) != "unknown_pair" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	// And a provider that is not enabled here cannot be subscribed to.
	f, _ := subFixtureWith(t, nil)
	rec, _ := f.create(t, "webhook", "https://example.com/hook", models.Watch{Provider: "elsewhere", ServerType: "plan1", Location: "gra"})
	if rec.Code != http.StatusBadRequest || errorCode(t, rec.Body.Bytes()) != "unknown_pair" {
		t.Errorf("not enabled: %d %s", rec.Code, rec.Body.String())
	}
}

// Editing alerts while a provider is switched off must not drop the alerts
// someone has for it: the site sends back every watch it was given.
func TestPatchKeepsWatchesOfDisabledProvider(t *testing.T) {
	f, _ := subFixtureWith(t, nil) // elsewhere is not enabled
	held := models.Watch{Provider: "elsewhere", ServerType: "plan1", Location: "gra"}
	f.subs.mu.Lock()
	id := f.subs.add(&memDest{ch: notify.ChannelWebhook, target: "https://example.com/seeded", status: "active",
		watches: []models.Watch{{Provider: "hetzner", ServerType: "cax21", Location: "fsn1"}, held}})
	f.subs.mu.Unlock()
	bearer := f.tok.Token(token.PurposeManage, id)

	edit := []models.Watch{{ServerType: "cx23", Location: "fsn1"}, held}
	if rec := f.do(t, http.MethodPatch, "/api/v1/subscriptions/me", bearer, PatchRequest{Watches: &edit}); rec.Code != http.StatusOK {
		t.Fatalf("patch keeping the held watch: %d %s", rec.Code, rec.Body.String())
	}
	got := f.watchesOf(id)
	if len(got) != 2 || got[0] != (models.Watch{Provider: "hetzner", ServerType: "cx23", Location: "fsn1"}) || got[1] != held {
		t.Fatalf("watches after the edit: %+v", got)
	}

	// Holding one watch of that provider is no licence to add others.
	more := []models.Watch{held, {Provider: "elsewhere", ServerType: "plan2", Location: "gra"}}
	rec := f.do(t, http.MethodPatch, "/api/v1/subscriptions/me", bearer, PatchRequest{Watches: &more})
	if rec.Code != http.StatusBadRequest || errorCode(t, rec.Body.Bytes()) != "unknown_pair" {
		t.Fatalf("adding a watch of a provider that is not enabled: %d %s", rec.Code, rec.Body.String())
	}
}

// "Send me a test" shows a pair of the watch's own provider.
func TestSamplePairFromWatchProvider(t *testing.T) {
	seed := func(f *subFixture, ws ...models.Watch) string {
		f.subs.mu.Lock()
		defer f.subs.mu.Unlock()
		return f.tok.Token(token.PurposeManage, f.subs.add(&memDest{ch: notify.ChannelWebhook, target: "https://example.com/seeded", status: "active", watches: ws}))
	}
	theirs := models.Watch{Provider: "elsewhere", ServerType: "plan1", Location: "*"}

	f, snd := subFixtureWith(t, withElsewhere)
	if rec := f.do(t, http.MethodPost, "/api/v1/subscriptions/me/test", seed(f, theirs), nil); rec.Code != http.StatusOK {
		t.Fatalf("test alert: %d %s", rec.Code, rec.Body.String())
	}
	a := snd.sent[0]
	if a.Provider != "elsewhere" || a.ServerType != "plan1" || a.Location != "gra" || a.City != "Gravelines" || !a.Test ||
		a.OrderLabel != "Order at Elsewhere" || a.OrderURL != "https://elsewhere.example/order/plan1?in=gra" || a.Command != "" || a.PriceMonthly != "12.29" {
		t.Fatalf("test alert %+v", a)
	}

	// With that provider switched off, the test uses a watch it can show…
	f, snd = subFixtureWith(t, nil)
	if rec := f.do(t, http.MethodPost, "/api/v1/subscriptions/me/test", seed(f, theirs, models.Watch{Provider: "hetzner", ServerType: "cax21", Location: "fsn1"}), nil); rec.Code != http.StatusOK {
		t.Fatalf("test alert with one watch of a disabled provider: %d %s", rec.Code, rec.Body.String())
	}
	if a := snd.sent[0]; a.Provider != "hetzner" || a.ServerType != "cax21" {
		t.Fatalf("test alert %+v", a)
	}
	// …and says so when it has none.
	f, snd = subFixtureWith(t, nil)
	rec := f.do(t, http.MethodPost, "/api/v1/subscriptions/me/test", seed(f, theirs), nil)
	if rec.Code != http.StatusBadRequest || errorCode(t, rec.Body.Bytes()) != "unknown_provider" || len(snd.sent) != 0 {
		t.Fatalf("test alert with only a disabled provider: %d %s", rec.Code, rec.Body.String())
	}
}

// The messages a person gets while setting an alert up name the providers that
// alert watches. Hetzner alone reads as it always has.
func TestSetupMessagesNameWhatTheAlertWatches(t *testing.T) {
	hetzner := models.Watch{ServerType: "cax21", Location: "fsn1"}
	other := models.Watch{Provider: "elsewhere", ServerType: "plan1", Location: "gra"}
	for _, c := range []struct {
		name    string
		watches []models.Watch
		reports string
	}{
		{"Hetzner", []models.Watch{hetzner}, "Hetzner reports your server types orderable"},
		{"another provider", []models.Watch{other}, "Elsewhere reports your server types orderable"},
		{"both", []models.Watch{hetzner, other}, "Elsewhere or Hetzner reports your server types orderable"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, _ := subFixtureWith(t, func(d *Deps) {
				withElsewhere(d)
				d.Cfg.EmailDailyCap = 100
			})
			if rec, _ := f.create(t, "webhook", "https://example.com/hook", c.watches...); rec.Code != http.StatusCreated {
				t.Fatalf("webhook: %d %s", rec.Code, rec.Body.String())
			}
			if want := "ServerSnag is connected. You'll get alerts here when " + c.reports + "."; len(f.tester.text) != 1 || f.tester.text[0] != want {
				t.Errorf("test message %q, want %q", f.tester.text, want)
			}
			if rec, _ := f.create(t, "email", "you@example.com", c.watches...); rec.Code != http.StatusCreated {
				t.Fatalf("email: %d %s", rec.Code, rec.Body.String())
			}
			if len(f.mailer.reports) != 1 || f.mailer.reports[0] != c.reports {
				t.Errorf("confirmation says %q, want %q", f.mailer.reports, c.reports)
			}
		})
	}
}
