package mailer

import (
	"context"
	"flag"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/wneessen/go-mail"

	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/testharness/smtpfake"
)

var update = flag.Bool("update", false, "rewrite golden files")

var sampleAlert = notify.Alert{
	EventID: 1, ServerType: "cax21", Location: "fsn1", Architecture: "arm", Cores: 4, MemoryGB: 8, DiskGB: 80,
	PriceMonthly: "4.49", DetectedAt: time.Date(2026, 11, 11, 14, 2, 7, 0, time.UTC),
	ManageURL:      "https://serversnag.com/manage/#t=MANAGE",
	UnsubscribeURL: "https://api.serversnag.com/api/v1/unsubscribe?t=UNSUB",
}

func testConfig(host string, port int) Config {
	return Config{
		Host: host, Port: port, Username: "user", Password: "pass",
		From: "ServerSnag <system@mail.serversnag.com>", ReplyTo: "support@serversnag.com", LegalName: "Example OÜ",
		PostalAddress: "Example street 1, 10130 Tallinn", SiteURL: "https://serversnag.com",
	}
}

func newTestMailer(t *testing.T, srv *smtpfake.Server) *Mailer {
	t.Helper()
	m, err := New(testConfig(srv.Host(), srv.Port()), WithTLSPolicy(mail.TLSOpportunistic))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := "testdata/" + name + ".golden.html"
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create)", err)
	}
	if string(want) != got {
		t.Fatalf("%s differs from golden; run with -update after checking the change", name)
	}
}

func TestRenderGolden(t *testing.T) {
	m, err := New(testConfig("localhost", 25))
	if err != nil {
		t.Fatal(err)
	}
	confirm, err := m.render(tplConfirm, envelopeFor(m.cfg, "", "", confirmData{ConfirmURL: "https://serversnag.com/confirm/#t=VERIFY"}))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "confirm", confirm)
	alert, err := m.render(tplAlert, envelopeFor(m.cfg, sampleAlert.ManageURL, sampleAlert.UnsubscribeURL, alertDataFor(sampleAlert)))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "alert", alert)
	bye, err := m.render(tplGoodbye, envelopeFor(m.cfg, "", "", goodbyeData{}))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "goodbye", bye)
	for _, want := range []string{"CAX21 available in fsn1", "hcloud server create --type cax21", "Example OÜ"} {
		if !strings.Contains(alert, want) {
			t.Errorf("alert missing %q", want)
		}
	}
	// The service tracks more than one provider: no email names one in its footer.
	for name, body := range map[string]string{"alert": alert, "confirm": confirm, "goodbye": bye} {
		if strings.Contains(strings.ToLower(body), "affiliated") {
			t.Errorf("%s still carries a provider disclaimer", name)
		}
	}
}

func TestSendAgainstFakeSMTP(t *testing.T) {
	srv := smtpfake.New(t)
	if err := newTestMailer(t, srv).SendConfirm(context.Background(), "you@example.com", "https://serversnag.com/confirm/#t=VERIFY"); err != nil {
		t.Fatal(err)
	}
	msgs := srv.Messages()
	if len(msgs) != 1 || !strings.Contains(msgs[0].From, "system@mail.serversnag.com") || !strings.Contains(msgs[0].To[0], "you@example.com") {
		t.Fatalf("envelope %+v", msgs)
	}
	body := string(msgs[0].Body)
	for _, want := range []string{
		"Subject: Confirm your ServerSnag alerts", "Auto-Submitted: auto-generated",
		`From: "ServerSnag" <system@mail.serversnag.com>`, "Reply-To: <support@serversnag.com>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("message missing %q", want)
		}
	}
	if strings.Contains(body, "List-Unsubscribe") {
		t.Error("confirmation must not carry List-Unsubscribe")
	}
}

func TestAlertHeaders(t *testing.T) {
	srv := smtpfake.New(t)
	if err := newTestMailer(t, srv).SendAlert(context.Background(), "you@example.com", sampleAlert); err != nil {
		t.Fatal(err)
	}
	// Unfold RFC 5322 folded header lines before matching.
	body := strings.ReplaceAll(string(srv.Messages()[0].Body), "\r\n ", " ")
	for _, want := range []string{
		"List-Unsubscribe: <https://api.serversnag.com/api/v1/unsubscribe?t=UNSUB>",
		"List-Unsubscribe-Post: List-Unsubscribe=One-Click",
		"Subject: CAX21 available in fsn1",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("alert missing %q", want)
		}
	}
}

func TestPlainTextPart(t *testing.T) {
	srv := smtpfake.New(t)
	if err := newTestMailer(t, srv).SendConfirm(context.Background(), "you@example.com", "https://serversnag.com/confirm/#t=VERIFY"); err != nil {
		t.Fatal(err)
	}
	body := string(srv.Messages()[0].Body)
	if !strings.Contains(body, "Content-Type: text/plain") || !strings.Contains(body, "Content-Type: text/html") {
		t.Fatal("want both text and html parts")
	}
}
