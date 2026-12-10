package api

import (
	"os"
	"strings"
	"testing"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/provider"
	"github.com/developer-friendly/serversnag/internal/provider/ovh"
)

// TestLiveFold folds OVHcloud's real board once. It runs only when asked to
// (OVH_LIVE=1), never in CI. OVHcloud's catalogue changes, so it checks the
// folding rules and only logs the counts (74 plan codes in 43 rows on 9
// December 2026).
func TestLiveFold(t *testing.T) {
	if os.Getenv("OVH_LIVE") != "1" {
		t.Skip("set OVH_LIVE=1 to poll OVH's public API once")
	}
	a := ovh.New(ovh.DefaultBaseURL, []string{"kimsufi", "soyoustart", "rise"}, logger.NopPtr())
	obs, err := a.Observe(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s := availability.Snapshot{Provider: provider.OVH, Types: obs.Products, Locations: obs.Locations}
	placesOf := map[string][]string{}
	for _, o := range obs.Offers {
		s.Cells = append(s.Cells, availability.Cell{
			Pair:      availability.Pair{Provider: provider.OVH, ServerType: o.Product, Location: o.Location},
			Available: o.Available, Stock: o.Stock, LeadTime: o.LeadTime, PriceMonthly: o.PriceMonthly,
		})
		placesOf[o.Product] = append(placesOf[o.Product], o.Location)
	}

	groups := buildGroups(s, a, false)
	rowsOf := map[string]int{} // plan code → rows it is in
	rows, orderable, sys6 := 0, 0, false
	for _, g := range groups {
		t.Logf("%s: %d rows", g.ID, len(g.Rows))
		for _, r := range g.Rows {
			rows++
			if r.Orderable {
				orderable++
			}
			seen := map[string]string{}
			for _, code := range r.ServerTypes {
				rowsOf[code]++
				if code == "25sys06-v3" {
					sys6 = true
					if g.ID != "soyoustart" {
						t.Errorf("SYS-6 (25sys06-v3) is in group %q", g.ID)
					}
				}
				for _, l := range placesOf[code] {
					if other, ok := seen[l]; ok {
						t.Errorf("row %q has %s twice: %s and %s", r.Name, l, other, code)
					}
					seen[l] = code
				}
			}
		}
	}
	for code := range placesOf {
		if rowsOf[code] != 1 {
			t.Errorf("plan %s is in %d rows, want 1", code, rowsOf[code])
		}
	}
	if len(rowsOf) != len(placesOf) {
		t.Errorf("rows list %d plan codes, the cells %d", len(rowsOf), len(placesOf))
	}
	paris := 0
	for _, l := range s.Locations {
		if !strings.HasPrefix(l.Name, "eu-west-par-") {
			continue
		}
		paris++
		if l.City != "Paris" || l.Country != "FR" {
			t.Errorf("%s is in %q, %q", l.Name, l.City, l.Country)
		}
	}
	t.Logf("%d plans tracked, %d plan codes with a cell, %d rows in %d groups, %d orderable; SYS-6 on the board: %v; Paris zones: %d",
		len(obs.Products), len(placesOf), rows, len(groups), orderable, sys6, paris)
}
