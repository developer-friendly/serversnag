package bot

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/goccy/go-json"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/notify/telegram"
	"github.com/developer-friendly/serversnag/internal/provider"
	"github.com/developer-friendly/serversnag/internal/provider/hetzner"
	"github.com/developer-friendly/serversnag/internal/provider/ovh"
	"github.com/developer-friendly/serversnag/internal/token"
)

type sent struct {
	ChatID      string `json:"chat_id"`
	Text        string `json:"text"`
	ReplyMarkup *struct {
		InlineKeyboard [][]telegram.Button `json:"inline_keyboard"`
	} `json:"reply_markup"`
}

// fakeTG is an in-memory Bot API: batches of updates, then empty long polls.
type fakeTG struct {
	mu      sync.Mutex
	batches [][]string // raw update JSON per getUpdates call
	fail    int        // number of getUpdates calls that answer 500
	offsets []string
	calls   []time.Time
	sent    []sent
}

func (f *fakeTG) RoundTrip(r *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	reply := func(status int, s string) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(s)), Request: r}, nil
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/sendMessage"):
		var m sent
		if err := json.Unmarshal(body, &m); err != nil {
			return reply(400, `{"ok":false}`)
		}
		f.sent = append(f.sent, m)
		return reply(200, `{"ok":true}`)
	case strings.HasSuffix(r.URL.Path, "/getUpdates"):
		f.calls = append(f.calls, time.Now())
		f.offsets = append(f.offsets, string(bytes.TrimSpace(body)))
		if f.fail > 0 {
			f.fail--
			return reply(500, `{"ok":false}`)
		}
		if len(f.batches) == 0 {
			f.mu.Unlock()
			time.Sleep(50 * time.Second) // long poll with nothing new
			f.mu.Lock()
			return reply(200, `{"ok":true,"result":[]}`)
		}
		b := f.batches[0]
		f.batches = f.batches[1:]
		return reply(200, `{"ok":true,"result":[`+strings.Join(b, ",")+`]}`)
	default:
		return reply(404, `{"ok":false}`)
	}
}

func upd(id int64, chat int64, text string) string {
	t, _ := json.Marshal(text)
	return fmt.Sprintf(`{"update_id":%d,"message":{"chat":{"id":%d},"text":%s}}`, id, chat, t)
}

type fakeStore struct {
	mu        sync.Mutex
	gotHash   string
	gotChat   int64
	destID    int64
	watched   []provider.ID
	activateE error
	deleted   int
}

func (s *fakeStore) ActivateTelegram(_ context.Context, verifyHash string, chatID int64, _ time.Time) (int64, []provider.ID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gotHash, s.gotChat = verifyHash, chatID
	return s.destID, s.watched, s.activateE
}

func (s *fakeStore) DeleteByTelegramChat(context.Context, int64) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.deleted, nil
}

var tok = token.NewDeriver("k")

func runBot(t *testing.T, tg *fakeTG, st *fakeStore, for_ time.Duration) {
	t.Helper()
	client := &http.Client{Transport: tg}
	api := telegram.NewAPI(client, client, "T", telegram.WithAPIBase("https://tg.test"))
	adapters := map[provider.ID]provider.Adapter{
		provider.Hetzner: hetzner.New(nil, logger.NopPtr()),
		provider.OVH:     ovh.New("", nil, logger.NopPtr()),
	}
	b := NewBot(api, st, adapters, tok, "https://serversnag.com", logger.NopPtr())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := b.Run(ctx); err != nil {
			t.Errorf("run: %v", err)
		}
	}()
	time.Sleep(for_)
	cancel()
	<-done
}

func TestStartActivates(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tg := &fakeTG{batches: [][]string{{upd(1, 55, "/start TOKEN")}}}
		st := &fakeStore{destID: 9, watched: []provider.ID{provider.Hetzner}}
		runBot(t, tg, st, time.Second)
		if st.gotHash != token.HashVerify("TOKEN") || st.gotChat != 55 {
			t.Fatalf("store got %q %d", st.gotHash, st.gotChat)
		}
		if len(tg.sent) != 1 {
			t.Fatalf("replies %+v", tg.sent)
		}
		m := tg.sent[0]
		if m.ChatID != "55" || m.Text != "You&#39;re set. I&#39;ll message you here within seconds when Hetzner reports one of your server types orderable." {
			t.Fatalf("reply %+v", m)
		}
		btn := m.ReplyMarkup.InlineKeyboard[0][0]
		if btn.Text != "Manage alerts" || btn.URL != "https://serversnag.com/manage/#t="+tok.Token(token.PurposeManage, 9) {
			t.Fatalf("button %+v", btn)
		}
	})
}

// The reply names the providers the chat watches, and promises "within
// seconds" only when every one of them is read that often.
func TestStartNamesWhatTheChatWatches(t *testing.T) {
	for _, c := range []struct {
		name    string
		watched []provider.ID
		want    string
	}{
		{"a watch stored without a provider is Hetzner's", []provider.ID{""}, "You're set. I'll message you here within seconds when Hetzner reports one of your server types orderable."},
		{"OVHcloud", []provider.ID{provider.OVH}, "You're set. I'll message you here when OVHcloud reports one of your servers orderable."},
		{"both", []provider.ID{provider.OVH, provider.Hetzner}, "You're set. I'll message you here when Hetzner or OVHcloud reports one of your servers orderable."},
		{"a provider no longer tracked", []provider.ID{"gone"}, "You're set. I'll message you here when the provider reports one of your servers orderable."},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tg := &fakeTG{batches: [][]string{{upd(1, 55, "/start TOKEN")}}}
				runBot(t, tg, &fakeStore{destID: 9, watched: c.watched}, time.Second)
				if len(tg.sent) != 1 || tg.sent[0].Text != html.EscapeString(c.want) {
					t.Fatalf("reply %+v, want %q", tg.sent, c.want)
				}
			})
		})
	}
}

func TestStartExpired(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tg := &fakeTG{batches: [][]string{{upd(1, 55, "/start OLD")}}}
		runBot(t, tg, &fakeStore{activateE: models.ErrNotFound}, time.Second)
		if len(tg.sent) != 1 || tg.sent[0].Text != "That link has expired. Start again at https://serversnag.com/" {
			t.Fatalf("reply %+v", tg.sent)
		}
	})
}

func TestStartWithoutToken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tg := &fakeTG{batches: [][]string{{upd(1, 55, "/start")}}}
		runBot(t, tg, &fakeStore{}, time.Second)
		if len(tg.sent) != 1 || tg.sent[0].Text != "Pick the server types you want at https://serversnag.com/ and choose Telegram." {
			t.Fatalf("reply %+v", tg.sent)
		}
	})
}

func TestStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tg := &fakeTG{batches: [][]string{{upd(1, 55, "/stop")}}}
		runBot(t, tg, &fakeStore{deleted: 2}, time.Second)
		if len(tg.sent) != 1 || tg.sent[0].Text != "Done. Alerts for this chat are off." {
			t.Fatalf("reply %+v", tg.sent)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		tg := &fakeTG{batches: [][]string{{upd(1, 55, "/stop@ServerSnagBot")}}}
		runBot(t, tg, &fakeStore{}, time.Second)
		if len(tg.sent) != 1 || tg.sent[0].Text != "This chat has no alerts." {
			t.Fatalf("reply %+v", tg.sent)
		}
	})
}

func TestOffsetAdvances(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tg := &fakeTG{batches: [][]string{{upd(41, 1, "hi"), upd(42, 1, "there")}}}
		runBot(t, tg, &fakeStore{}, time.Second)
		if len(tg.offsets) < 2 || !strings.Contains(tg.offsets[1], "offset=43") {
			t.Fatalf("offsets %v", tg.offsets)
		}
		if len(tg.sent) != 0 {
			t.Fatalf("plain messages must not get replies: %+v", tg.sent)
		}
	})
}

func TestPollErrorBacksOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		before := testutil.ToFloat64(pollErrors)
		tg := &fakeTG{fail: 1}
		start := time.Now()
		runBot(t, tg, &fakeStore{}, 6*time.Second)
		if len(tg.calls) < 2 || tg.calls[1].Sub(start) != 5*time.Second {
			t.Fatalf("calls %v", tg.calls)
		}
		if got := testutil.ToFloat64(pollErrors) - before; got != 1 {
			t.Fatalf("poll errors +%v", got)
		}
	})
}
