// Package telegram talks to the Telegram Bot API: sending alerts and reading
// updates for the bot's /start handshake.
package telegram

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/notify"
)

const defaultBase = "https://api.telegram.org"

// API is a Telegram Bot API client. send is for messages (short timeout);
// poll is for getUpdates, which holds the connection for up to 50 s.
type API struct {
	send, poll *http.Client
	token      string
	base       string
}

// APIOption configures an API.
type APIOption func(*API)

// WithAPIBase points the client at another API root (tests, local fakes).
func WithAPIBase(u string) APIOption { return func(a *API) { a.base = strings.TrimRight(u, "/") } }

// NewAPI builds a client for the bot token.
func NewAPI(send, poll *http.Client, token string, opts ...APIOption) *API {
	a := &API{send: send, poll: poll, token: token, base: defaultBase}
	for _, o := range opts {
		o(a)
	}
	return a
}

// Button is an inline keyboard URL button.
type Button struct {
	Text string `json:"text"`
	URL  string `json:"url"`
}

// Update is the part of a Telegram update the bot reads.
type Update struct {
	UpdateID int64
	ChatID   int64
	Text     string
}

type sendMessageRequest struct {
	ChatID      string       `json:"chat_id"`
	Text        string       `json:"text"`
	ParseMode   string       `json:"parse_mode"`
	LinkPreview linkPreview  `json:"link_preview_options"`
	ReplyMarkup *replyMarkup `json:"reply_markup,omitempty"`
}

type linkPreview struct {
	IsDisabled bool `json:"is_disabled"`
}

type replyMarkup struct {
	InlineKeyboard [][]Button `json:"inline_keyboard"`
}

type apiResponse struct {
	OK          bool             `json:"ok"`
	Description string           `json:"description"`
	Parameters  *responseParams  `json:"parameters"`
	Result      []telegramUpdate `json:"result"`
}

type responseParams struct {
	RetryAfter int `json:"retry_after"`
}

type telegramUpdate struct {
	UpdateID int64            `json:"update_id"`
	Message  *telegramMessage `json:"message"`
}

type telegramMessage struct {
	Chat telegramChat `json:"chat"`
	Text string       `json:"text"`
}

type telegramChat struct {
	ID int64 `json:"id"`
}

func (a *API) method(name string) string { return a.base + "/bot" + a.token + "/" + name }

// SendMessage sends an HTML message with optional URL buttons on one row.
func (a *API) SendMessage(ctx context.Context, chatID, html string, buttons []Button) error {
	req := sendMessageRequest{ChatID: chatID, Text: html, ParseMode: "HTML", LinkPreview: linkPreview{IsDisabled: true}}
	if len(buttons) > 0 {
		req.ReplyMarkup = &replyMarkup{InlineKeyboard: [][]Button{buttons}}
	}
	body, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("telegram: encode: %w", err)
	}
	resp, err := notify.Post(ctx, a.send, a.method("sendMessage"), "application/json", body, nil)
	if err != nil {
		return err
	}
	return classify(resp)
}

// GetUpdates long-polls for messages after offset.
func (a *API) GetUpdates(ctx context.Context, offset int64, timeoutSec int) ([]Update, error) {
	q := url.Values{
		"offset":          {strconv.FormatInt(offset, 10)},
		"timeout":         {strconv.Itoa(timeoutSec)},
		"allowed_updates": {`["message"]`},
	}
	resp, err := notify.Post(ctx, a.poll, a.method("getUpdates"), "application/x-www-form-urlencoded", []byte(q.Encode()), nil)
	if err != nil {
		return nil, err
	}
	if err := classify(resp); err != nil {
		return nil, err
	}
	var r apiResponse
	if err := json.Unmarshal(resp.Body, &r); err != nil {
		return nil, fmt.Errorf("telegram: decode updates: %w", err)
	}
	out := make([]Update, 0, len(r.Result))
	for _, u := range r.Result {
		up := Update{UpdateID: u.UpdateID}
		if u.Message != nil {
			up.ChatID, up.Text = u.Message.Chat.ID, u.Message.Text
		}
		out = append(out, up)
	}
	return out, nil
}

// classify maps Bot API answers: a blocked bot or missing chat is permanent
// for that chat, a bad token is our fault, flood control is retryable.
func classify(resp *notify.Response) error {
	if resp.Status == http.StatusOK {
		return nil
	}
	var r apiResponse
	if err := json.Unmarshal(resp.Body, &r); err != nil {
		r = apiResponse{}
	}
	switch {
	case resp.Status == http.StatusForbidden:
		return fmt.Errorf("%w: telegram 403", notify.ErrPermanent)
	case resp.Status == http.StatusBadRequest && strings.Contains(strings.ToLower(r.Description), "chat not found"):
		return fmt.Errorf("%w: telegram chat not found", notify.ErrPermanent)
	case resp.Status == http.StatusUnauthorized || resp.Status == http.StatusNotFound:
		return fmt.Errorf("%w: telegram rejected the bot token (%d)", notify.ErrConfig, resp.Status)
	case resp.Status == http.StatusTooManyRequests:
		after := time.Duration(0)
		if r.Parameters != nil {
			after = time.Duration(r.Parameters.RetryAfter) * time.Second
		}
		return &notify.RetryableError{After: after, Reason: "telegram flood control", Throttled: true}
	case resp.Status >= 500:
		return &notify.RetryableError{Reason: "telegram " + strconv.Itoa(resp.Status)}
	default:
		return fmt.Errorf("telegram: status %d", resp.Status)
	}
}
