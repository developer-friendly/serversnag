package api

import (
	"fmt"
	"strings"
	"time"

	"github.com/developer-friendly/serversnag/internal/availability"
)

const comebackWindow = 10 * time.Minute

// Verdict writes the headline and detail for a snapshot.
func Verdict(s availability.Snapshot, now time.Time) VerdictBody {
	if s.CheckedAt.IsZero() {
		return VerdictBody{Headline: "Checking Hetzner now.", Detail: "The first check is under way."}
	}
	total, orderable := map[string]bool{}, map[string]bool{}
	var latest *availability.Cell
	for i := range s.Cells {
		c := &s.Cells[i]
		total[c.ServerType] = true
		if !c.Available {
			continue
		}
		orderable[c.ServerType] = true
		// A comeback needs a real fall first; a first-seen pair is a baseline.
		if !c.LastFellAt.IsZero() && now.Sub(c.ChangedAt) <= comebackWindow && (latest == nil || c.ChangedAt.After(latest.ChangedAt)) {
			latest = c
		}
	}
	n, m := len(orderable), len(total)
	ago := max(int(now.Sub(s.CheckedAt).Seconds()), 0)
	v := VerdictBody{Detail: fmt.Sprintf("Hetzner reports %d of %d server types orderable somewhere. Checked %ds ago.", n, m, ago)}
	switch {
	case latest != nil:
		v.Headline = fmt.Sprintf("%s is back in %s.", strings.ToUpper(latest.ServerType), cityOf(s, latest.Location))
	case n > 0:
		v.Headline = fmt.Sprintf("%d of %d server types are orderable right now.", n, m)
	default:
		v.Headline = "Nothing is orderable right now."
	}
	return v
}

func cityOf(s availability.Snapshot, loc string) string {
	for _, l := range s.Locations {
		if l.Name == loc && l.City != "" {
			return l.City
		}
	}
	return loc
}
