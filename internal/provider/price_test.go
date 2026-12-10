package provider

import "testing"

func TestPrices(t *testing.T) {
	eur, usd, chf, none := Prices{Currency: "EUR"}, Prices{Currency: "USD"}, Prices{Currency: "CHF"}, Prices{}
	for _, c := range []struct{ got, want string }{
		{eur.Format(5.99), "€5.99"}, {usd.Format(5.9), "$5.90"}, {chf.Format(1036.49), "1036.49 CHF"}, {none.Format(5.99), ""},
		{eur.Monthly("5.9900000000000000"), "€5.99/mo"}, {eur.Monthly("20.90"), "€20.90/mo"}, {usd.Monthly("17.49"), "$17.49/mo"},
		{eur.Monthly(""), ""}, {eur.Monthly("0"), ""}, {eur.Monthly("-1"), ""}, {eur.Monthly("NaN"), ""}, {eur.Monthly("abc"), ""},
		{none.Monthly("5.99"), ""},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
	if v, ok := ParsePrice("10.4900000000000000"); !ok || v != 10.49 {
		t.Errorf("ParsePrice = %v, %v", v, ok)
	}
	if _, ok := ParsePrice("+Inf"); ok {
		t.Error("ParsePrice accepts Inf")
	}
}
