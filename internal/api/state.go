package api

import "github.com/developer-friendly/serversnag/internal/provider"

// CellState says in one word what a cell of the board is, so the site never
// combines available, stock and lead time itself.
type CellState string

// The states a cell can be in.
const (
	// StateInStock: orderable now, plenty left.
	StateInStock CellState = "in_stock"
	// StateLow: orderable now, little left.
	StateLow CellState = "low"
	// StateUnconfirmed: reported orderable, but the provider did not say how
	// much is left or the board is stale.
	StateUnconfirmed CellState = "unconfirmed"
	// StateLater: not orderable now, deliverable after a lead time.
	StateLater CellState = "later"
	// StateUnknown: not orderable as far as known, but the provider did not say it is sold out.
	StateUnknown CellState = "unknown"
	// StateSoldOut: not orderable.
	StateSoldOut CellState = "sold_out"
)

// stateFor names a cell's state. A stale board cannot vouch for an available
// cell, so it reads unconfirmed whatever its stock; a cell that is not
// available keeps its state.
func stateFor(available bool, stock provider.Stock, leadTime string, stale bool) CellState {
	if available {
		if stale {
			return StateUnconfirmed
		}
		switch stock {
		case provider.StockLow:
			return StateLow
		case provider.StockUnknown:
			return StateUnconfirmed
		case provider.StockAvailable, provider.StockUnavailable:
			return StateInStock
		default:
			return StateInStock
		}
	}
	switch {
	case leadTime != "":
		return StateLater
	case stock == provider.StockUnknown:
		return StateUnknown
	default:
		return StateSoldOut
	}
}
