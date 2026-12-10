package provider

import (
	"slices"
	"strings"
)

// Setup is how a message sent while an alert is set up names what the alert
// watches.
type Setup struct {
	// Who reports the stock: "Hetzner", "Hetzner or OVHcloud".
	Who string
	// Noun is what is watched: the providers' own word when they agree
	// ("server types"), "servers" when they differ.
	Noun string
	// Within is how soon an alert follows the stock (" within seconds"), with
	// its leading space; empty unless every provider promises the same.
	Within string
}

// SetupFor reads the wording of the providers an alert watches. An empty id is
// Hetzner's, as in a stored watch; an id that is not tracked is left out. Names
// come out in alphabetical order, whatever the order of ids.
func SetupFor(adapters map[ID]Adapter, ids []ID) Setup {
	var names, nouns, within []string
	for _, id := range ids {
		if id == "" {
			id = Hetzner
		}
		a, ok := adapters[id]
		if !ok || slices.Contains(names, a.Name()) {
			continue
		}
		w := a.Wording()
		names, nouns, within = append(names, a.Name()), append(nouns, w.Noun), append(within, w.Within)
	}
	if len(names) == 0 {
		return Setup{Who: "the provider", Noun: "servers"}
	}
	s := Setup{Noun: "servers"}
	if n := slices.Compact(slices.Sorted(slices.Values(nouns))); len(n) == 1 {
		s.Noun = n[0]
	}
	if w := slices.Compact(slices.Sorted(slices.Values(within))); len(w) == 1 && w[0] != "" {
		s.Within = " " + w[0]
	}
	slices.Sort(names)
	last := len(names) - 1
	s.Who = names[last]
	if last > 0 {
		s.Who = strings.Join(names[:last], ", ") + " or " + names[last]
	}
	return s
}

// Reports is the clause the set-up messages share: "Hetzner reports your
// server types orderable".
func (s Setup) Reports() string { return s.Who + " reports your " + s.Noun + " orderable" }
