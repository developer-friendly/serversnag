package email

import (
	"context"
	"errors"
	"testing"

	"github.com/wneessen/go-mail"

	"github.com/developer-friendly/serversnag/internal/mailer"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/notify/notifytest"
	"github.com/developer-friendly/serversnag/internal/testharness/smtpfake"
)

func newSender(t *testing.T, srv *smtpfake.Server) *Sender {
	t.Helper()
	m, err := mailer.New(mailer.Config{
		Host: srv.Host(), Port: srv.Port(), Username: "user", Password: "pass",
		From: "ServerSnag <system@mail.serversnag.com>", LegalName: "Example", PostalAddress: "Street 1", SiteURL: "https://serversnag.com",
	}, mailer.WithTLSPolicy(mail.TLSOpportunistic))
	if err != nil {
		t.Fatal(err)
	}
	return New(m)
}

func send(t *testing.T, mode smtpfake.FailureMode) error {
	t.Helper()
	srv := smtpfake.New(t)
	srv.FailNext(mode)
	return newSender(t, srv).Send(context.Background(), notify.Destination{Target: "you@example.com"}, notifytest.Alert)
}

func TestSendOK(t *testing.T) {
	if err := send(t, smtpfake.FailNone); err != nil {
		t.Fatal(err)
	}
}

func TestRCPT550IsPermanent(t *testing.T) {
	if err := send(t, smtpfake.FailRcptFail); !errors.Is(err, notify.ErrPermanent) {
		t.Fatalf("got %v", err)
	}
}

func TestAuth535IsConfig(t *testing.T) {
	if err := send(t, smtpfake.FailAuthFail); !errors.Is(err, notify.ErrConfig) {
		t.Fatalf("got %v", err)
	}
}

func TestRCPT450IsRetryable(t *testing.T) {
	var re *notify.RetryableError
	if err := send(t, smtpfake.FailRcptTemp); !errors.As(err, &re) {
		t.Fatalf("got %v", err)
	}
}

// The relay dropped the session before answering the end of DATA: no reply
// code, so nothing says our configuration is wrong, and the relay may even
// have the message. Retry.
func TestNoReplyIsRetryable(t *testing.T) {
	err := send(t, smtpfake.FailConnDrop)
	var re *notify.RetryableError
	if !errors.As(err, &re) || errors.Is(err, notify.ErrConfig) {
		t.Fatalf("got %v", err)
	}
}

// The relay accepted the alert and only the RSET after it failed: the alert
// went out, and a retry would send it twice.
func TestFailureAfterDeliveryIsSent(t *testing.T) {
	srv := smtpfake.New(t)
	srv.FailNext(smtpfake.FailRsetDrop)
	if err := newSender(t, srv).Send(context.Background(), notify.Destination{Target: "you@example.com"}, notifytest.Alert); err != nil {
		t.Fatalf("got %v", err)
	}
	if got := len(srv.Messages()); got != 1 {
		t.Fatalf("relay recorded %d messages, want 1", got)
	}
}
