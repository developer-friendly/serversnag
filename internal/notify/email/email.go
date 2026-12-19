// Package email adapts the mailer to the dispatcher's Sender.
package email

import (
	"context"
	"errors"
	"net/textproto"

	"github.com/wneessen/go-mail"

	"github.com/developer-friendly/serversnag/internal/mailer"
	"github.com/developer-friendly/serversnag/internal/notify"
)

// Sender delivers alert emails.
type Sender struct{ m *mailer.Mailer }

// New wraps m.
func New(m *mailer.Mailer) *Sender { return &Sender{m: m} }

// Send emails the alert to d.Target.
func (s *Sender) Send(ctx context.Context, d notify.Destination, a notify.Alert) error {
	return Classify(s.m.SendAlert(ctx, d.Target, a))
}

// Classify maps SMTP failures: a permanent RCPT rejection means the address
// is dead; any other permanent failure (AUTH, MAIL FROM, DATA) is our
// configuration; temporary failures and dial errors are retryable.
func Classify(err error) error {
	if err == nil {
		return nil
	}
	var se *mail.SendError
	if errors.As(err, &se) {
		switch {
		case se.IsTemp():
			return &notify.RetryableError{Reason: "smtp temporary"}
		// No reply code: the session timed out or dropped (go-mail sets
		// ErrorCode only from a server reply). Nothing says our configuration
		// is wrong, and a relay that went quiet at the end of DATA may have
		// the message. The sender, recipient and 8BITMIME checks are local, so
		// they stay configuration errors.
		case se.ErrorCode() == 0 && se.Reason != mail.ErrGetSender &&
			se.Reason != mail.ErrGetRcpts && se.Reason != mail.ErrNoUnencoded:
			return &notify.RetryableError{Reason: "smtp no reply"}
		case se.Reason == mail.ErrSMTPRcptTo:
			return errors.Join(notify.ErrPermanent, err)
		default:
			return errors.Join(notify.ErrConfig, err)
		}
	}
	var te *textproto.Error
	if errors.As(err, &te) {
		switch {
		case te.Code >= 500 && te.Code < 600:
			return errors.Join(notify.ErrConfig, err)
		default:
			return &notify.RetryableError{Reason: "smtp temporary"}
		}
	}
	return &notify.RetryableError{Reason: "smtp unreachable"}
}
