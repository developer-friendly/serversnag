package storage

import (
	"context"
	"testing"
	"time"
)

func TestEmailLimitPerAddressAndGlobal(t *testing.T) {
	sqlDB := openTest(t)
	ctx := context.Background()
	st := NewSubStore(sqlDB)
	now := time.Now()

	for i := 0; i < 3; i++ {
		if ok, err := st.ReserveEmailSend(ctx, "a", now, 3, 5); err != nil || !ok {
			t.Fatalf("send %d: %v %v", i+1, ok, err)
		}
	}
	if ok, err := st.ReserveEmailSend(ctx, "a", now, 3, 5); err != nil || ok {
		t.Fatalf("4th to one address allowed: %v %v", ok, err)
	}
	// The limit is in the database: a new store over the same file (a restart) sees it.
	if ok, err := NewSubStore(sqlDB).ReserveEmailSend(ctx, "a", now, 3, 5); err != nil || ok {
		t.Fatalf("limit lost across stores: %v %v", ok, err)
	}
	for i, key := range []string{"b", "c"} {
		if ok, err := st.ReserveEmailSend(ctx, key, now, 3, 5); err != nil || !ok {
			t.Fatalf("address %d: %v %v", i, ok, err)
		}
	}
	if ok, err := st.ReserveEmailSend(ctx, "d", now, 3, 5); err != nil || ok {
		t.Fatalf("global cap of 5 not enforced: %v %v", ok, err)
	}
	// A day later everything is forgotten and the old rows are pruned.
	later := now.Add(24*time.Hour + time.Second)
	if ok, err := st.ReserveEmailSend(ctx, "a", later, 3, 5); err != nil || !ok {
		t.Fatalf("window did not roll: %v %v", ok, err)
	}
	var n int
	if err := sqlDB.QueryRow(`SELECT COUNT(*) FROM email_sends`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("rows after prune %d %v", n, err)
	}
}
