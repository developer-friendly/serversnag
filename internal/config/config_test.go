package config

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func valid() Config {
	return Config{
		HTTPAddr:            "127.0.0.1:8080",
		DatabasePath:        "/tmp/x.db",
		HCloudToken:         "t",
		HCloudAPIBaseURL:    "https://api.hetzner.cloud/v1",
		PollIntervalSeconds: 2,
		SiteURL:             "https://serversnag.com",
		APIBaseURL:          "https://api.serversnag.com",
		TelegramAPIBaseURL:  "https://api.telegram.org",
		SMTPPort:            587,
		SMTPTLSPolicy:       "mandatory",
		AltchaHMACKey:       strings.Repeat("a", 32),
		TokenHMACKey:        strings.Repeat("b", 32),
		EmailDailyCap:       500,
		LogLevel:            "info",
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(c *Config)
		want   []string // each must appear among the errors
		count  int      // exact number of errors expected
	}{
		{name: "valid minimal", mutate: func(*Config) {}, count: 0},
		{name: "missing hcloud token", mutate: func(c *Config) { c.HCloudToken = "" }, want: []string{"HCLOUD_TOKEN is required"}, count: 1},
		{name: "short altcha key", mutate: func(c *Config) { c.AltchaHMACKey = strings.Repeat("a", 31) }, want: []string{"ALTCHA_HMAC_KEY must be at least 32 characters"}, count: 1},
		{name: "short token key", mutate: func(c *Config) { c.TokenHMACKey = "x" }, want: []string{"TOKEN_HMAC_KEY must be at least 32 characters"}, count: 1},
		{name: "poll zero", mutate: func(c *Config) { c.PollIntervalSeconds = 0 }, want: []string{"POLL_INTERVAL_SECONDS must be 1-60"}, count: 1},
		{name: "poll 61", mutate: func(c *Config) { c.PollIntervalSeconds = 61 }, want: []string{"POLL_INTERVAL_SECONDS must be 1-60"}, count: 1},
		{name: "site url http", mutate: func(c *Config) { c.SiteURL = "http://example.com" }, want: []string{"SITE_URL must be https"}, count: 1},
		{name: "site url http localhost ok", mutate: func(c *Config) { c.SiteURL = "http://localhost:5173" }, count: 0},
		{name: "partial vapid", mutate: func(c *Config) { c.VAPIDPublicKey = "k" }, want: []string{"VAPID_PUBLIC_KEY, VAPID_PRIVATE_KEY and VAPID_SUBJECT must be set together"}, count: 1},
		{name: "partial telegram", mutate: func(c *Config) { c.TelegramBotToken = "k" }, want: []string{"TELEGRAM_BOT_TOKEN and TELEGRAM_BOT_USERNAME must be set together"}, count: 1},
		{name: "smtp without sender details", mutate: func(c *Config) { c.SMTPHost = "smtp.example.com" }, want: []string{"MAIL_FROM is required when SMTP_HOST is set", "LEGAL_NAME is required when SMTP_HOST is set", "POSTAL_ADDRESS is required when SMTP_HOST is set"}, count: 3},
		{name: "unparseable sender and reply-to", mutate: func(c *Config) {
			c.SMTPHost, c.LegalName, c.PostalAddress = "smtp.example.com", "Example", "Street 1"
			c.MailFrom, c.MailReplyTo = "ServerSnag <not an address>", "nope"
		}, want: []string{"MAIL_FROM must be an email address, optionally with a display name", "MAIL_REPLY_TO must be an email address, optionally with a display name"}, count: 2},
		{name: "sender with display name and reply-to ok", mutate: func(c *Config) {
			c.SMTPHost, c.LegalName, c.PostalAddress = "smtp.example.com", "Example", "Street 1"
			c.MailFrom, c.MailReplyTo = "ServerSnag <system@mail.example.com>", "support@example.com"
		}, count: 0},
		{name: "dev private targets need localhost site", mutate: func(c *Config) { c.DevAllowPrivateTargets = true }, want: []string{"DEV_ALLOW_PRIVATE_TARGETS is only allowed when SITE_URL is localhost"}, count: 1},
		{name: "dev private targets on localhost ok", mutate: func(c *Config) { c.DevAllowPrivateTargets = true; c.SiteURL = "http://localhost:4173" }, count: 0},
		{name: "no daily email cap", mutate: func(c *Config) { c.EmailDailyCap = 0 }, want: []string{"EMAIL_DAILY_CAP must be at least 1"}, count: 1},
		{name: "bad smtp tls policy", mutate: func(c *Config) { c.SMTPTLSPolicy = "none" }, want: []string{"SMTP_TLS_POLICY must be mandatory or opportunistic"}, count: 1},
		{
			name: "accumulates four problems",
			mutate: func(c *Config) {
				c.HCloudToken = ""
				c.PollIntervalSeconds = 0
				c.SiteURL = "http://example.com"
				c.TokenHMACKey = ""
			},
			count: 4,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := valid()
			tt.mutate(&c)
			got := c.Validate()
			if len(got) != tt.count {
				t.Fatalf("got %d errors %q, want %d", len(got), got, tt.count)
			}
			for _, w := range tt.want {
				if !slices.Contains(got, w) {
					t.Errorf("missing %q in %q", w, got)
				}
			}
		})
	}
}

func TestChannelToggles(t *testing.T) {
	c := valid()
	if c.TelegramEnabled() || c.EmailEnabled() || c.PushEnabled() {
		t.Fatal("channels must be off without credentials")
	}
	c.TelegramBotToken, c.TelegramBotUsername = "t", "ServerSnagBot"
	c.SMTPHost = "smtp.example.com"
	c.VAPIDPublicKey, c.VAPIDPrivateKey, c.VAPIDSubject = "a", "b", "mailto:x@example.com"
	if !c.TelegramEnabled() || !c.EmailEnabled() || !c.PushEnabled() {
		t.Fatal("channels must be on with credentials")
	}
}

// An unconfigured binary must not speak for anyone: no operator, no site.
func TestNoOperatorDefaults(t *testing.T) {
	for _, k := range []string{"LEGAL_NAME", "POSTAL_ADDRESS", "SITE_URL", "API_BASE_URL"} {
		t.Setenv(k, "") // restores the original value after the test
		if err := os.Unsetenv(k); err != nil {
			t.Fatal(err)
		}
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.LegalName != "" || c.PostalAddress != "" || c.SiteURL != "" || c.APIBaseURL != "" {
		t.Fatalf("operator defaults survive: %+v", c)
	}
	c.SMTPHost, c.MailFrom = "smtp.example.com", "a@b.c"
	errs := strings.Join(c.Validate(), "\n")
	for _, want := range []string{
		"SITE_URL must be https", "API_BASE_URL must be https",
		"LEGAL_NAME is required when SMTP_HOST is set", "POSTAL_ADDRESS is required when SMTP_HOST is set",
	} {
		if !strings.Contains(errs, want) {
			t.Errorf("missing %q in:\n%s", want, errs)
		}
	}
}
