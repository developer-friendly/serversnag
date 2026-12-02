package telegram

import (
	"context"
	"html"

	"github.com/developer-friendly/serversnag/internal/notify"
)

// Sender delivers alerts to Telegram chats.
type Sender struct{ api *API }

// NewSender builds a sender on api.
func NewSender(api *API) *Sender { return &Sender{api: api} }

// Send messages the chat in d.Target.
func (s *Sender) Send(ctx context.Context, d notify.Destination, a notify.Alert) error {
	text := "<b>" + html.EscapeString(notify.Title(a)) + "</b>\n" +
		html.EscapeString(notify.SpecsLine(a)) + "\n<code>" + html.EscapeString(notify.Command(a)) + "</code>"
	return s.api.SendMessage(ctx, d.Target, text, []Button{
		{Text: "Create in Hetzner Console", URL: notify.ConsoleURL(a)},
		{Text: "Stop these alerts", URL: a.ManageURL},
	})
}

// SendTest sends the verification message.
func (s *Sender) SendTest(ctx context.Context, d notify.Destination) error {
	return s.api.SendMessage(ctx, d.Target, html.EscapeString(notify.TestText), nil)
}
