// Package config loads and validates ServerSnag's environment configuration.
package config

import (
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"slices"
	"strings"

	"github.com/caarlos0/env/v11"

	"github.com/developer-friendly/serversnag/internal/provider"
)

// Config is every setting the service reads from the environment.
type Config struct {
	HTTPAddr     string `env:"HTTP_ADDR" envDefault:"127.0.0.1:8080"`
	DatabasePath string `env:"DATABASE_PATH" envDefault:"/var/lib/serversnag/serversnag.db"`
	// Providers are the providers to track, by id. See EnabledProviders.
	Providers           []string `env:"PROVIDERS" envDefault:"hetzner"`
	HCloudToken         string   `env:"HCLOUD_TOKEN"`
	HCloudAPIBaseURL    string   `env:"HCLOUD_API_BASE_URL" envDefault:"https://api.hetzner.cloud/v1"`
	PollIntervalSeconds int      `env:"POLL_INTERVAL_SECONDS" envDefault:"2"`

	// Read only while PROVIDERS lists ovh.
	OVHAPIBaseURL          string   `env:"OVH_API_BASE_URL" envDefault:"https://eu.api.ovh.com/v1"`
	OVHRanges              []string `env:"OVH_RANGES" envDefault:"kimsufi,soyoustart,rise"`
	OVHPollIntervalSeconds int      `env:"OVH_POLL_INTERVAL_SECONDS" envDefault:"60"`

	SiteURL    string `env:"SITE_URL"`
	APIBaseURL string `env:"API_BASE_URL"`

	// TrustCFConnectingIP makes the CF-Connecting-IP request header the
	// client address that rate limits count. Turn it on only where nothing but
	// Cloudflare can reach the server: anyone else could send the header and
	// pick the address they are counted under. Off, the socket address counts.
	TrustCFConnectingIP bool `env:"TRUST_CF_CONNECTING_IP"`

	// MCPBaseURL is the origin the MCP server answers on, e.g.
	// https://mcp.serversnag.com. Empty turns the MCP server off.
	MCPBaseURL string `env:"MCP_BASE_URL"`
	// MCPRatePerMinute bounds MCP requests per client per minute.
	MCPRatePerMinute int `env:"MCP_RATE_PER_MINUTE" envDefault:"600"`

	TelegramBotToken    string `env:"TELEGRAM_BOT_TOKEN"`
	TelegramBotUsername string `env:"TELEGRAM_BOT_USERNAME"`
	TelegramAPIBaseURL  string `env:"TELEGRAM_API_BASE_URL" envDefault:"https://api.telegram.org"`

	SMTPHost      string `env:"SMTP_HOST"`
	SMTPPort      int    `env:"SMTP_PORT" envDefault:"587"`
	SMTPTLSPolicy string `env:"SMTP_TLS_POLICY" envDefault:"mandatory"`
	SMTPUsername  string `env:"SMTP_USERNAME"`
	SMTPPassword  string `env:"SMTP_PASSWORD"`
	MailFrom      string `env:"MAIL_FROM"`
	// MailReplyTo is where a reply to any of our emails goes; empty leaves
	// replies going to MAIL_FROM.
	MailReplyTo string `env:"MAIL_REPLY_TO"`
	// The operator's legal name and postal address, printed in every email
	// footer. No default: a binary must not speak for someone else.
	LegalName     string `env:"LEGAL_NAME"`
	PostalAddress string `env:"POSTAL_ADDRESS"`

	VAPIDPublicKey  string `env:"VAPID_PUBLIC_KEY"`
	VAPIDPrivateKey string `env:"VAPID_PRIVATE_KEY"`
	VAPIDSubject    string `env:"VAPID_SUBJECT"`

	AltchaHMACKey string `env:"ALTCHA_HMAC_KEY"`
	TokenHMACKey  string `env:"TOKEN_HMAC_KEY"`

	// EmailDailyCap bounds the confirmation emails sent per rolling day, whoever asks.
	EmailDailyCap int `env:"EMAIL_DAILY_CAP" envDefault:"500"`

	LogLevel string `env:"LOG_LEVEL" envDefault:"info"`
	// NoColor follows no-color.org: any non-empty value turns colour off.
	NoColor string `env:"NO_COLOR"`

	// DevAllowPrivateTargets lets local end-to-end runs deliver to localhost
	// receivers. Validate refuses it unless SITE_URL is localhost.
	DevAllowPrivateTargets bool `env:"DEV_ALLOW_PRIVATE_TARGETS"`
}

const minKeyLen = 32

// known are the providers this version has an adapter for.
var known = []provider.ID{provider.Hetzner, provider.OVH}

// ovhRanges are the OVHcloud Eco ranges the adapter can track.
var ovhRanges = []string{"kimsufi", "soyoustart", "rise"}

// EnabledProviders splits PROVIDERS into the providers this version tracks,
// in the order listed, and the ids it does not know. Nothing listed means
// Hetzner. An unknown id is skipped, not refused: a newer version may know
// it, and listing it must not stop this one from starting after a rollback.
func (c *Config) EnabledProviders() (enabled, unknown []provider.ID) {
	for _, raw := range c.Providers {
		id := provider.ID(strings.ToLower(strings.TrimSpace(raw)))
		switch {
		case id == "":
		case !slices.Contains(known, id):
			unknown = append(unknown, id)
		case !slices.Contains(enabled, id):
			enabled = append(enabled, id)
		}
	}
	if len(enabled) == 0 && len(unknown) == 0 {
		enabled = []provider.ID{provider.Hetzner}
	}
	return enabled, unknown
}

// OVHRangeList is OVH_RANGES, trimmed and lowercased.
func (c *Config) OVHRangeList() []string {
	var out []string
	for _, r := range c.OVHRanges {
		if r = strings.ToLower(strings.TrimSpace(r)); r != "" {
			out = append(out, r)
		}
	}
	return out
}

// Tracks reports whether id is among the enabled providers.
func (c *Config) Tracks(id provider.ID) bool {
	enabled, _ := c.EnabledProviders()
	return slices.Contains(enabled, id)
}

// Load parses the environment. Call Validate on the result.
func Load() (*Config, error) {
	var c Config
	if err := env.Parse(&c); err != nil {
		return nil, fmt.Errorf("parse env: %w", err)
	}
	return &c, nil
}

// Validate returns every configuration problem at once.
func (c *Config) Validate() (errs []string) {
	if enabled, _ := c.EnabledProviders(); len(enabled) == 0 {
		names := make([]string, len(known))
		for i, id := range known {
			names[i] = string(id)
		}
		errs = append(errs, "PROVIDERS names no provider this version knows (it knows: "+strings.Join(names, ", ")+")")
	}
	seen := map[string]bool{}
	for _, raw := range c.Providers {
		id := strings.ToLower(strings.TrimSpace(raw))
		if id == "" {
			continue
		}
		if seen[id] {
			errs = append(errs, "PROVIDERS lists "+id+" more than once")
		}
		seen[id] = true
	}
	if c.Tracks(provider.Hetzner) && c.HCloudToken == "" {
		errs = append(errs, "HCLOUD_TOKEN is required")
	}
	if c.Tracks(provider.OVH) {
		if !secureURL(c.OVHAPIBaseURL) {
			errs = append(errs, "OVH_API_BASE_URL must be https")
		}
		// Each poll downloads megabytes from a public API with no published
		// limit. Only a local run against a fake may go faster.
		fastest := 30
		if c.DevAllowPrivateTargets {
			fastest = 1
		}
		if c.OVHPollIntervalSeconds < fastest || c.OVHPollIntervalSeconds > 3600 {
			errs = append(errs, "OVH_POLL_INTERVAL_SECONDS must be 30-3600")
		}
		if len(c.OVHRangeList()) == 0 {
			errs = append(errs, "OVH_RANGES must list at least one of "+strings.Join(ovhRanges, ", "))
		}
		for _, r := range c.OVHRangeList() {
			if !slices.Contains(ovhRanges, r) {
				errs = append(errs, "OVH_RANGES: "+r+" is not one of "+strings.Join(ovhRanges, ", "))
			}
		}
	}
	for _, k := range []struct{ name, val string }{
		{"ALTCHA_HMAC_KEY", c.AltchaHMACKey},
		{"TOKEN_HMAC_KEY", c.TokenHMACKey},
	} {
		if len(k.val) < minKeyLen {
			errs = append(errs, fmt.Sprintf("%s must be at least %d characters", k.name, minKeyLen))
		}
	}
	if c.PollIntervalSeconds < 1 || c.PollIntervalSeconds > 60 {
		errs = append(errs, "POLL_INTERVAL_SECONDS must be 1-60")
	}
	for _, u := range []struct{ name, val string }{
		{"SITE_URL", c.SiteURL},
		{"API_BASE_URL", c.APIBaseURL},
		{"HCLOUD_API_BASE_URL", c.HCloudAPIBaseURL},
		{"TELEGRAM_API_BASE_URL", c.TelegramAPIBaseURL},
	} {
		if !secureURL(u.val) {
			errs = append(errs, u.name+" must be https")
		}
	}
	vapidSet := countSet(c.VAPIDPublicKey, c.VAPIDPrivateKey, c.VAPIDSubject)
	if vapidSet != 0 && vapidSet != 3 {
		errs = append(errs, "VAPID_PUBLIC_KEY, VAPID_PRIVATE_KEY and VAPID_SUBJECT must be set together")
	}
	if countSet(c.TelegramBotToken, c.TelegramBotUsername) == 1 {
		errs = append(errs, "TELEGRAM_BOT_TOKEN and TELEGRAM_BOT_USERNAME must be set together")
	}
	if c.SMTPHost != "" {
		for _, r := range []struct{ name, val string }{
			{"MAIL_FROM", c.MailFrom},
			{"LEGAL_NAME", c.LegalName},
			{"POSTAL_ADDRESS", c.PostalAddress},
		} {
			if r.val == "" {
				errs = append(errs, r.name+" is required when SMTP_HOST is set")
			}
		}
		// A sender the relay cannot parse fails every send; say so at boot.
		for _, r := range []struct{ name, val string }{
			{"MAIL_FROM", c.MailFrom},
			{"MAIL_REPLY_TO", c.MailReplyTo},
		} {
			if _, err := mail.ParseAddress(r.val); r.val != "" && err != nil {
				errs = append(errs, r.name+" must be an email address, optionally with a display name")
			}
		}
	}
	if c.MCPBaseURL != "" {
		errs = append(errs, c.validateMCPBaseURL()...)
	}
	if c.MCPRatePerMinute < 1 {
		errs = append(errs, "MCP_RATE_PER_MINUTE must be at least 1")
	}
	if c.EmailDailyCap < 1 {
		errs = append(errs, "EMAIL_DAILY_CAP must be at least 1")
	}
	if c.SMTPTLSPolicy != "mandatory" && c.SMTPTLSPolicy != "opportunistic" {
		errs = append(errs, "SMTP_TLS_POLICY must be mandatory or opportunistic")
	}
	if c.DevAllowPrivateTargets && !localURL(c.SiteURL) {
		errs = append(errs, "DEV_ALLOW_PRIVATE_TARGETS is only allowed when SITE_URL is localhost")
	}
	return errs
}

// validateMCPBaseURL checks MCP_BASE_URL is a bare origin on a host of its own:
// the MCP server is routed by Host, so sharing one with the site or the API
// would make the routes ambiguous.
func (c *Config) validateMCPBaseURL() (errs []string) {
	if !secureURL(c.MCPBaseURL) {
		return []string{"MCP_BASE_URL must be https"}
	}
	u, err := url.Parse(c.MCPBaseURL)
	if err != nil {
		return []string{"MCP_BASE_URL must be a URL"}
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		errs = append(errs, "MCP_BASE_URL must be an origin only: no path, query or fragment")
	}
	host := hostPort(u)
	for _, o := range []struct{ name, val string }{
		{"SITE_URL", c.SiteURL},
		{"API_BASE_URL", c.APIBaseURL},
	} {
		if ou, err := url.Parse(o.val); err == nil && hostPort(ou) == host {
			errs = append(errs, "MCP_BASE_URL must not share a host with "+o.name)
		}
	}
	return errs
}

// hostPort is u's lowercased host, without a trailing dot, plus ":port" when
// the port is explicit and not the scheme's default.
func hostPort(u *url.URL) string {
	h := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	p := u.Port()
	if p == "" || (u.Scheme == "https" && p == "443") || (u.Scheme == "http" && p == "80") {
		return h
	}
	return net.JoinHostPort(h, p)
}

func localURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	h := u.Hostname()
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}

// MCPEnabled reports whether the MCP server is switched on.
func (c *Config) MCPEnabled() bool { return c.MCPBaseURL != "" }

// MCPHost is the host the MCP server answers on: lowercased, with ":port" only
// when the port is explicit and not the scheme's default. Empty when MCP is off.
func (c *Config) MCPHost() string {
	if !c.MCPEnabled() {
		return ""
	}
	u, err := url.Parse(c.MCPBaseURL)
	if err != nil {
		return ""
	}
	return hostPort(u)
}

// TelegramEnabled reports whether the Telegram channel has credentials.
func (c *Config) TelegramEnabled() bool {
	return c.TelegramBotToken != "" && c.TelegramBotUsername != ""
}

// Color reports whether logs may use colour: NO_COLOR unset or empty.
func (c *Config) Color() bool { return c.NoColor == "" }

// EmailEnabled reports whether the email channel has an SMTP host.
func (c *Config) EmailEnabled() bool { return c.SMTPHost != "" }

// PushEnabled reports whether web push has VAPID keys.
func (c *Config) PushEnabled() bool {
	return c.VAPIDPublicKey != "" && c.VAPIDPrivateKey != "" && c.VAPIDSubject != ""
}

// secureURL accepts https, and http only for loopback hosts used in local runs.
func secureURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch u.Scheme {
	case "https":
		return u.Host != ""
	case "http":
		h := u.Hostname()
		return h == "localhost" || h == "127.0.0.1" || h == "::1"
	default:
		return false
	}
}

func countSet(vals ...string) (n int) {
	for _, v := range vals {
		if v != "" {
			n++
		}
	}
	return n
}
