package storage

import (
	"context"
	"testing"
	"time"

	"github.com/developer-friendly/serversnag/internal/db"
)

func TestJobsStore(t *testing.T) {
	sqlDB := openTest(t)
	q := db.New(sqlDB)
	ctx := context.Background()
	addDest(t, q, 1, "active")
	addDest(t, q, 2, "pending")
	st := NewJobsStore(sqlDB)
	n, err := st.DeleteUnverifiedBefore(ctx, time.Now().Add(time.Minute))
	if err != nil || n != 1 {
		t.Fatalf("unverified %d %v", n, err)
	}
	counts, err := st.CountDestinations(ctx)
	if err != nil || len(counts) != 1 || counts[0].Channel != "webhook" || counts[0].Status != "active" || counts[0].N != 1 {
		t.Fatalf("counts %+v %v", counts, err)
	}
	for _, f := range []func(context.Context, time.Time) (int64, error){st.PruneDeliveriesBefore, st.DeleteDisabledBefore, st.PruneEventsBefore, st.PruneAltchaUsed} {
		if _, err := f(ctx, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
}
