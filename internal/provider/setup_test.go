package provider_test

import (
	"testing"

	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/provider"
	"github.com/developer-friendly/serversnag/internal/provider/hetzner"
	"github.com/developer-friendly/serversnag/internal/provider/ovh"
)

func TestSetupFor(t *testing.T) {
	adapters := map[provider.ID]provider.Adapter{
		provider.Hetzner: hetzner.New(nil, logger.NopPtr()),
		provider.OVH:     ovh.New("", nil, logger.NopPtr()),
	}
	for _, c := range []struct {
		name            string
		ids             []provider.ID
		reports, within string
	}{
		// What every alert said before a second provider: these words must not move.
		{"Hetzner", []provider.ID{provider.Hetzner}, "Hetzner reports your server types orderable", " within seconds"},
		{"a watch stored without a provider is Hetzner's", []provider.ID{"", provider.Hetzner}, "Hetzner reports your server types orderable", " within seconds"},
		{"OVHcloud", []provider.ID{provider.OVH, provider.OVH}, "OVHcloud reports your servers orderable", ""},
		{"both, in either order", []provider.ID{provider.OVH, provider.Hetzner}, "Hetzner or OVHcloud reports your servers orderable", ""},
		{"a provider no longer tracked is left out", []provider.ID{"gone", provider.OVH}, "OVHcloud reports your servers orderable", ""},
		{"none tracked", []provider.ID{"gone"}, "the provider reports your servers orderable", ""},
		{"no watches", nil, "the provider reports your servers orderable", ""},
	} {
		s := provider.SetupFor(adapters, c.ids)
		if s.Reports() != c.reports || s.Within != c.within {
			t.Errorf("%s: %q, within %q; want %q, within %q", c.name, s.Reports(), s.Within, c.reports, c.within)
		}
	}
}
