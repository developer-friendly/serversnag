package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-json"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/config"
	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/provider"
	"github.com/developer-friendly/serversnag/internal/provider/hetzner"
)

var now = time.Date(2026, 11, 11, 14, 0, 0, 0, time.UTC)

type cellSpec struct {
	typ, loc  string
	available bool
}

func cell(p provider.ID, typ, loc string, ok bool) availability.Cell {
	return availability.Cell{Pair: availability.Pair{Provider: p, ServerType: typ, Location: loc}, Available: ok, ChangedAt: now.Add(-time.Hour), PriceMonthly: "4.4900000000000000"}
}

// snapOf builds a Hetzner snapshot whose types and locations are those of its cells.
func snapOf(id provider.ID, specs ...cellSpec) availability.Snapshot {
	s := availability.Snapshot{Provider: id, CheckedAt: now.Add(-3 * time.Second), Cells: []availability.Cell{},
		Prices: provider.Prices{Currency: "EUR", Note: "The price excludes VAT."}}
	types, locs := map[string]bool{}, map[string]bool{}
	for _, c := range specs {
		s.Cells = append(s.Cells, cell(id, c.typ, c.loc, c.available))
		if !types[c.typ] {
			types[c.typ] = true
			s.Types = append(s.Types, provider.Product{Name: c.typ, Cores: 2, Architecture: "arm"})
		}
		if !locs[c.loc] {
			locs[c.loc] = true
			s.Locations = append(s.Locations, provider.Location{Name: c.loc, City: c.loc})
		}
	}
	return s
}

func fixtureSpecs() []cellSpec {
	return []cellSpec{{"cax21", "fsn1", true}, {"cax21", "nbg1", false}, {"cx23", "fsn1", false}}
}

type fakeStats struct{ err error }

func (f fakeStats) TypeStats(context.Context, provider.ID, string, time.Time) ([]models.LocationStats, error) {
	if f.err != nil {
		return nil, f.err
	}
	return []models.LocationStats{{Location: "fsn1", TimesOrderable: 3, MedianWindowMinutes: 4}}, nil
}

const ovh provider.ID = "ovh"

type ovhAdapter struct{}

func (ovhAdapter) ID() provider.ID            { return ovh }
func (ovhAdapter) Name() string               { return "OVH" }
func (ovhAdapter) OrderLabel() string         { return "Order" }
func (ovhAdapter) Command(_, _ string) string { return "" }
func (ovhAdapter) Wording() provider.Wording {
	return provider.Wording{Noun: "server types", One: "server type"}
}
func (ovhAdapter) ProductName(p provider.Product) string   { return strings.ToUpper(p.Name) }
func (ovhAdapter) Specs(p provider.Product, _ bool) string { return p.Name }
func (ovhAdapter) OrderURL(p, l string) string             { return "https://ovh.example/" + p + "/" + l }
func (ovhAdapter) Observe(context.Context) (provider.Observation, error) {
	return provider.Observation{}, nil
}

func testCfg() *config.Config {
	return &config.Config{SiteURL: "https://serversnag.com", SMTPHost: "smtp.example.com", TelegramBotToken: "t",
		TelegramBotUsername: "bot", VAPIDPublicKey: "k", VAPIDPrivateKey: "p", VAPIDSubject: "mailto:x@y.z", MCPRatePerMinute: 600}
}

type fixture struct {
	deps Deps
	cs   *sdk.ClientSession
}

// newFixture serves the specs as Hetzner's board (and an OVH one) through an in-memory client.
func newFixture(t *testing.T, specs []cellSpec, mutate ...func(*Deps)) *fixture {
	t.Helper()
	snaps := map[provider.ID]availability.Snapshot{
		provider.Hetzner: snapOf(provider.Hetzner, specs...),
		ovh:              snapOf(ovh, cellSpec{"24sk102", "gra", true}),
	}
	d := Deps{
		Snapshot: func(id provider.ID) availability.Snapshot { return snaps[id] },
		Adapters: map[provider.ID]provider.Adapter{provider.Hetzner: hetzner.New(nil, logger.NopPtr())},
		Stats:    fakeStats{}, Cfg: testCfg(), Now: func() time.Time { return now }, Log: logger.NopPtr(), Version: "test",
	}
	for _, m := range mutate {
		m(&d)
	}
	ct, st := sdk.NewInMemoryTransports()
	ctx := t.Context()
	ss, err := NewServer(d).Connect(ctx, st, nil)
	noErr(t, err)
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	noErr(t, err)
	t.Cleanup(func() { _ = cs.Close() })
	return &fixture{deps: d, cs: cs}
}

// oneNameAdapter sells one server under every plan code that shares a prefix:
// 24sk102 and 24sk102-sgp are both "24SK102".
type oneNameAdapter struct{ ovhAdapter }

func (oneNameAdapter) ProductName(p provider.Product) string {
	name, _, _ := strings.Cut(p.Name, "-")
	return strings.ToUpper(name)
}

func withOVH(d *Deps) { d.Adapters[ovh] = ovhAdapter{} }

// call runs a tool and returns the raw result.
func (f *fixture) call(t *testing.T, name string, args any) *sdk.CallToolResult {
	t.Helper()
	res, err := f.cs.CallTool(t.Context(), &sdk.CallToolParams{Name: name, Arguments: args})
	noErr(t, err)
	return res
}

// ok runs a tool that must succeed and decodes its structured content into out.
func (f *fixture) ok(t *testing.T, name string, args any, out any) []byte {
	t.Helper()
	res := f.call(t, name, args)
	if res.IsError {
		t.Fatalf("%s: tool error %q", name, errText(res))
	}
	raw, err := json.Marshal(res.StructuredContent)
	noErr(t, err)
	noErr(t, json.Unmarshal(raw, out))
	return raw
}

func errText(res *sdk.CallToolResult) string {
	var parts []string
	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// fails runs a tool that must report a tool error and returns its text.
func (f *fixture) fails(t *testing.T, name string, args any) string {
	t.Helper()
	res := f.call(t, name, args)
	if !res.IsError {
		t.Fatalf("%s %v: want a tool error, got %v", name, args, res.StructuredContent)
	}
	if len(res.Content) != 1 {
		t.Fatalf("want one content block, got %d", len(res.Content))
	}
	return errText(res)
}

func manyCells(typ string, n int, avail func(i int) bool, prefix string) []cellSpec {
	out := make([]cellSpec, n)
	for i := range out {
		out[i] = cellSpec{typ, fmt.Sprintf("%s%03d", prefix, i), avail(i)}
	}
	return out
}

var errBoom = errors.New("boom: secret-db-detail")
