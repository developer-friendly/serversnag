package export

import (
	"bytes"
	"flag"
	"os"
	"testing"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/api"
)

var update = flag.Bool("update", false, "rewrite golden files")

func TestExportGolden(t *testing.T) {
	raw, err := os.ReadFile("../../internal/hcloud/testdata/server_types.json")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := fromFile(raw)
	if err != nil {
		t.Fatal(err)
	}
	got, err := render(entries)
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.WriteFile("testdata/server-types.golden.json", got, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("testdata/server-types.golden.json")
	if err != nil {
		t.Fatalf("%v (run with -update)", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("export differs from golden; check and run with -update")
	}
	if entries[0].Name > entries[1].Name {
		t.Fatal("not sorted by name")
	}
	for _, e := range entries {
		if e.Name == "cax21" && (len(e.Locations) != 3 || e.Locations[0] != "fsn1" || e.Architecture != "arm") {
			t.Fatalf("cax21 %+v", e)
		}
	}
}

func TestFromAvailability(t *testing.T) {
	resp := api.AvailabilityResponse{BoardBody: api.BoardBody{
		ServerTypes: []api.ServerTypeBody{{Name: "cx23", Cores: 2}, {Name: "cax21", Cores: 4, Architecture: "arm"}},
		Cells: []api.CellBody{
			{ServerType: "cax21", Location: "nbg1"}, {ServerType: "cax21", Location: "fsn1"}, {ServerType: "cx23", Location: "hel1"},
		},
	}}
	b, _ := json.Marshal(resp)
	entries, err := fromAvailability(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Name != "cax21" || len(entries[0].Locations) != 2 || entries[0].Locations[0] != "fsn1" {
		t.Fatalf("entries %+v", entries)
	}
}

// An empty list (a restarted API, a Hetzner outage) must never overwrite the
// committed snapshot: the daily job would open a PR that drops every type page.
func TestRenderRefusesEmpty(t *testing.T) {
	if _, err := render(nil); err == nil {
		t.Fatal("rendered an empty server type list")
	}
}
