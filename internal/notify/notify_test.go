package notify

import (
	"errors"
	"strings"
	"testing"
	"time"
)

var sample = Alert{
	EventID: 1, ServerType: "cax21", Location: "fsn1", City: "Falkenstein", Name: "CAX21",
	Specs: "4 vCPU Arm64 · 8 GB RAM · 80 GB disk", Price: "€4.49/mo",
	DetectedAt: time.Date(2026, 11, 11, 14, 2, 7, 0, time.UTC),
}

func TestFormat(t *testing.T) {
	if got := Title(sample); got != "CAX21 available in fsn1" {
		t.Errorf("Title = %q", got)
	}
	if got := SpecsLine(sample); got != "4 vCPU Arm64 · 8 GB RAM · 80 GB disk · €4.49/mo · seen 14:02:07 UTC" {
		t.Errorf("SpecsLine = %q", got)
	}
	// An offer that is orderable but not delivered at once says so.
	later := sample
	later.LeadTime = "24H"
	if got := SpecsLine(later); got != "4 vCPU Arm64 · 8 GB RAM · 80 GB disk · €4.49/mo · delivery in 24H · seen 14:02:07 UTC" {
		t.Errorf("SpecsLine with a lead time = %q", got)
	}
	x86 := sample
	x86.Specs, x86.Price = "4 vCPU x86 · 8 GB RAM · 80 GB disk", ""
	if got := SpecsLine(x86); got != "4 vCPU x86 · 8 GB RAM · 80 GB disk · seen 14:02:07 UTC" {
		t.Errorf("SpecsLine without price = %q", got)
	}
	// The price is written as its provider's board writes it, whatever the currency.
	usd := sample
	usd.Price = "$4.49/mo"
	if got := SpecsLine(usd); got != "4 vCPU Arm64 · 8 GB RAM · 80 GB disk · $4.49/mo · seen 14:02:07 UTC" {
		t.Errorf("SpecsLine in dollars = %q", got)
	}
}

func TestClassifyHTTP(t *testing.T) {
	tests := []struct {
		status     int
		retryAfter string
		permanent  bool
		retryable  bool
		after      time.Duration
		ok         bool
	}{
		{status: 200, ok: true},
		{status: 204, ok: true},
		{status: 404, permanent: true},
		{status: 410, permanent: true},
		{status: 429, retryAfter: "3", retryable: true, after: 3 * time.Second},
		{status: 503, retryable: true},
		{status: 400},
	}
	for _, tt := range tests {
		err := ClassifyHTTP(tt.status, tt.retryAfter)
		var re *RetryableError
		switch {
		case tt.ok:
			if err != nil {
				t.Errorf("%d: %v", tt.status, err)
			}
		case tt.permanent:
			if !errors.Is(err, ErrPermanent) {
				t.Errorf("%d: want permanent, got %v", tt.status, err)
			}
		case tt.retryable:
			if !errors.As(err, &re) || re.After != tt.after {
				t.Errorf("%d: want retryable after %v, got %v", tt.status, tt.after, err)
			}
		default:
			if err == nil || errors.Is(err, ErrPermanent) || errors.As(err, &re) {
				t.Errorf("%d: want plain error, got %v", tt.status, err)
			}
		}
	}
}

const tok = "abcDEF_ghi-jklmnopqrstuv"

func TestNormalizeTarget(t *testing.T) {
	long := "https://example.com/" + strings.Repeat("a", 2049)
	push := `{"endpoint":"https://fcm.googleapis.com/fcm/send/abc","keys":{"p256dh":"BPk","auth":"x9Y"}}`
	tests := []struct {
		ch   Channel
		in   string
		want string // "" means ErrInvalidTarget
	}{
		{ChannelEmail, "  You@Example.COM ", "you@example.com"},
		{ChannelEmail, "a@b", ""},
		{ChannelEmail, "x <a@b.com>", ""},
		{ChannelDiscord, " https://discordapp.com/api/webhooks/123456/" + tok + "/ ", "https://discord.com/api/webhooks/123456/" + tok},
		{ChannelDiscord, "https://canary.discord.com/api/webhooks/123456/" + tok, "https://discord.com/api/webhooks/123456/" + tok},
		{ChannelDiscord, "https://ptb.discord.com/api/webhooks/123456/" + tok, "https://discord.com/api/webhooks/123456/" + tok},
		{ChannelDiscord, "http://discord.com/api/webhooks/123456/" + tok, ""},
		{ChannelDiscord, "https://evil.com/api/webhooks/1/x", ""},
		{ChannelSlack, "https://hooks.slack.com/services/T0000000/B0000000/XXXXXXXXXXXXXXXXXXXXXXXX", "https://hooks.slack.com/services/T0000000/B0000000/XXXXXXXXXXXXXXXXXXXXXXXX"},
		{ChannelSlack, "https://hooks.slack.com/services/T0000000/B0000000", ""},
		{ChannelWebhook, "https://example.com/hook ", "https://example.com/hook"},
		{ChannelWebhook, "http://example.com/hook", ""},
		{ChannelWebhook, "https://u:p@example.com/hook", ""},
		{ChannelWebhook, "https://example.com/#frag", ""},
		{ChannelWebhook, long, ""},
		{ChannelWebhook, "https://example.com:8443/hook", ""},
		{ChannelWebhook, "https://example.com:22/hook", ""},
		{ChannelWebhook, "https://example.com:0/hook", ""},
		{ChannelWebhook, "https://example.com:443/hook", "https://example.com/hook"},
		{ChannelWebhook, "https://[2001:db8::1]:443/hook", "https://[2001:db8::1]/hook"},
		{ChannelWebhook, "https://[2001:db8::1]:6379/hook", ""},
		{ChannelNtfy, "https://ntfy.example.com:8080/topic", ""},
		{ChannelNtfy, "https://ntfy.example.com:443/topic", "https://ntfy.example.com/topic"},
		{ChannelWebPush, `{"endpoint":"https://fcm.googleapis.com:8443/x","keys":{"p256dh":"a","auth":"b"}}`, ""},
		{ChannelNtfy, "https://ntfy.sh/serversnag-ab12cd34ef", "https://ntfy.sh/serversnag-ab12cd34ef"},
		{ChannelNtfy, "https://ntfy.sh/bad topic!", ""},
		{ChannelNtfy, "http://ntfy.sh/x", ""},
		{ChannelTelegram, "-1001234567890", "-1001234567890"},
		{ChannelTelegram, "12ab", ""},
		{ChannelWebPush, push, push},
		{ChannelWebPush, `{"endpoint":"http://fcm.googleapis.com/x","keys":{"p256dh":"a","auth":"b"}}`, ""},
		{ChannelWebPush, `{"endpoint":"https://fcm.googleapis.com/x","keys":{"p256dh":"a"}}`, ""},
		{ChannelWebPush, `{"endpoint":"https://169.254.169.254/x","keys":{"p256dh":"a","auth":"b"}}`, ""},
		{ChannelWebPush, `{"endpoint":"https://evil.com/x","keys":{"p256dh":"a","auth":"b"}}`, ""},
		{ChannelWebPush, `{"endpoint":"https://wns2-par02p.notify.windows.com/w/?token=abc","keys":{"p256dh":"a","auth":"b"}}`, `{"endpoint":"https://wns2-par02p.notify.windows.com/w/?token=abc","keys":{"p256dh":"a","auth":"b"}}`},
	}
	for _, tt := range tests {
		got, err := NormalizeTarget(tt.ch, tt.in)
		if tt.want == "" {
			if !errors.Is(err, ErrInvalidTarget) {
				t.Errorf("%s %q: want ErrInvalidTarget, got %q, %v", tt.ch, tt.in, got, err)
			}
			continue
		}
		if err != nil || got != tt.want {
			t.Errorf("%s %q: got %q, %v; want %q", tt.ch, tt.in, got, err, tt.want)
		}
	}
}

func TestLimitKey(t *testing.T) {
	for in, want := range map[string]string{
		"J.Doe+x@GMail.com":    "jdoe@gmail.com",
		"j.doe@googlemail.com": "jdoe@gmail.com",
		"j.doe+x@example.com":  "j.doe+x@example.com",
	} {
		if got := LimitKey(in); got != want {
			t.Errorf("LimitKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTargetHashStable(t *testing.T) {
	a, b := TargetHash(ChannelEmail, "you@example.com"), TargetHash(ChannelEmail, "you@example.com")
	if a != b || len(a) != 64 || a == TargetHash(ChannelWebhook, "you@example.com") {
		t.Fatalf("hash %q %q", a, b)
	}
}

func TestParseChannel(t *testing.T) {
	if c, ok := ParseChannel("webpush"); !ok || c != ChannelWebPush {
		t.Fatal("webpush")
	}
	if _, ok := ParseChannel("sms"); ok {
		t.Fatal("sms is not a channel")
	}
}

func TestClassifyHTTPMarksThrottling(t *testing.T) {
	var re *RetryableError
	if err := ClassifyHTTP(429, "3"); !errors.As(err, &re) || !re.Throttled || re.After != 3*time.Second {
		t.Fatalf("429 classified as %#v", err)
	}
	if err := ClassifyHTTP(503, ""); !errors.As(err, &re) || re.Throttled {
		t.Fatalf("503 classified as %#v", err)
	}
}

// The per-host cap must hold across subdomains, letter case and ports: one
// party registering webhooks on a1..a8.evil.example still gets 2 slots.
func TestHostKeyGroupsByRegistrableDomain(t *testing.T) {
	for _, tt := range []struct {
		ch     Channel
		target string
		want   string
	}{
		{ChannelWebhook, "https://a1.evil.example/h", "evil.example"},
		{ChannelWebhook, "https://A2.Evil.Example:8443/x", "evil.example"},
		{ChannelWebhook, "https://deep.a3.evil.co.uk/h", "evil.co.uk"},
		{ChannelWebhook, "https://203.0.113.5:9000/h", "203.0.113.5"},
		{ChannelWebhook, "https://[2001:db8::1]:9000/h", "2001:db8::1"},
		{ChannelNtfy, "https://ntfy.sh/serversnag-abc", ""},
		{ChannelNtfy, "https://push.ntfy.example.com/t", "example.com"},
		{ChannelSlack, "https://hooks.slack.com/services/a/b/c", ""},
	} {
		if got := HostKey(tt.ch, tt.target); got != tt.want {
			t.Errorf("HostKey(%s, %s) = %q, want %q", tt.ch, tt.target, got, tt.want)
		}
	}
}
