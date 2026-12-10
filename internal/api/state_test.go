package api

import (
	"testing"
	"time"

	"github.com/developer-friendly/serversnag/internal/provider"
)

func TestStateFor(t *testing.T) {
	tests := []struct {
		name      string
		available bool
		stock     provider.Stock
		leadTime  string
		stale     bool
		want      CellState
	}{
		{"hetzner available", true, "", "", false, StateInStock},
		{"available", true, provider.StockAvailable, "", false, StateInStock},
		{"available with lead time", true, provider.StockAvailable, "24H", false, StateInStock},
		{"low", true, provider.StockLow, "", false, StateLow},
		{"available, stock unknown", true, provider.StockUnknown, "", false, StateUnconfirmed},
		{"available wins over unavailable stock", true, provider.StockUnavailable, "", false, StateInStock},
		{"later", false, provider.StockUnavailable, "72H", false, StateLater},
		{"unknown", false, provider.StockUnknown, "", false, StateUnknown},
		{"sold out", false, provider.StockUnavailable, "", false, StateSoldOut},
		{"hetzner sold out", false, "", "", false, StateSoldOut},
		{"stale available", true, provider.StockAvailable, "", true, StateUnconfirmed},
		{"stale low", true, provider.StockLow, "", true, StateUnconfirmed},
		{"stale later keeps its state", false, provider.StockUnavailable, "72H", true, StateLater},
		{"stale sold out keeps its state", false, provider.StockUnavailable, "", true, StateSoldOut},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := stateFor(tt.available, tt.stock, tt.leadTime, tt.stale); got != tt.want {
				t.Fatalf("stateFor(%v, %q, %q, %v) = %q, want %q", tt.available, tt.stock, tt.leadTime, tt.stale, got, tt.want)
			}
		})
	}
}

// A stale board marks an available cell unconfirmed and keeps the last known
// available value; a live board marks it in stock.
func TestAvailabilityBodyStaleCellState(t *testing.T) {
	s := testSnapshot()
	if got := AvailabilityBody(s, hetznerAdapter, now).Cells[0]; got.State != StateInStock || !got.Available {
		t.Fatalf("live cell %+v", got)
	}
	s.FreshUntil = now.Add(-time.Second)
	body := AvailabilityBody(s, hetznerAdapter, now)
	if !body.Stale {
		t.Fatal("the snapshot is not stale")
	}
	if c := body.Cells[0]; c.State != StateUnconfirmed || !c.Available {
		t.Fatalf("stale available cell %+v", c)
	}
	if c := body.Cells[1]; c.State != StateSoldOut || c.Available {
		t.Fatalf("stale sold out cell %+v", c)
	}
	if c := CellBodyFor(s, hetznerAdapter, pair("cax21", "fsn1"), now); c.State != StateUnconfirmed {
		t.Fatalf("CellBodyFor on a stale board %+v", c)
	}
}
