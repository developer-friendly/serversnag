package storage

import (
	"context"
	"testing"
	"time"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/provider"
)

func TestTypeStats(t *testing.T) {
	sqlDB := openTest(t)
	ctx := context.Background()
	as := NewAvailabilityStore(sqlDB)
	t0 := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	ev := func(id int64, loc string, avail bool, at time.Duration) availability.Change {
		return availability.Change{EventID: id, Pair: availability.Pair{Provider: provider.Hetzner, ServerType: "cax21", Location: loc}, Available: avail, At: t0.Add(at)}
	}
	if err := as.SaveChanges(ctx, []availability.Change{
		ev(1, "fsn1", true, 0), ev(2, "fsn1", false, 2*time.Minute),
		ev(3, "fsn1", true, time.Hour), ev(4, "fsn1", false, time.Hour+10*time.Minute),
		ev(5, "fsn1", true, 2*time.Hour), ev(6, "fsn1", false, 2*time.Hour+4*time.Minute),
		ev(7, "nbg1", true, 3*time.Hour), // still open
		{EventID: 8, Pair: availability.Pair{Provider: provider.Hetzner, ServerType: "cx23", Location: "fsn1"}, Available: true, At: t0},
	}, nil, nil); err != nil {
		t.Fatal(err)
	}
	stats, err := NewStatsStore(sqlDB).TypeStats(ctx, provider.Hetzner, "cax21", t0.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(stats) != 2 {
		t.Fatalf("stats %+v", stats)
	}
	if stats[0].Location != "fsn1" || stats[0].TimesOrderable != 3 || stats[0].MedianWindowMinutes != 4 {
		t.Fatalf("fsn1 %+v, want 3 times, median 4 min", stats[0])
	}
	if stats[1].Location != "nbg1" || stats[1].TimesOrderable != 1 || stats[1].MedianWindowMinutes != 0 {
		t.Fatalf("nbg1 %+v", stats[1])
	}
}
