package mcp

import (
	"bytes"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-json"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rs/zerolog"

	"github.com/developer-friendly/serversnag/internal/api"
	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/httperr"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/provider"
)

type schemaView struct {
	Type       string                    `json:"type"`
	Required   []string                  `json:"required"`
	Properties map[string]map[string]any `json:"properties"`
}

func schemaOf(t *testing.T, v any) schemaView {
	t.Helper()
	raw, err := json.Marshal(v)
	noErr(t, err)
	var s schemaView
	noErr(t, json.Unmarshal(raw, &s))
	return s
}

func TestToolList(t *testing.T) {
	f := newFixture(t, fixtureSpecs())
	res, err := f.cs.ListTools(t.Context(), nil)
	noErr(t, err)
	byName := map[string]*sdk.Tool{}
	var names []string
	for _, tl := range res.Tools {
		byName[tl.Name] = tl
		names = append(names, tl.Name)
		if tl.Annotations == nil || !tl.Annotations.ReadOnlyHint {
			t.Errorf("%s is not read-only", tl.Name)
		}
	}
	slices.Sort(names)
	eq(t, []string{"get_availability", "get_server_type", "list_providers", "prepare_alert"}, names)

	pa := schemaOf(t, byName["prepare_alert"].InputSchema)
	eq(t, []string{"channel", "watches"}, sortedCopy(pa.Required))
	eq(t, []string{"name"}, schemaOf(t, byName["get_server_type"].InputSchema).Required)
	ga := schemaOf(t, byName["get_availability"].InputSchema)
	if len(ga.Required) != 0 {
		t.Fatalf("get_availability required %v", ga.Required)
	}
	// a pointer infers as ["null","boolean"]
	if ty := ga.Properties["only_available"]["type"]; !reflect.DeepEqual(ty, []any{"null", "boolean"}) && ty != "boolean" {
		t.Fatalf("only_available type %v", ty)
	}
	if !strings.Contains(byName["get_availability"].Description, "truncated") {
		t.Fatalf("description does not mention truncated: %q", byName["get_availability"].Description)
	}
	// the watch's provider is optional: Hetzner when left out
	watch := pa.Properties["watches"]["items"].(map[string]any)
	eq(t, []string{"location", "server_type"}, sortedCopy(anyStrings(watch["required"])))
}

func sortedCopy(s []string) []string {
	c := slices.Clone(s)
	slices.Sort(c)
	return c
}

func anyStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

func TestServerTypeDescriptionNamesTheStatsWindow(t *testing.T) {
	f := newFixture(t, fixtureSpecs())
	res, err := f.cs.ListTools(t.Context(), nil)
	noErr(t, err)
	want := fmt.Sprintf("%d-day", int(api.StatsWindow.Hours()/24))
	for _, tl := range res.Tools {
		if tl.Name == "get_server_type" && !strings.Contains(tl.Description, want) {
			t.Fatalf("description %q lacks %q", tl.Description, want)
		}
	}
}

func TestInstructions(t *testing.T) {
	f := newFixture(t, fixtureSpecs())
	in := f.cs.InitializeResult().Instructions
	for _, want := range []string{"ntfy", "email", "Telegram", "one call per provider", "truncated", "never ask for or relay a manage link", "creates nothing", "stale"} {
		if !strings.Contains(in, want) {
			t.Errorf("Instructions lack %q", want)
		}
	}
	info := f.cs.InitializeResult().ServerInfo
	eq(t, "serversnag", info.Name)
	eq(t, "ServerSnag", info.Title)
}

func TestGetAvailability(t *testing.T) {
	f := newFixture(t, fixtureSpecs(), withOVH)
	no := false
	get := func(args map[string]any) (out AvailabilityOut, raw []byte) {
		raw = f.ok(t, "get_availability", args, &out)
		return out, raw
	}
	out, raw := get(nil)
	eq(t, 1, len(out.Cells))
	eq(t, "cax21", out.Cells[0].ServerType)
	eq(t, 1, len(out.ServerTypes))
	eq(t, 1, len(out.Locations))
	// An agent reads the price as a person does, and what it includes.
	eq(t, "€4.49/mo", out.Cells[0].PriceLabel)
	eq(t, "4.4900000000000000", out.Cells[0].PriceMonthly)
	eq(t, "EUR", out.Currency)
	eq(t, "The price excludes VAT.", out.PriceNote)
	if out.Truncated || !strings.Contains(string(raw), `"truncated":false`) {
		t.Fatal("truncated must be present and false")
	}
	if out.Verdict.Headline == "" || out.CheckedAt == "" {
		t.Fatalf("verdict/checked_at missing: %+v", out)
	}
	out, _ = get(map[string]any{"only_available": no})
	eq(t, 3, len(out.Cells))
	eq(t, 2, len(out.ServerTypes))
	out, _ = get(map[string]any{"server_type": "CAX21"})
	eq(t, 1, len(out.Cells))
	out, _ = get(map[string]any{"server_type": "CAX21", "only_available": no})
	eq(t, 2, len(out.Cells))
	out, _ = get(map[string]any{"location": "nbg1"})
	eq(t, 0, len(out.Cells))
	eq(t, 0, len(out.ServerTypes))
	out, _ = get(map[string]any{"location": "nbg1", "only_available": no})
	eq(t, 1, len(out.Cells))
	out, _ = get(map[string]any{"location": "fsn1", "server_type": "cx23", "only_available": no})
	eq(t, 1, len(out.Cells))
	eq(t, "cx23", out.Cells[0].ServerType)
	out, _ = get(map[string]any{"provider": "hetzner"})
	eq(t, "hetzner", out.Provider)
	out, _ = get(map[string]any{"provider": "ovh"})
	eq(t, "ovh", out.Provider)
	eq(t, 1, len(out.Cells))

	if got := f.fails(t, "get_availability", map[string]any{"server_type": "nope"}); !strings.HasPrefix(got, httperr.MsgUnknownPair) {
		t.Fatalf("got %q", got)
	}
	if got := f.fails(t, "get_availability", map[string]any{"location": "zzz"}); !strings.HasPrefix(got, httperr.MsgUnknownPair) {
		t.Fatalf("got %q", got)
	}
}

// The board's groups are the site's; MCP's answer is the filtered cells, so
// it has no groups key at all.
func TestMCPGetAvailabilityHasNoGroups(t *testing.T) {
	f := newFixture(t, fixtureSpecs(), withOVH)
	for _, prov := range []string{"hetzner", "ovh"} {
		var out AvailabilityOut
		raw := f.ok(t, "get_availability", map[string]any{"provider": prov, "only_available": false}, &out)
		var m map[string]any
		noErr(t, json.Unmarshal(raw, &m))
		if _, has := m["groups"]; has {
			t.Fatalf("%s: groups in %s", prov, raw)
		}
		if _, has := m["provider_name"]; !has {
			t.Fatalf("%s: provider_name missing in %s", prov, raw)
		}
		if len(out.Cells) == 0 {
			t.Fatalf("%s: no cells", prov)
		}
		for _, c := range out.Cells {
			if c.State == "" {
				t.Errorf("%s: cell %+v has no state", prov, c)
			}
		}
	}
}

func TestGetAvailabilityProviderNotEnabled(t *testing.T) {
	f := newFixture(t, fixtureSpecs())
	eq(t, httperr.MsgUnknownProvider, f.fails(t, "get_availability", map[string]any{"provider": "ovh"}))
	eq(t, httperr.MsgUnknownProvider, f.fails(t, "get_server_type", map[string]any{"name": "cax21", "provider": "ovh"}))
}

func TestGetAvailabilityCapsAndSaysSo(t *testing.T) {
	always := func(int) bool { return true }
	cases := []struct {
		name      string
		specs     []cellSpec
		args      map[string]any
		cells     int
		truncated bool
		types     int
		locs      int
	}{
		{"350 available", manyCells("a", 350, always, "l"), nil, 300, true, 1, 300},
		{"exactly 300", manyCells("a", 300, always, "l"), nil, 300, false, 1, 300},
		{"filter before cap", append(manyCells("x", 310, always, "x"), manyCells("m", 40, always, "m")...), map[string]any{"server_type": "m"}, 40, false, 1, 40},
		{"sold out counted when asked", manyCells("a", 350, func(i int) bool { return i >= 120 }, "l"), map[string]any{"only_available": false}, 300, true, 1, 300},
		{"sold out dropped by default", manyCells("a", 350, func(i int) bool { return i >= 120 }, "l"), nil, 230, false, 1, 230},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, tc.specs)
			var out AvailabilityOut
			raw := f.ok(t, "get_availability", tc.args, &out)
			eq(t, tc.cells, len(out.Cells))
			eq(t, tc.truncated, out.Truncated)
			eq(t, tc.types, len(out.ServerTypes))
			eq(t, tc.locs, len(out.Locations))
			if !strings.Contains(string(raw), `"truncated":`) {
				t.Fatal("truncated key missing")
			}
		})
	}
}

func TestGetServerType(t *testing.T) {
	f := newFixture(t, fixtureSpecs())
	for _, name := range []string{"cax21", " Cax21 "} {
		var out api.ServerTypeResponse
		f.ok(t, "get_server_type", map[string]any{"name": name}, &out)
		eq(t, "cax21", out.ServerType.Name)
		eq(t, 2, len(out.Cells))
		eq(t, 1, len(out.Stats))
	}
	eq(t, httperr.MsgNotFound, f.fails(t, "get_server_type", map[string]any{"name": "nope"}))

	bad := newFixture(t, fixtureSpecs(), func(d *Deps) { d.Stats = fakeStats{err: errBoom} })
	got := bad.fails(t, "get_server_type", map[string]any{"name": "cax21"})
	eq(t, httperr.MsgInternal, got)
	if strings.Contains(got, "secret-db-detail") {
		t.Fatal("raw error leaked")
	}
}

func TestListProviders(t *testing.T) {
	f := newFixture(t, fixtureSpecs())
	var out api.ProvidersResponse
	f.ok(t, "list_providers", map[string]any{}, &out)
	eq(t, 1, len(out.Providers))
	eq(t, "hetzner", out.Providers[0].ID)
	eq(t, 2, out.Providers[0].ServerTypes)
}

func w(typ, loc string) map[string]any { return map[string]any{"server_type": typ, "location": loc} }

func alert(ch, target string, watches ...map[string]any) map[string]any {
	a := map[string]any{"channel": ch, "watches": watches}
	if target != "" {
		a["target"] = target
	}
	return a
}

func fragment(t *testing.T, url string) Draft {
	t.Helper()
	return fragmentAt(t, "https://serversnag.com/#setup=", url)
}

func fragmentAt(t *testing.T, prefix, url string) Draft {
	t.Helper()
	if !strings.HasPrefix(url, prefix) {
		t.Fatalf("url %q lacks prefix", url)
	}
	d, err := DecodeDraft(strings.TrimPrefix(url, prefix))
	noErr(t, err)
	return d
}

func TestPrepareAlertOK(t *testing.T) {
	f := newFixture(t, fixtureSpecs())
	one := []models.Watch{{Provider: "hetzner", ServerType: "cax21", Location: "fsn1"}}
	cases := []struct {
		name string
		in   map[string]any
		want Draft
	}{
		{"webhook kept", alert("webhook", "https://example.com/h", w("cax21", "fsn1")), Draft{V: 1, Channel: "webhook", Target: "https://example.com/h", Watches: one}},
		{"email normalised", alert("email", " You@Example.COM ", w("cax21", "fsn1")), Draft{V: 1, Channel: "email", Target: "you@example.com", Watches: one}},
		{"telegram drops target", alert("telegram", "123", w("cax21", "fsn1")), Draft{V: 1, Channel: "telegram", Watches: one}},
		{"webpush drops target", alert("webpush", "whatever", w("cax21", "fsn1")), Draft{V: 1, Channel: "webpush", Watches: one}},
		{"ntfy without target", alert("ntfy", "", w("cax21", "fsn1")), Draft{V: 1, Channel: "ntfy", Watches: one}},
		{"ntfy topic kept", alert("ntfy", "https://ntfy.sh/mytopic12345", w("cax21", "fsn1")), Draft{V: 1, Channel: "ntfy", Target: "https://ntfy.sh/mytopic12345", Watches: one}},
		// Six bytes each if HTML-escaped: 2000 of them would overflow the link.
		{"html characters fit", alert("webhook", htmlTarget, w("cax21", "fsn1")), Draft{V: 1, Channel: "webhook", Target: htmlTarget, Watches: one}},
		{"watches deduped", alert("ntfy", "", w("CAX21", " FSN1 "), map[string]any{"server_type": "cax21", "location": "fsn1", "provider": "hetzner"}), Draft{V: 1, Channel: "ntfy", Watches: one}},
		{"any location", alert("ntfy", "", w("cax21", "*")), Draft{V: 1, Channel: "ntfy", Watches: []models.Watch{{Provider: "hetzner", ServerType: "cax21", Location: "*"}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out PrepareAlertOut
			f.ok(t, "prepare_alert", tc.in, &out)
			eq(t, tc.want, fragment(t, out.URL))
		})
	}
}

// An OVHcloud alert opens OVHcloud's page, whose form holds its server types.
func TestPrepareAlertForAnotherProvider(t *testing.T) {
	f := newFixture(t, fixtureSpecs(), withOVH)
	var out PrepareAlertOut
	f.ok(t, "prepare_alert", alert("ntfy", "",
		map[string]any{"provider": " OVH ", "server_type": "24sk102", "location": "gra"},
		map[string]any{"provider": "ovh", "server_type": "24sk102", "location": "*"}), &out)
	eq(t, Draft{V: 1, Channel: "ntfy", Watches: []models.Watch{
		{Provider: "ovh", ServerType: "24sk102", Location: "gra"},
		{Provider: "ovh", ServerType: "24sk102", Location: "*"},
	}}, fragmentAt(t, "https://serversnag.com/ovh/#setup=", out.URL))
}

// One server sold under two plan codes: watching it anywhere watches both,
// and a watch on one place stays that plan code's.
func TestPrepareAlertEverywhereCoversEveryPlanCode(t *testing.T) {
	f := newFixture(t, fixtureSpecs(), func(d *Deps) {
		d.Adapters[ovh] = oneNameAdapter{}
		snap := snapOf(ovh, cellSpec{"24sk102", "gra", true}, cellSpec{"24sk102-sgp", "sgp", false}, cellSpec{"24sk202", "gra", true})
		d.Snapshot = func(provider.ID) availability.Snapshot { return snap }
	})
	ks := func(code, loc string) map[string]any {
		return map[string]any{"provider": "ovh", "server_type": code, "location": loc}
	}
	var out PrepareAlertOut
	f.ok(t, "prepare_alert", alert("ntfy", "", ks("24sk102-sgp", "*"), ks("24sk102", "gra"), ks("24sk102", "*")), &out)
	eq(t, []models.Watch{
		{Provider: "ovh", ServerType: "24sk102", Location: "*"},
		{Provider: "ovh", ServerType: "24sk102-sgp", Location: "*"},
		{Provider: "ovh", ServerType: "24sk102", Location: "gra"},
	}, fragmentAt(t, "https://serversnag.com/ovh/#setup=", out.URL).Watches)
	if !strings.Contains(out.Summary, "3 pairs") {
		t.Fatalf("summary %q", out.Summary)
	}
}

var htmlTarget = "https://e.example/?" + strings.Repeat("<", 2000)

func TestPrepareAlertRejects(t *testing.T) {
	var logs bytes.Buffer
	toLogs := func(d *Deps) { l := zerolog.New(&logs); d.Log = &l }
	f := newFixture(t, fixtureSpecs(), withOVH, toLogs)
	noSMTP := newFixture(t, fixtureSpecs(), func(d *Deps) { d.Cfg.SMTPHost = "" })
	good := w("cax21", "fsn1")
	ovhWatch := map[string]any{"provider": "ovh", "server_type": "24sk102", "location": "gra"}
	many := make([]map[string]any, 0, 51)
	for i := range 51 {
		many = append(many, w("cax21", strings.Repeat("a", i+1)))
	}
	// 50 pairs and a target of quotes, each JSON-escaped to two bytes: valid,
	// but too long for the link.
	board := newFixture(t, manyCells("cax21", 50, func(int) bool { return true }, "loc"), toLogs)
	fifty := make([]map[string]any, 0, 50)
	for i := range 50 {
		fifty = append(fifty, w("cax21", fmt.Sprintf("loc%03d", i)))
	}
	quotes := "https://e.example/?" + strings.Repeat(`"`, 2048-len("https://e.example/?"))
	cases := []struct {
		name string
		f    *fixture
		in   map[string]any
		want string
	}{
		{"unknown channel", f, alert("sms", "x", good), httperr.MsgChannelDisabled},
		{"disabled channel", noSMTP, alert("email", "a@b.co", good), httperr.MsgChannelDisabled},
		{"discord needs a target", f, alert("discord", "", good), httperr.MsgInvalidTarget},
		{"bad email", f, alert("email", "not-an-email", good), httperr.MsgInvalidTarget},
		{"http webhook", f, alert("webhook", "http://x", good), httperr.MsgInvalidTarget},
		{"unknown pair", f, alert("ntfy", "", w("nope", "fsn1")), httperr.MsgUnknownPair + " Call get_availability to see valid pairs."},
		{"no watches", f, alert("ntfy", ""), httperr.MsgNoWatches},
		{"too many", f, alert("ntfy", "", many...), httperr.MsgTooManyWatches},
		{"provider not tracked", newFixture(t, fixtureSpecs()), alert("ntfy", "", ovhWatch), httperr.MsgUnknownProvider},
		{"unknown provider", f, alert("ntfy", "", map[string]any{"provider": "nope", "server_type": "cax21", "location": "fsn1"}), httperr.MsgUnknownProvider},
		{"two providers in one link", f, alert("ntfy", "", good, ovhWatch), msgOneProvider},
		{"two providers, the other first", f, alert("ntfy", "", ovhWatch, map[string]any{"provider": "hetzner", "server_type": "cax21", "location": "fsn1"}), msgOneProvider},
		{"another provider's pair", f, alert("ntfy", "", map[string]any{"provider": "ovh", "server_type": "cax21", "location": "fsn1"}), httperr.MsgUnknownPair + " Call get_availability to see valid pairs."},
		// 2018 bytes in, 6018 once each "é" is percent-encoded: the site would refuse it.
		{"normalised target too long", f, alert("webhook", "https://e.example/"+strings.Repeat("é", 1000), good), httperr.MsgInvalidTarget},
		{"draft too large for the link", board, alert("webhook", quotes, fifty...), httperr.MsgInvalidTarget},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			eq(t, tc.want, tc.f.fails(t, "prepare_alert", tc.in))
		})
	}
	if logs.Len() != 0 {
		t.Fatalf("a refused draft logged: %s", logs.String())
	}
}

func TestPrepareAlertSummary(t *testing.T) {
	f := newFixture(t, fixtureSpecs())
	sum := func(in map[string]any) string {
		var out PrepareAlertOut
		f.ok(t, "prepare_alert", in, &out)
		return out.Summary
	}
	s := sum(alert("webhook", "https://example.com/secret/path", w("cax21", "fsn1")))
	if !strings.Contains(s, "example.com") || strings.Contains(s, "secret/path") {
		t.Fatalf("webhook summary %q", s)
	}
	s = sum(alert("discord", "https://discord.com/api/webhooks/123456/SECRETTOKEN_abcdefghijk", w("cax21", "fsn1")))
	if !strings.Contains(s, "discord.com") || strings.Contains(s, "SECRETTOKEN") {
		t.Fatalf("discord summary %q", s)
	}
	s = sum(alert("ntfy", "https://ntfy.sh/mytopic12345", w("cax21", "fsn1")))
	if !strings.Contains(s, " to ntfy.sh.") || strings.Contains(s, "mytopic12345") {
		t.Fatalf("ntfy summary %q", s)
	}
	if s := sum(alert("email", " You@Example.COM ", w("cax21", "fsn1"))); !strings.Contains(s, " to you@example.com.") {
		t.Fatalf("email summary %q", s)
	}
	for ch, in := range map[string]map[string]any{
		"webhook":  alert("webhook", "https://example.com/h", w("cax21", "fsn1"), w("cax21", "*")),
		"ntfy":     alert("ntfy", "", w("cax21", "fsn1"), w("cax21", "*")),
		"email":    alert("email", "a@b.co", w("cax21", "fsn1"), w("cax21", "*")),
		"telegram": alert("telegram", "", w("cax21", "fsn1"), w("cax21", "*")),
	} {
		s := sum(in)
		for _, want := range []string{ch, "2 pairs", "open the link", "review", `"Turn on alerts"`} {
			if !strings.Contains(s, want) {
				t.Errorf("%s summary %q lacks %q", ch, s, want)
			}
		}
		if strings.Contains(strings.ToLower(s), "manage") {
			t.Errorf("%s summary mentions manage: %q", ch, s)
		}
	}
	if !strings.Contains(sum(alert("ntfy", "", w("cax21", "fsn1"))), "1 pair.") {
		t.Error("singular pair")
	}
}

func TestPrepareAlertSummaryNamesAnIgnoredTarget(t *testing.T) {
	f := newFixture(t, fixtureSpecs())
	sum := func(in map[string]any) string {
		var out PrepareAlertOut
		f.ok(t, "prepare_alert", in, &out)
		return out.Summary
	}
	for _, ch := range []string{"telegram", "webpush"} {
		if s := sum(alert(ch, "123", w("cax21", "fsn1"))); !strings.Contains(s, "target ignored for "+ch) {
			t.Errorf("%s with target: %q", ch, s)
		}
		if s := sum(alert(ch, "", w("cax21", "fsn1"))); strings.Contains(s, "target ignored") {
			t.Errorf("%s without target: %q", ch, s)
		}
	}
	for _, in := range []map[string]any{alert("ntfy", "", w("cax21", "fsn1")), alert("ntfy", "https://ntfy.sh/mytopic12345", w("cax21", "fsn1")), alert("email", "a@b.co", w("cax21", "fsn1"))} {
		if s := sum(in); strings.Contains(s, "target ignored") {
			t.Errorf("%v: %q", in["channel"], s)
		}
	}
}

func TestPrepareAlertCreatesNothing(t *testing.T) {
	var got []string
	for f := range reflect.TypeFor[PrepareAlertOut]().Fields() {
		got = append(got, f.Name)
	}
	eq(t, []string{"URL", "Summary"}, got)
	// Deps carries nothing that writes: no subscription store, mailer or sender.
	for f := range reflect.TypeFor[Deps]().Fields() {
		if strings.Contains(f.Name, "Sub") || strings.Contains(f.Name, "Mail") || strings.Contains(f.Name, "Send") || strings.Contains(f.Name, "Store") {
			t.Errorf("Deps.%s can write", f.Name)
		}
	}
}

func TestGetAvailabilityStale(t *testing.T) {
	stale := func(d *Deps) {
		inner := d.Snapshot
		d.Snapshot = func(id provider.ID) availability.Snapshot {
			s := inner(id)
			s.FreshUntil = now.Add(-time.Second)
			return s
		}
	}
	f := newFixture(t, fixtureSpecs(), stale)
	var out AvailabilityOut
	raw := f.ok(t, "get_availability", nil, &out)
	if !out.Stale || !strings.Contains(string(raw), `"stale":true`) {
		t.Fatalf("stale missing: %s", raw)
	}
	eq(t, 1, len(out.Cells)) // the last known orderable cell is still listed
	var st api.ServerTypeResponse
	f.ok(t, "get_server_type", map[string]any{"name": "cax21"}, &st)
	if !st.Stale || st.CheckedAt == "" {
		t.Fatalf("get_server_type: stale %v checked_at %q", st.Stale, st.CheckedAt)
	}
}
