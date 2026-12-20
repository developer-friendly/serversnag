// Package mailer renders the MJML emails and sends them over SMTP.
package mailer

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"html/template"
	"time"

	"github.com/wneessen/go-mail"

	"github.com/developer-friendly/serversnag/internal/notify"
)

// Config is the SMTP relay and the sender details every email shows.
type Config struct {
	Host          string
	Port          int
	Username      string
	Password      string
	From          string
	ReplyTo       string // optional
	LegalName     string
	PostalAddress string
	SiteURL       string
}

// Mailer sends ServerSnag's three emails.
type Mailer struct {
	cfg       Config
	tlsPolicy mail.TLSPolicy
	timeout   time.Duration
	templates map[templateName]*template.Template
}

// Option configures a Mailer.
type Option func(*Mailer)

// WithTLSPolicy overrides the STARTTLS policy (default: mandatory). Tests use
// opportunistic against a plaintext fake.
func WithTLSPolicy(p mail.TLSPolicy) Option { return func(m *Mailer) { m.tlsPolicy = p } }

// New parses the embedded templates and checks the config.
func New(cfg Config, opts ...Option) (*Mailer, error) {
	if cfg.Host == "" || cfg.From == "" {
		return nil, errors.New("mailer: host and from are required")
	}
	tpls, err := parseTemplates()
	if err != nil {
		return nil, err
	}
	// A relay can take longer than go-mail's 15s default to answer the end of
	// DATA, and by then it has usually accepted the message: giving up early
	// sends the alert twice. RFC 5321 4.5.3.2.6 allows 10 minutes; 30s covers
	// slow relays and still fits the service's stop window (TimeoutStopSec).
	m := &Mailer{cfg: cfg, tlsPolicy: mail.TLSMandatory, timeout: 30 * time.Second, templates: tpls}
	for _, o := range opts {
		o(m)
	}
	return m, nil
}

// SendConfirm sends the double opt-in link.
// reports names who reports what: "Hetzner reports your server types orderable".
func (m *Mailer) SendConfirm(ctx context.Context, to, confirmURL, reports string) error {
	return m.send(ctx, to, "Confirm your ServerSnag alerts", tplConfirm, envelopeFor(m.cfg, "", "", confirmData{ConfirmURL: confirmURL, Reports: reports}))
}

// SendGoodbye confirms an unsubscribe.
func (m *Mailer) SendGoodbye(ctx context.Context, to string) error {
	return m.send(ctx, to, "Your ServerSnag alerts are off", tplGoodbye, envelopeFor(m.cfg, "", "", goodbyeData{}))
}

// SendAlert sends one availability alert with one-click unsubscribe.
func (m *Mailer) SendAlert(ctx context.Context, to string, a notify.Alert) error {
	return m.send(ctx, to, notify.Title(a), alertTemplate(a), envelopeFor(m.cfg, a.ManageURL, a.UnsubscribeURL, alertDataFor(a)))
}

func (m *Mailer) send(ctx context.Context, to, subject string, n templateName, env envelope) error {
	html, err := m.render(n, env)
	if err != nil {
		return err
	}
	msg := mail.NewMsg()
	if err := msg.From(m.cfg.From); err != nil {
		return fmt.Errorf("mailer: from: %w", err)
	}
	if m.cfg.ReplyTo != "" {
		if err := msg.ReplyTo(m.cfg.ReplyTo); err != nil {
			return fmt.Errorf("mailer: reply-to: %w", err)
		}
	}
	if err := msg.To(to); err != nil {
		return fmt.Errorf("%w: mailer: to", notify.ErrInvalidTarget)
	}
	msg.Subject(subject)
	msg.SetDate()
	msg.SetMessageID()
	applyHeaders(msg, env.UnsubscribeURL)
	msg.SetBodyString(mail.TypeTextPlain, htmlToText(html))
	msg.AddAlternativeString(mail.TypeTextHTML, html)

	client, err := mail.NewClient(m.cfg.Host,
		mail.WithPort(m.cfg.Port),
		mail.WithTLSPortPolicy(m.tlsPolicy),
		mail.WithTLSConfig(&tls.Config{ServerName: m.cfg.Host, MinVersion: tls.VersionTLS12}),
		mail.WithSMTPAuth(mail.SMTPAuthPlain),
		mail.WithUsername(m.cfg.Username),
		mail.WithPassword(m.cfg.Password),
		mail.WithTimeout(m.timeout),
	)
	if err != nil {
		return fmt.Errorf("mailer: client: %w", err)
	}
	// Delivered means the relay answered 250 to the end of DATA. A failure
	// after that, in the RSET or QUIT that follows, does not unsend the
	// message, and reporting it would have the alert retried and sent twice.
	if err := client.DialAndSendWithContext(ctx, msg); err != nil && !msg.IsDelivered() {
		return fmt.Errorf("mailer: send %s: %w", n, err)
	}
	return nil
}
