package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/developer-friendly/serversnag/internal/logger"
)

type fakeStore struct{ cutoffs map[string]time.Time }

func (f *fakeStore) rec(name string, t time.Time) (int64, error) {
	f.cutoffs[name] = t
	return 1, nil
}
func (f *fakeStore) PruneDeliveriesBefore(_ context.Context, t time.Time) (int64, error) {
	return f.rec("deliveries", t)
}
func (f *fakeStore) DeleteUnverifiedBefore(_ context.Context, t time.Time) (int64, error) {
	return f.rec("unverified", t)
}
func (f *fakeStore) DeleteDisabledBefore(_ context.Context, t time.Time) (int64, error) {
	return f.rec("disabled", t)
}
func (f *fakeStore) PruneEventsBefore(_ context.Context, t time.Time) (int64, error) {
	return f.rec("events", t)
}
func (f *fakeStore) PruneHistoryBefore(_ context.Context, t time.Time) (int64, error) {
	return f.rec("history", t)
}
func (f *fakeStore) PruneAltchaUsed(_ context.Context, t time.Time) (int64, error) {
	return f.rec("altcha", t)
}
func (f *fakeStore) CountDestinations(context.Context) ([]DestinationCount, error) {
	return []DestinationCount{{Channel: "telegram", Status: "active", N: 7}}, nil
}

func TestRunOnce(t *testing.T) {
	now := time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)
	f := &fakeStore{cutoffs: map[string]time.Time{}}
	RunOnce(context.Background(), f, now, logger.NopPtr())
	want := map[string]time.Time{
		"deliveries": now.Add(-30 * 24 * time.Hour),
		"unverified": now.Add(-24 * time.Hour),
		"disabled":   now.Add(-30 * 24 * time.Hour),
		"events":     now.Add(-3650 * 24 * time.Hour),
		"history":    now.Add(-3650 * 24 * time.Hour),
		"altcha":     now,
	}
	for k, v := range want {
		if !f.cutoffs[k].Equal(v) {
			t.Errorf("%s cutoff %v, want %v", k, f.cutoffs[k], v)
		}
	}
	if got := testutil.ToFloat64(destinations.WithLabelValues("telegram", "active")); got != 7 {
		t.Fatalf("destinations gauge %v", got)
	}
}
