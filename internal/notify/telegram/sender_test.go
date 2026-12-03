package telegram

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/notify/notifytest"
)

func newAPI(srv *notifytest.Server) *API {
	return NewAPI(srv.Client(), srv.Client(), "123:ABC", WithAPIBase(srv.URL))
}

func TestSendMessageShape(t *testing.T) {
	srv := notifytest.NewServer(t)
	srv.Body = `{"ok":true}`
	if err := NewSender(newAPI(srv)).Send(context.Background(), notify.Destination{Target: "-1001"}, notifytest.Alert); err != nil {
		t.Fatal(err)
	}
	r := srv.Last(t)
	if r.Path != "/bot123:ABC/sendMessage" {
		t.Fatalf("path %q", r.Path)
	}
	var got sendMessageRequest
	if err := json.Unmarshal(r.Body, &got); err != nil {
		t.Fatal(err)
	}
	if got.ChatID != "-1001" || got.ParseMode != "HTML" || !got.LinkPreview.IsDisabled {
		t.Fatalf("request %+v", got)
	}
	if !strings.HasPrefix(got.Text, "<b>CAX21 available in fsn1</b>\n4 vCPU Arm64") || !strings.Contains(got.Text, "<code>hcloud server create --type cax21") {
		t.Fatalf("text %q", got.Text)
	}
	row := got.ReplyMarkup.InlineKeyboard[0]
	if len(row) != 2 || row[0].Text != "Create in Hetzner Console" || row[1].Text != "Stop these alerts" || row[1].URL != notifytest.Alert.ManageURL {
		t.Fatalf("buttons %+v", row)
	}
}

func TestEscapesHTML(t *testing.T) {
	srv := notifytest.NewServer(t)
	srv.Body = `{"ok":true}`
	a := notifytest.Alert
	a.ServerType = "<x>&"
	if err := NewSender(newAPI(srv)).Send(context.Background(), notify.Destination{Target: "1"}, a); err != nil {
		t.Fatal(err)
	}
	var got sendMessageRequest
	if err := json.Unmarshal(srv.Last(t).Body, &got); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got.Text, "<X>") || !strings.Contains(got.Text, "&lt;X&gt;&amp;") {
		t.Fatalf("not escaped: %q", got.Text)
	}
}

func TestSendClassifies(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		body      string
		permanent bool
		config    bool
		after     time.Duration
	}{
		{"blocked", 403, `{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`, true, false, 0},
		{"chat not found", 400, `{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`, true, false, 0},
		{"bad token 401", 401, `{"ok":false,"error_code":401,"description":"Unauthorized"}`, false, true, 0},
		{"bad token 404", 404, `{"ok":false,"error_code":404,"description":"Not Found"}`, false, true, 0},
		{"flood", 429, `{"ok":false,"error_code":429,"parameters":{"retry_after":4}}`, false, false, 4 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := notifytest.NewServer(t)
			srv.Status, srv.Body = tt.status, tt.body
			err := NewSender(newAPI(srv)).Send(context.Background(), notify.Destination{Target: "1"}, notifytest.Alert)
			var re *notify.RetryableError
			switch {
			case tt.permanent:
				if !errors.Is(err, notify.ErrPermanent) {
					t.Fatalf("want permanent, got %v", err)
				}
			case tt.config:
				if !errors.Is(err, notify.ErrConfig) {
					t.Fatalf("want config, got %v", err)
				}
			default:
				if !errors.As(err, &re) || re.After != tt.after {
					t.Fatalf("want retryable after %v, got %v", tt.after, err)
				}
			}
			if err != nil && strings.Contains(err.Error(), "123:ABC") {
				t.Fatal("error leaks the bot token")
			}
		})
	}
}

func TestGetUpdatesParses(t *testing.T) {
	srv := notifytest.NewServer(t)
	srv.Body = `{"ok":true,"result":[{"update_id":7,"message":{"chat":{"id":-55},"text":"/start abc"}},{"update_id":8,"edited_message":{"chat":{"id":1}}}]}`
	ups, err := newAPI(srv).GetUpdates(context.Background(), 7, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(ups) != 2 || ups[0] != (Update{UpdateID: 7, ChatID: -55, Text: "/start abc"}) || ups[1].UpdateID != 8 || ups[1].Text != "" {
		t.Fatalf("updates %+v", ups)
	}
	if r := srv.Last(t); r.Path != "/bot123:ABC/getUpdates" {
		t.Fatalf("path %q", r.Path)
	}
}

type countingRT struct{ n atomic.Int32 }

func (c *countingRT) RoundTrip(r *http.Request) (*http.Response, error) {
	c.n.Add(1)
	return http.DefaultTransport.RoundTrip(r)
}

func TestGetUpdatesUsesPollClient(t *testing.T) {
	srv := notifytest.NewServer(t)
	srv.Body = `{"ok":true,"result":[]}`
	send, poll := &countingRT{}, &countingRT{}
	api := NewAPI(&http.Client{Transport: send}, &http.Client{Transport: poll}, "t", WithAPIBase(srv.URL))
	if _, err := api.GetUpdates(context.Background(), 0, 1); err != nil {
		t.Fatal(err)
	}
	if poll.n.Load() != 1 || send.n.Load() != 0 {
		t.Fatalf("poll %d send %d", poll.n.Load(), send.n.Load())
	}
}

func TestSendWithoutCommand(t *testing.T) {
	srv := notifytest.NewServer(t)
	srv.Body = `{"ok":true}`
	if err := NewSender(newAPI(srv)).Send(context.Background(), notify.Destination{Target: "-1001"}, notifytest.Bare); err != nil {
		t.Fatal(err)
	}
	body := string(srv.Last(t).Body)
	if strings.Contains(body, "code") {
		t.Fatalf("an empty command still makes a code element: %s", body)
	}
	if !strings.Contains(body, `"Order at Elsewhere"`) || !strings.Contains(body, "https://elsewhere.example/order/cax21") || strings.Contains(body, "Hetzner") {
		t.Fatalf("button: %s", body)
	}
}
