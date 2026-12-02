package storage

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/notify"
)

func TestSubStore(t *testing.T) {
	sqlDB := openTest(t)
	st := NewSubStore(sqlDB)
	ctx := context.Background()
	now := time.Now()
	w1 := []models.Watch{{ServerType: "cax21", Location: "fsn1"}}
	w2 := []models.Watch{{ServerType: "cx23", Location: "*"}}
	hash := notify.TargetHash(notify.ChannelWebhook, "https://example.com/h")

	id, err := st.CreateActive(ctx, notify.ChannelWebhook, "https://example.com/h", hash, "s1", w1)
	if err != nil {
		t.Fatalf("create %v", err)
	}
	// The same target again is its own subscription: nothing about an existing
	// one leaks to whoever submits the target, and nothing of it changes.
	id2, err := st.CreateActive(ctx, notify.ChannelWebhook, "https://example.com/h", hash, "s2", w2)
	if err != nil || id2 == id {
		t.Fatalf("second create %d %v", id2, err)
	}
	sub, err := st.Get(ctx, id)
	if err != nil || len(sub.Watches) != 1 || sub.Status != "active" || sub.Channel != "webhook" || sub.Secret != "s1" {
		t.Fatalf("get %+v %v", sub, err)
	}
	if n, err := st.CountForTarget(ctx, notify.ChannelWebhook, "https://sub.example.com:443/other"); err != nil || n != 2 {
		t.Fatalf("one host is capped as one party: %d %v", n, err)
	}
	if n, err := st.CountForTarget(ctx, notify.ChannelWebhook, "https://example.org/h"); err != nil || n != 0 {
		t.Fatalf("another host %d %v", n, err)
	}
	if err := st.Delete(ctx, id2); err != nil {
		t.Fatal(err)
	}

	// Targets without a host key (Discord, push, ntfy.sh topics) count by exact target.
	dTarget := "https://discord.com/api/webhooks/123456/abcDEF_ghi-jklmnopqrstuv"
	dHash := notify.TargetHash(notify.ChannelDiscord, dTarget)
	for i := 0; i < 3; i++ {
		if _, err := st.CreateActive(ctx, notify.ChannelDiscord, dTarget, dHash, "", w1); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := st.CountForTarget(ctx, notify.ChannelDiscord, dTarget); err != nil || n != 3 {
		t.Fatalf("discord duplicates %d %v", n, err)
	}
	other := "https://ntfy.sh/serversnag-abc"
	if n, err := st.CountForTarget(ctx, notify.ChannelNtfy, other); err != nil || n != 0 {
		t.Fatalf("other topic %d %v", n, err)
	}

	ehash := notify.TargetHash(notify.ChannelEmail, "you@example.com")
	pid, err := st.CreatePending(ctx, notify.ChannelEmail, "you@example.com", ehash, "vh", now.Add(time.Hour), w1)
	if err != nil {
		t.Fatal(err)
	}
	got, err := st.ConfirmEmail(ctx, "vh", now)
	if err != nil || got != pid {
		t.Fatalf("confirm %d %v", got, err)
	}
	if _, err := st.ConfirmEmail(ctx, "vh", now); !errors.Is(err, models.ErrNotFound) {
		t.Fatalf("reuse %v", err)
	}
	pid2, err := st.CreatePending(ctx, notify.ChannelEmail, "you@example.com", ehash, "vh2", now.Add(time.Hour), w2)
	if err != nil {
		t.Fatal(err)
	}
	got, err = st.ConfirmEmail(ctx, "vh2", now)
	if err != nil || got != pid {
		t.Fatalf("second confirm must merge into %d, got %d (pending %d) %v", pid, got, pid2, err)
	}
	if _, err := st.Get(ctx, pid2); !errors.Is(err, models.ErrNotFound) {
		t.Fatal("merged pending row still exists")
	}

	if err := st.ReplaceWatches(ctx, id, w1); err != nil {
		t.Fatal(err)
	}
	if err := st.SetPaused(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	sub, _ = st.Get(ctx, id)
	if len(sub.Watches) != 1 || sub.Status != "paused" {
		t.Fatalf("after edit %+v", sub)
	}
	if err := st.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := st.Delete(ctx, id); !errors.Is(err, models.ErrNotFound) {
		t.Fatalf("double delete %v", err)
	}
}

// Resuming a destination the dispatcher disabled starts it fresh: with the old
// fail count, the next single failure would disable it again.
func TestResumeDisabledResetsFailures(t *testing.T) {
	sqlDB := openTest(t)
	st, ds := NewSubStore(sqlDB), NewDispatchStore(sqlDB)
	ctx := context.Background()
	target := "https://ntfy.sh/serversnag-abc"
	id, err := st.CreateActive(ctx, notify.ChannelNtfy, target, notify.TargetHash(notify.ChannelNtfy, target), "", []models.Watch{{ServerType: "cax21", Location: "*"}})
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, err := ds.RecordFailure(ctx, id, "failed"); err != nil {
			t.Fatal(err)
		}
	}
	if err := ds.Disable(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := st.SetPaused(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if sub, _ := st.Get(ctx, id); sub.Status != "active" {
		t.Fatalf("status %q", sub.Status)
	}
	if n, err := ds.RecordFailure(ctx, id, "failed"); err != nil || n != 1 {
		t.Fatalf("fail count after resume %d %v", n, err)
	}
}
