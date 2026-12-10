package storage

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/developer-friendly/serversnag/internal/db"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/provider"
)

func addPendingTelegram(t *testing.T, q *db.Queries, id int64, verifyHash string, expires time.Time, watches ...[2]string) {
	t.Helper()
	now := FormatTime(time.Now())
	exp := FormatTime(expires)
	if err := q.CreateDestination(context.Background(), db.CreateDestinationParams{
		ID: id, Channel: "telegram", Status: "pending", VerifyTokenHash: &verifyHash, VerifyExpiresAt: &exp,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	for _, w := range watches {
		if err := q.InsertWatch(context.Background(), db.InsertWatchParams{DestinationID: id, Provider: "hetzner", ServerType: w[0], Location: w[1]}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBotStoreActivateAndMerge(t *testing.T) {
	sqlDB := openTest(t)
	q := db.New(sqlDB)
	ctx := context.Background()
	st := NewBotStore(sqlDB)
	now := time.Now()

	addPendingTelegram(t, q, 1, "h1", now.Add(time.Hour), [2]string{"cax21", "fsn1"})
	id, watched, err := st.ActivateTelegram(ctx, "h1", 555, now)
	if err != nil || id != 1 || !slices.Equal(watched, []provider.ID{"hetzner"}) {
		t.Fatalf("activate %d %v %v", id, watched, err)
	}
	if _, _, err := st.ActivateTelegram(ctx, "h1", 555, now); !errors.Is(err, models.ErrNotFound) {
		t.Fatalf("reused token: %v", err)
	}

	addPendingTelegram(t, q, 2, "h2", now.Add(time.Hour), [2]string{"cx23", "*"})
	// The pending alert watches another provider: the chat now watches both.
	if err := q.InsertWatch(ctx, db.InsertWatchParams{DestinationID: 2, Provider: "ovh", ServerType: "ks-1", Location: "fra"}); err != nil {
		t.Fatal(err)
	}
	id, watched, err = st.ActivateTelegram(ctx, "h2", 555, now)
	slices.Sort(watched)
	if err != nil || id != 1 || !slices.Equal(watched, []provider.ID{"hetzner", "ovh"}) {
		t.Fatalf("same chat must merge into 1 and watch both providers, got %d %v %v", id, watched, err)
	}
	ws, err := q.ListWatches(ctx, 1)
	if err != nil || len(ws) != 3 {
		t.Fatalf("merged watches %+v %v", ws, err)
	}
	if _, err := q.GetDestination(ctx, 2); err == nil {
		t.Fatal("merged pending destination still exists")
	}

	addPendingTelegram(t, q, 3, "h3", now.Add(-time.Minute))
	if _, _, err := st.ActivateTelegram(ctx, "h3", 777, now); !errors.Is(err, models.ErrNotFound) {
		t.Fatalf("expired token: %v", err)
	}

	n, err := st.DeleteByTelegramChat(ctx, 555)
	if err != nil || n != 1 {
		t.Fatalf("delete %d %v", n, err)
	}
}

func TestVerifyTokensAreBoundToTheirChannel(t *testing.T) {
	sqlDB := openTest(t)
	q := db.New(sqlDB)
	ctx := context.Background()
	now := time.Now()

	// A pending email destination: its token must not bind a Telegram chat.
	emailHash, exp := "email-h", FormatTime(now.Add(time.Hour))
	if err := q.CreateDestination(ctx, db.CreateDestinationParams{
		ID: 10, Channel: "email", Target: "a@example.com", TargetHash: "t", Status: "pending",
		VerifyTokenHash: &emailHash, VerifyExpiresAt: &exp, CreatedAt: FormatTime(now), UpdatedAt: FormatTime(now),
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := NewBotStore(sqlDB).ActivateTelegram(ctx, emailHash, 42, now); !errors.Is(err, models.ErrNotFound) {
		t.Fatalf("email token activated a telegram chat: %v", err)
	}

	// And a pending Telegram destination's token must not confirm an email.
	addPendingTelegram(t, q, 11, "tg-h", now.Add(time.Hour))
	if _, err := NewSubStore(sqlDB).ConfirmEmail(ctx, "tg-h", now); !errors.Is(err, models.ErrNotFound) {
		t.Fatalf("telegram token confirmed an email: %v", err)
	}
	// Each token still works for its own channel.
	if _, err := NewSubStore(sqlDB).ConfirmEmail(ctx, emailHash, now); err != nil {
		t.Fatalf("email confirm: %v", err)
	}
	if _, _, err := NewBotStore(sqlDB).ActivateTelegram(ctx, "tg-h", 42, now); err != nil {
		t.Fatalf("telegram activate: %v", err)
	}
}
