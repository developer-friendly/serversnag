package storage

import (
	"context"
	"testing"
	"time"

	"github.com/developer-friendly/serversnag/internal/db"
)

func TestAltchaStoreMarkUsed(t *testing.T) {
	sqlDB := openTest(t)
	st := NewAltchaStore(sqlDB)
	ctx := context.Background()
	exp := time.Now().Add(10 * time.Minute)
	fresh, err := st.MarkUsed(ctx, "sig1", exp)
	if err != nil || !fresh {
		t.Fatalf("first use %v %v", fresh, err)
	}
	fresh, err = st.MarkUsed(ctx, "sig1", exp)
	if err != nil || fresh {
		t.Fatalf("replay must not be fresh: %v %v", fresh, err)
	}
	if _, err := st.MarkUsed(ctx, "old", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	n, err := db.New(sqlDB).PruneAltchaUsed(ctx, FormatTime(time.Now()))
	if err != nil || n != 1 {
		t.Fatalf("pruned %d %v", n, err)
	}
}
