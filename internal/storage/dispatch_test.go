package storage

import (
	"context"
	"testing"
	"time"

	"github.com/developer-friendly/serversnag/internal/availability"
	"github.com/developer-friendly/serversnag/internal/db"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/provider"
)

func TestDispatchStore(t *testing.T) {
	sqlDB := openTest(t)
	q := db.New(sqlDB)
	ctx := context.Background()
	addDest(t, q, 1, "active", [2]string{"cax21", "*"})
	st := NewDispatchStore(sqlDB)

	dests, err := st.MatchDestinations(ctx, provider.Hetzner, "cax21", "fsn1")
	if err != nil || len(dests) != 1 || dests[0].ID != 1 || dests[0].Channel != notify.ChannelWebhook {
		t.Fatalf("match %+v %v", dests, err)
	}
	for want := 1; want <= 2; want++ {
		n, err := st.RecordFailure(ctx, 1, "failed")
		if err != nil || n != want {
			t.Fatalf("failure count %d %v, want %d", n, err, want)
		}
	}
	if err := st.ResetFailures(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if n, _ := st.RecordFailure(ctx, 1, "failed"); n != 1 {
		t.Fatalf("after reset count %d", n)
	}
	if err := st.Disable(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if dests, _ := st.MatchDestinations(ctx, provider.Hetzner, "cax21", "fsn1"); len(dests) != 0 {
		t.Fatal("disabled destination still matches")
	}

	now := time.Now().UTC()
	if err := st.RecordDeliveries(ctx, []models.Delivery{{DestinationID: 1, EventID: 9, Channel: "webhook", Status: "sent", DetectedAt: now.Add(-1500 * time.Millisecond), SentAt: now}}); err != nil {
		t.Fatal(err)
	}
	var latency int
	if err := sqlDB.QueryRow(`SELECT latency_ms FROM deliveries WHERE event_id = 9`).Scan(&latency); err != nil || latency != 1500 {
		t.Fatalf("latency %d %v", latency, err)
	}

	as := NewAvailabilityStore(sqlDB)
	p := availability.Pair{Provider: provider.Hetzner, ServerType: "cax21", Location: "fsn1"}
	if err := as.SaveChanges(ctx, []availability.Change{
		{EventID: 100, Pair: p, Available: true, At: now.Add(-90 * time.Second), Alert: true},
		{EventID: 101, Pair: p, Available: false, At: now.Add(-80 * time.Second)},
		{EventID: 102, Pair: p, Available: true, At: now.Add(-10 * time.Minute), Alert: true},
	}, nil, nil); err != nil {
		t.Fatal(err)
	}
	got, err := st.ListUndispatchedAlertEvents(ctx, now.Add(-2*time.Minute))
	if err != nil || len(got) != 1 || got[0].EventID != 100 || !got[0].Available || got[0].Pair != p {
		t.Fatalf("undispatched %+v %v", got, err)
	}
	if err := st.MarkEventDispatched(ctx, 100, now); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.ListUndispatchedAlertEvents(ctx, now.Add(-2*time.Minute)); len(got) != 0 {
		t.Fatalf("still undispatched %+v", got)
	}
}
