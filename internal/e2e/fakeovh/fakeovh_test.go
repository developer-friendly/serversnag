package fakeovh_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/e2e/fakeovh"
)

const (
	availabilityPath = "/dedicated/server/datacenter/availabilities"
	catalogPath      = "/order/catalog/public/eco?ovhSubsidiary=IE"
	// restockKS1London is KS-1's default configuration in London, sold out in the fixture.
	restockKS1London = "/restock?plan=24sk102&storage=softraid-2x2000sa&dc=lon"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("../../provider/ovh/testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func serve(t *testing.T) (*fakeovh.Server, string) {
	t.Helper()
	f := fakeovh.New(fixture(t, "catalog.json"), fixture(t, "availabilities.json"))
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv.URL
}

func do(t *testing.T, method, url string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Error(err)
		}
	}()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, body
}

// availabilityIn reads KS-1's default configuration in dc from an availability body.
func availabilityIn(t *testing.T, body []byte, dc string) string {
	t.Helper()
	var entries []struct {
		PlanCode    string `json:"planCode"`
		Storage     string `json:"storage"`
		Datacenters []struct {
			Availability string `json:"availability"`
			Datacenter   string `json:"datacenter"`
		} `json:"datacenters"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.PlanCode != "24sk102" || e.Storage != "softraid-2x2000sa" {
			continue
		}
		for _, d := range e.Datacenters {
			if d.Datacenter == dc {
				return d.Availability
			}
		}
	}
	t.Fatalf("no KS-1 default configuration in %s", dc)
	return ""
}

// The fake serves the fixtures at OVHcloud's two public endpoints and counts
// only those calls.
func TestServesBothEndpoints(t *testing.T) {
	f, url := serve(t)
	code, catalog := do(t, http.MethodGet, url+catalogPath)
	if code != http.StatusOK || !bytes.Equal(catalog, fixture(t, "catalog.json")) {
		t.Fatalf("catalog: %d, %d bytes", code, len(catalog))
	}
	code, availability := do(t, http.MethodGet, url+availabilityPath)
	if code != http.StatusOK || !bytes.Equal(availability, fixture(t, "availabilities.json")) {
		t.Fatalf("availability: %d, %d bytes", code, len(availability))
	}
	if code, _ := do(t, http.MethodGet, url+"/nope"); code != http.StatusNotFound {
		t.Fatalf("an unknown path: %d", code)
	}
	if n := f.Requests(); n != 2 {
		t.Fatalf("Requests() = %d, want 2", n)
	}
}

// A restock puts one sold-out cell in stock, once.
func TestRestockOverHTTP(t *testing.T) {
	f, url := serve(t)
	_, before := do(t, http.MethodGet, url+availabilityPath)
	if got := availabilityIn(t, before, "lon"); got != "unavailable" {
		t.Fatalf("the fixture has KS-1 %q in lon", got)
	}

	if code, body := do(t, http.MethodPost, url+restockKS1London); code != http.StatusNoContent {
		t.Fatalf("restock: %d %s", code, body)
	}
	_, after := do(t, http.MethodGet, url+availabilityPath)
	if got := availabilityIn(t, after, "lon"); got != "1H-high" {
		t.Fatalf("after a restock KS-1 is %q in lon", got)
	}
	// The other cells read as before.
	if got, want := availabilityIn(t, after, "bhs"), availabilityIn(t, before, "bhs"); got != want {
		t.Fatalf("a restock in lon changed bhs: %q, was %q", got, want)
	}
	if !strings.Contains(string(after), `"fqn":"24sk102.ram-32g-ecc-2133.softraid-2x2000sa"`) {
		t.Fatal("a restock dropped the fixture's other fields")
	}

	if code, _ := do(t, http.MethodPost, url+restockKS1London); code != http.StatusNotFound {
		t.Fatalf("a second restock of the same cell: %d, want 404", code)
	}
	if code, _ := do(t, http.MethodPost, url+"/restock?plan=24sk102&storage=softraid-2x2000sa"); code != http.StatusBadRequest {
		t.Fatalf("a restock without dc: %d, want 400", code)
	}
	if n := f.Requests(); n != 2 {
		t.Fatalf("Requests() = %d, want 2: restocks are not OVHcloud calls", n)
	}
}

// Restock reports a cell the fixture does not have sold out.
func TestRestockUnknownCell(t *testing.T) {
	f, _ := serve(t)
	if err := f.Restock("24sk102", "softraid-2x2000sa", "gra"); err == nil {
		t.Fatal("restocking a cell already in stock succeeded")
	}
	if err := f.Restock("nope", "softraid-2x2000sa", "lon"); err == nil {
		t.Fatal("restocking an unknown plan succeeded")
	}
	if err := f.Restock("24sk102", "softraid-2x2000sa", "lon"); err != nil {
		t.Fatal(err)
	}
}
