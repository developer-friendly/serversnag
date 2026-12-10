package provider

import (
	"fmt"
	"math"
	"strconv"
)

// Prices says what a provider's prices mean. It is the only place a price is
// parsed or written out. The JSON names are how it is saved with the
// catalogue: never rename one.
type Prices struct {
	// Currency is the ISO 4217 code every price is in ("EUR"), empty while
	// the provider has not said: a price is then never written out.
	Currency string `json:"currency"`
	// Note says what the price includes ("The price excludes VAT."), empty
	// when there is nothing to say.
	Note string `json:"note"`
}

// ParsePrice reads a price as a provider gives it. An empty, unparsable, zero
// or negative one is none.
func ParsePrice(s string) (float64, bool) {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0, false
	}
	return v, true
}

// Format writes v out: "€5.99", "$5.99", "5.99 CHF". Empty when the currency
// is unknown: no symbol is ever guessed.
func (p Prices) Format(v float64) string {
	switch p.Currency {
	case "":
		return ""
	case "EUR":
		return fmt.Sprintf("€%.2f", v)
	case "USD":
		return fmt.Sprintf("$%.2f", v)
	default:
		return fmt.Sprintf("%.2f %s", v, p.Currency)
	}
}

// Monthly writes a monthly price out: "€5.99/mo". Empty when s is no price or
// the currency is unknown.
func (p Prices) Monthly(s string) string {
	v, ok := ParsePrice(s)
	if !ok || p.Currency == "" {
		return ""
	}
	return p.Format(v) + "/mo"
}
