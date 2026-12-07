package config

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/developer-friendly/serversnag/internal/provider"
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
		MCPRatePerMinute:    600,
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

func TestProviders(t *testing.T) {
	ids := func(ps []provider.ID) string {
		s := make([]string, len(ps))
		for i, p := range ps {
			s[i] = string(p)
		}
		return strings.Join(s, ",")
	}
	tests := []struct {
		name            string
		list            []string
		enabled, unknow string
		errs            []string
	}{
		{name: "unset is hetzner", list: nil, enabled: "hetzner"},
		{name: "hetzner", list: []string{"hetzner"}, enabled: "hetzner"},
		{name: "case and spaces are forgiven", list: []string{" Hetzner "}, enabled: "hetzner"},
		// An id a newer version would know: skipped, so that listing it early
		// (or rolling back after) cannot stop this version from starting.
		{name: "an unknown id is skipped", list: []string{"hetzner", "newcloud"}, enabled: "hetzner", unknow: "newcloud"},
		{name: "nothing known is refused", list: []string{"newcloud"}, unknow: "newcloud",
			errs: []string{"PROVIDERS names no provider this version knows (it knows: hetzner, ovh)"}},
		{name: "twice is refused", list: []string{"hetzner", "HETZNER"}, enabled: "hetzner",
			errs: []string{"PROVIDERS lists hetzner more than once"}},
		{name: "stray commas are nothing listed", list: []string{"", " "}, enabled: "hetzner"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := valid()
			c.Providers = tt.list
			enabled, unknown := c.EnabledProviders()
			if ids(enabled) != tt.enabled || ids(unknown) != tt.unknow {
				t.Fatalf("enabled %q unknown %q, want %q and %q", ids(enabled), ids(unknown), tt.enabled, tt.unknow)
			}
			got := c.Validate()
			if len(got) != len(tt.errs) {
				t.Fatalf("errors %q, want %q", got, tt.errs)
			}
			for _, w := range tt.errs {
				if !slices.Contains(got, w) {
					t.Errorf("missing %q in %q", w, got)
				}
			}
		})
	}
}

// Hetzner's token is needed only by an instance that tracks Hetzner.
func TestHetznerTokenOnlyWithHetzner(t *testing.T) {
	known = append(known, "newcloud")
	t.Cleanup(func() { known = known[:len(known)-1] })
	c := valid()
	c.HCloudToken = ""
	c.Providers = []string{"newcloud"}
	if got := c.Validate(); len(got) != 0 {
		t.Fatalf("without hetzner: %q", got)
	}
	c.Providers = []string{"newcloud", "hetzner"}
	if got := c.Validate(); !slices.Contains(got, "HCLOUD_TOKEN is required") {
		t.Fatalf("with hetzner: %q", got)
	}
}

func TestProvidersFromEnvironment(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if enabled, _ := c.EnabledProviders(); len(enabled) != 1 || enabled[0] != provider.Hetzner {
		t.Fatalf("PROVIDERS unset: %v", enabled)
	}
	t.Setenv("PROVIDERS", "hetzner, newcloud")
	if c, err = Load(); err != nil {
		t.Fatal(err)
	}
	if enabled, unknown := c.EnabledProviders(); len(enabled) != 1 || enabled[0] != provider.Hetzner || len(unknown) != 1 || unknown[0] != "newcloud" {
		t.Fatalf("PROVIDERS=hetzner, newcloud: enabled %v, unknown %v", enabled, unknown)
	}
}

// OVH is built in and off: nothing asks its API unless PROVIDERS says so.
func TestOVHOffByDefault(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Tracks(provider.OVH) || !c.Tracks(provider.Hetzner) {
		t.Fatalf("default providers: %v", c.Providers)
	}
	if c.OVHAPIBaseURL != "https://eu.api.ovh.com/v1" || c.OVHPollIntervalSeconds != 60 || strings.Join(c.OVHRanges, ",") != "kimsufi,soyoustart,rise" {
		t.Fatalf("OVH defaults: %q every %d s, ranges %v", c.OVHAPIBaseURL, c.OVHPollIntervalSeconds, c.OVHRanges)
	}
}

func TestOVHSettings(t *testing.T) {
	with := func(mutate func(*Config)) Config {
		c := valid()
		c.Providers = []string{"hetzner", "ovh"}
		c.OVHAPIBaseURL, c.OVHPollIntervalSeconds, c.OVHRanges = "https://eu.api.ovh.com/v1", 60, []string{"kimsufi", "rise"}
		mutate(&c)
		return c
	}
	tests := []struct {
		name   string
		mutate func(*Config)
		want   []string
	}{
		{"valid", func(*Config) {}, nil},
		{"ovh alone needs no hetzner token", func(c *Config) { c.Providers, c.HCloudToken = []string{"ovh"}, "" }, nil},
		{"plain http", func(c *Config) { c.OVHAPIBaseURL = "http://eu.api.ovh.com/v1" }, []string{"OVH_API_BASE_URL must be https"}},
		// Each poll downloads megabytes from someone else's public API.
		{"interval under half a minute", func(c *Config) { c.OVHPollIntervalSeconds = 29 }, []string{"OVH_POLL_INTERVAL_SECONDS must be 30-3600"}},
		{"interval too long", func(c *Config) { c.OVHPollIntervalSeconds = 3601 }, []string{"OVH_POLL_INTERVAL_SECONDS must be 30-3600"}},
		{"a local run may poll its fake faster", func(c *Config) {
			c.OVHPollIntervalSeconds, c.DevAllowPrivateTargets, c.SiteURL = 1, true, "http://localhost:4173"
		}, nil},
		{"ranges with spaces and capitals", func(c *Config) { c.OVHRanges = []string{" Rise", "kimsufi "} }, nil},
		{"no range", func(c *Config) { c.OVHRanges = nil }, []string{"OVH_RANGES must list at least one of kimsufi, soyoustart, rise"}},
		{"a range it does not track", func(c *Config) { c.OVHRanges = []string{"kimsufi", "advance"} }, []string{"OVH_RANGES: advance is not one of kimsufi, soyoustart, rise"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := with(tt.mutate)
			got := c.Validate()
			if len(got) != len(tt.want) {
				t.Fatalf("errors %q, want %q", got, tt.want)
			}
			for _, w := range tt.want {
				if !slices.Contains(got, w) {
					t.Errorf("missing %q in %q", w, got)
				}
			}
		})
	}
	// With OVH off, its settings are not judged: an old environment file
	// that never set them stays valid.
	c := valid()
	c.OVHAPIBaseURL, c.OVHPollIntervalSeconds, c.OVHRanges = "", 0, nil
	if got := c.Validate(); len(got) != 0 {
		t.Fatalf("OVH off: %q", got)
	}
}

func TestOVHRangesAreCleaned(t *testing.T) {
	c := valid()
	c.OVHRanges = []string{" Rise", "kimsufi "}
	if got := strings.Join(c.OVHRangeList(), ","); got != "rise,kimsufi" {
		t.Fatalf("ranges %q", got)
	}
}

func TestMCPDefaults(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.MCPEnabled() || c.MCPHost() != "" || c.MCPRatePerMinute != 600 {
		t.Fatalf("defaults: enabled %v, host %q, rate %d", c.MCPEnabled(), c.MCPHost(), c.MCPRatePerMinute)
	}
}

func TestMCPBaseURLValidation(t *testing.T) {
	cases := []struct {
		name, base, site, api string
		wantHost              string // when valid
		wantErr               bool
	}{
		{name: "plain", base: "https://mcp.serversnag.com", wantHost: "mcp.serversnag.com"},
		{name: "case and default port", base: "https://MCP.Serversnag.com:443/", wantHost: "mcp.serversnag.com"},
		{name: "localhost", base: "http://localhost:9000", wantHost: "localhost:9000"},
		{name: "default http port elided", base: "http://localhost:80", wantHost: "localhost"},
		{name: "two localhost ports", base: "http://localhost:9000", site: "http://localhost:8080", api: "http://localhost:8081", wantHost: "localhost:9000"},
		{name: "not https", base: "http://mcp.example.com", wantErr: true},
		{name: "path", base: "https://mcp.example.com/mcp", wantErr: true},
		{name: "query", base: "https://mcp.example.com?x=1", wantErr: true},
		{name: "same host as site", base: "https://serversnag.com", wantErr: true},
		{name: "same host as site, other case", base: "https://ServerSnag.com:443", wantErr: true},
		{name: "same host as api", base: "https://api.serversnag.com", wantErr: true},
		{name: "same localhost port as site", base: "http://localhost:8080", site: "http://localhost:8080", api: "http://localhost:8081", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := valid()
			c.MCPBaseURL = tc.base
			if tc.site != "" {
				c.SiteURL = tc.site
			}
			if tc.api != "" {
				c.APIBaseURL = tc.api
			}
			errs := c.Validate()
			if tc.wantErr {
				if !slices.ContainsFunc(errs, func(e string) bool { return strings.Contains(e, "MCP_BASE_URL") }) {
					t.Fatalf("want an MCP_BASE_URL error, got %v", errs)
				}
				return
			}
			if len(errs) != 0 {
				t.Fatalf("unexpected errors: %v", errs)
			}
			if !c.MCPEnabled() || c.MCPHost() != tc.wantHost {
				t.Fatalf("enabled %v, host %q, want %q", c.MCPEnabled(), c.MCPHost(), tc.wantHost)
			}
		})
	}
}

func TestMCPRateValidation(t *testing.T) {
	for rate, wantErr := range map[int]bool{0: true, -1: true, 1: false} {
		c := valid()
		c.MCPRatePerMinute = rate
		errs := c.Validate()
		got := slices.ContainsFunc(errs, func(e string) bool { return strings.Contains(e, "MCP_RATE_PER_MINUTE") })
		if got != wantErr {
			t.Errorf("rate %d: errors %v", rate, errs)
		}
	}
}

func TestColor(t *testing.T) {
	for _, tt := range []struct {
		name, noColor string
		want          bool
	}{
		{name: "unset", noColor: "", want: true},
		{name: "one", noColor: "1", want: false},
		{name: "any value", noColor: "yes", want: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("NO_COLOR", tt.noColor)
			c, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			if got := c.Color(); got != tt.want {
				t.Errorf("NO_COLOR=%q: Color() = %v, want %v", tt.noColor, got, tt.want)
			}
		})
	}
}
