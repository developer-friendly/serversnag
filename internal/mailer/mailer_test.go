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
	EventID: 1, ServerType: "cax21", Location: "fsn1", Name: "CAX21", Specs: "4 vCPU Arm64 · 8 GB RAM · 80 GB disk",
	PriceMonthly: "4.49", DetectedAt: time.Date(2026, 11, 11, 14, 2, 7, 0, time.UTC),
	ManageURL:      "https://serversnag.com/manage/#t=MANAGE",
	UnsubscribeURL: "https://api.serversnag.com/api/v1/unsubscribe?t=UNSUB",
	Provider:       "hetzner", ProviderName: "Hetzner",
	OrderURL:   "https://console.hetzner.com/create/server?type=cax21&location=fsn1",
	OrderLabel: "Create in Hetzner Console",
	Command:    "hcloud server create --type cax21 --location fsn1 --image debian-13 --name snagged",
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
	confirm, err := m.render(tplConfirm, envelopeFor(m.cfg, "", "", confirmData{ConfirmURL: "https://serversnag.com/confirm/#t=VERIFY", Reports: "Hetzner reports your server types orderable"}))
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

// The confirmation names who reports what for the alert being confirmed, in
// the inbox preview and in the body.
func TestConfirmNamesWhatTheAlertWatches(t *testing.T) {
	m, err := New(testConfig("localhost", 25))
	if err != nil {
		t.Fatal(err)
	}
	body, err := m.render(tplConfirm, envelopeFor(m.cfg, "", "", confirmData{ConfirmURL: "https://serversnag.com/confirm/#t=VERIFY", Reports: "Hetzner or OVHcloud reports your servers orderable"}))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(body, "getting alerts when Hetzner or OVHcloud reports your servers orderable."); n != 2 {
		t.Errorf("the sentence appears %d times, want 2 (preview and body)", n)
	}
	if strings.Contains(body, "server types") {
		t.Error("the confirmation still says \"server types\"")
	}
}

func TestSendAgainstFakeSMTP(t *testing.T) {
	srv := smtpfake.New(t)
	if err := newTestMailer(t, srv).SendConfirm(context.Background(), "you@example.com", "https://serversnag.com/confirm/#t=VERIFY", "Hetzner reports your server types orderable"); err != nil {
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
	if err := newTestMailer(t, srv).SendConfirm(context.Background(), "you@example.com", "https://serversnag.com/confirm/#t=VERIFY", "Hetzner reports your server types orderable"); err != nil {
		t.Fatal(err)
	}
	body := string(srv.Messages()[0].Body)
	if !strings.Contains(body, "Content-Type: text/plain") || !strings.Contains(body, "Content-Type: text/html") {
		t.Fatal("want both text and html parts")
	}
}

// The alert email names the provider that reported the stock, links to its
// order page, and has no empty code box for a provider without a command.
func TestAlertFromAnotherProvider(t *testing.T) {
	m, err := New(testConfig("localhost", 25))
	if err != nil {
		t.Fatal(err)
	}
	a := sampleAlert
	a.Provider, a.ProviderName = "elsewhere", "Elsewhere"
	a.OrderURL, a.OrderLabel, a.Command = "https://elsewhere.example/order/cax21", "Order at Elsewhere", ""
	body, err := m.render(alertTemplate(a), envelopeFor(m.cfg, a.ManageURL, a.UnsubscribeURL, alertDataFor(a)))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "alert-bare", body)
	if alertTemplate(sampleAlert) != tplAlert {
		t.Error("an alert with a command must keep the template it always had")
	}
	for _, want := range []string{"Elsewhere reports CAX21 available in fsn1", "Elsewhere reports this type orderable", "> Order at Elsewhere </a>", `href="https://elsewhere.example/order/cax21"`} {
		if !strings.Contains(body, want) {
			t.Errorf("alert missing %q", want)
		}
	}
	for _, not := range []string{"Hetzner", "hcloud", `ss-code"`} {
		if strings.Contains(body, not) {
			t.Errorf("alert from another provider still contains %q", not)
		}
	}
}
