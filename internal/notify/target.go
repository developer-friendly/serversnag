package notify

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/mail"
	"net/url"
	"regexp"
	"strings"

	"github.com/goccy/go-json"
	"golang.org/x/net/publicsuffix"
)

var (
	reDigits    = regexp.MustCompile(`^[0-9]{5,25}$`)
	reToken     = regexp.MustCompile(`^[A-Za-z0-9_-]{20,100}$`)
	reSlackPart = regexp.MustCompile(`^[A-Za-z0-9]{6,40}$`)
	reChatID    = regexp.MustCompile(`^-?[0-9]{1,20}$`)
	reTopic     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	reB64URL    = regexp.MustCompile(`^[A-Za-z0-9_=-]{1,512}$`)
)

// MaxTargetLen caps a raw target here and a normalised one in a setup draft,
// whose site parser refuses anything longer.
const MaxTargetLen = 2048

// PushHosts are the browser push services a web push endpoint may point at,
// plus any host ending in ".notify.windows.com".
var PushHosts = []string{"fcm.googleapis.com", "updates.push.services.mozilla.com", "web.push.apple.com"}

var discordHosts = map[string]bool{
	"discord.com": true, "discordapp.com": true,
	"canary.discord.com": true, "ptb.discord.com": true,
	"canary.discordapp.com": true, "ptb.discordapp.com": true,
}

// PushSubscription is the browser's PushSubscription JSON.
type PushSubscription struct {
	Endpoint string   `json:"endpoint"`
	Keys     PushKeys `json:"keys"`
}

// PushKeys are the subscription's encryption keys.
type PushKeys struct {
	P256dh string `json:"p256dh"`
	Auth   string `json:"auth"`
}

// NormalizeTarget validates user input for ch and returns its one canonical
// form, so the same target always dedupes.
func NormalizeTarget(ch Channel, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > MaxTargetLen {
		return "", ErrInvalidTarget
	}
	switch ch {
	case ChannelEmail:
		return normEmail(raw)
	case ChannelDiscord:
		return normDiscord(raw)
	case ChannelSlack:
		return normSlack(raw)
	case ChannelWebhook:
		return normWebhook(raw)
	case ChannelNtfy:
		return normNtfy(raw)
	case ChannelTelegram:
		if !reChatID.MatchString(raw) {
			return "", ErrInvalidTarget
		}
		return raw, nil
	case ChannelWebPush:
		return normPush(raw)
	default:
		return "", ErrInvalidTarget
	}
}

func normEmail(raw string) (string, error) {
	addr := strings.ToLower(raw)
	parsed, err := mail.ParseAddress(addr)
	if err != nil || parsed.Address != addr {
		return "", ErrInvalidTarget
	}
	at := strings.LastIndexByte(addr, '@')
	if at < 1 || !strings.Contains(addr[at+1:], ".") {
		return "", ErrInvalidTarget
	}
	return addr, nil
}

// httpsURL parses a user-supplied https URL. Only port 443 is reachable
// (explicit or default): a stranger's URL must not aim the server at other
// services. An explicit :443 is dropped so one target has one spelling.
func httpsURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" || strings.HasSuffix(raw, "#") {
		return nil, false
	}
	switch u.Port() {
	case "":
	case "443":
		u.Host = u.Hostname()
		if strings.Contains(u.Host, ":") {
			u.Host = "[" + u.Host + "]"
		}
	default:
		return nil, false
	}
	return u, true
}

func pathParts(u *url.URL) []string { return strings.Split(strings.Trim(u.Path, "/"), "/") }

func normDiscord(raw string) (string, error) {
	u, ok := httpsURL(raw)
	if !ok || !discordHosts[strings.ToLower(u.Hostname())] || u.Port() != "" {
		return "", ErrInvalidTarget
	}
	p := pathParts(u)
	if len(p) != 4 || p[0] != "api" || p[1] != "webhooks" || !reDigits.MatchString(p[2]) || !reToken.MatchString(p[3]) {
		return "", ErrInvalidTarget
	}
	return "https://discord.com/api/webhooks/" + p[2] + "/" + p[3], nil
}

func normSlack(raw string) (string, error) {
	u, ok := httpsURL(raw)
	if !ok || u.Host != "hooks.slack.com" {
		return "", ErrInvalidTarget
	}
	p := pathParts(u)
	if len(p) != 4 || p[0] != "services" {
		return "", ErrInvalidTarget
	}
	for _, part := range p[1:] {
		if !reSlackPart.MatchString(part) {
			return "", ErrInvalidTarget
		}
	}
	return "https://hooks.slack.com/services/" + p[1] + "/" + p[2] + "/" + p[3], nil
}

func normWebhook(raw string) (string, error) {
	u, ok := httpsURL(raw)
	if !ok {
		return "", ErrInvalidTarget
	}
	return u.String(), nil
}

func normNtfy(raw string) (string, error) {
	u, ok := httpsURL(raw)
	if !ok || u.RawQuery != "" {
		return "", ErrInvalidTarget
	}
	p := pathParts(u)
	if len(p) != 1 || !reTopic.MatchString(p[0]) {
		return "", ErrInvalidTarget
	}
	return "https://" + strings.ToLower(u.Host) + "/" + p[0], nil
}

func normPush(raw string) (string, error) {
	var sub PushSubscription
	if err := json.Unmarshal([]byte(raw), &sub); err != nil {
		return "", ErrInvalidTarget
	}
	u, ok := httpsURL(sub.Endpoint)
	if !ok || !pushHost(u.Hostname()) || !reB64URL.MatchString(sub.Keys.P256dh) || !reB64URL.MatchString(sub.Keys.Auth) {
		return "", ErrInvalidTarget
	}
	out, err := json.Marshal(sub)
	if err != nil {
		return "", ErrInvalidTarget
	}
	return string(out), nil
}

func pushHost(h string) bool {
	h = strings.ToLower(h)
	for _, ph := range PushHosts {
		if h == ph {
			return true
		}
	}
	return strings.HasSuffix(h, ".notify.windows.com")
}

// TargetHash identifies a normalized target for dedupe and per-target limits.
func TargetHash(ch Channel, normalized string) string {
	sum := sha256.Sum256([]byte(string(ch) + "|" + normalized))
	return hex.EncodeToString(sum[:])
}

// LimitKey folds Gmail aliases (dots, +suffix, googlemail.com) so per-address
// limits cannot be dodged; other addresses pass through.
func LimitKey(email string) string {
	addr := strings.ToLower(strings.TrimSpace(email))
	at := strings.LastIndexByte(addr, '@')
	if at < 0 {
		return addr
	}
	local, domain := addr[:at], addr[at+1:]
	if domain != "gmail.com" && domain != "googlemail.com" {
		return addr
	}
	if plus := strings.IndexByte(local, '+'); plus >= 0 {
		local = local[:plus]
	}
	return strings.ReplaceAll(local, ".", "") + "@gmail.com"
}

// HostKey returns the key a job or a destination count is capped by, or "" when uncapped: webhooks
// and self-hosted ntfy servers point wherever a stranger says. The key is the
// registrable domain (eTLD+1) or the IP, so subdomains, letter case and ports
// of one party share the cap.
func HostKey(ch Channel, target string) string {
	if ch != ChannelWebhook && ch != ChannelNtfy {
		return ""
	}
	u, err := url.Parse(target)
	if err != nil {
		return target
	}
	h := strings.ToLower(u.Hostname())
	if ch == ChannelNtfy && h == "ntfy.sh" {
		return ""
	}
	if net.ParseIP(h) != nil {
		return h
	}
	if d, err := publicsuffix.EffectiveTLDPlusOne(h); err == nil {
		return d
	}
	return h
}
