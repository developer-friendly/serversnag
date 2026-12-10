package mcp

import (
	"encoding/base64"
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/provider"
)

func noErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func eq(t *testing.T, want, got any) {
	t.Helper()
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("want %v, got %v", want, got)
	}
}

var b64url = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func TestDraftRoundTrip(t *testing.T) {
	d := Draft{V: 1, Channel: "webhook", Target: "https://example.com/h?x=é", Watches: []models.Watch{
		{Provider: "hetzner", ServerType: "cax21", Location: "fsn1"},
		{Provider: "ovh", ServerType: "24sk102", Location: "*"},
	}}
	frag, err := EncodeDraft(d)
	noErr(t, err)
	if !b64url.MatchString(frag) {
		t.Fatalf("not base64url: %q", frag)
	}
	got, err := DecodeDraft(frag)
	noErr(t, err)
	eq(t, d, got)
}

func TestDraftFixture(t *testing.T) {
	d := Draft{V: 1, Channel: "email", Target: "you@example.com", Watches: []models.Watch{
		{Provider: "hetzner", ServerType: "cax21", Location: "fsn1"},
	}}
	frag, err := EncodeDraft(d)
	noErr(t, err)
	t.Logf("fragment: %s", frag)
	raw, err := readFixture()
	noErr(t, err)
	eq(t, strings.TrimSpace(raw), frag)

	b, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(raw))
	noErr(t, err)
	eq(t, `{"v":1,"channel":"email","target":"you@example.com","watches":[{"server_type":"cax21","location":"fsn1","provider":"hetzner"}]}`, string(b))
}

func TestDraftOmitsEmptyTarget(t *testing.T) {
	frag, err := EncodeDraft(Draft{V: 1, Channel: "telegram", Watches: []models.Watch{}})
	noErr(t, err)
	b, err := base64.RawURLEncoding.DecodeString(frag)
	noErr(t, err)
	if strings.Contains(string(b), `"target"`) {
		t.Fatalf("target present: %s", b)
	}
}

func watches(n, nameLen int) []models.Watch {
	w := make([]models.Watch, n)
	for i := range w {
		w[i] = models.Watch{Provider: "hetzner", ServerType: strings.Repeat("x", nameLen), Location: strings.Repeat("y", nameLen)}
	}
	return w
}

func TestWorstRealisticDraftFits(t *testing.T) {
	target := "https://example.com/" + strings.Repeat("a", 2048-len("https://example.com/"))
	w := make([]models.Watch, 50)
	for i := range w {
		w[i] = models.Watch{Provider: "hetzner", ServerType: "cax21", Location: "fsn100"}
	}
	frag, err := EncodeDraft(Draft{V: 1, Channel: "webhook", Target: target, Watches: w})
	noErr(t, err)
	if len(frag) > MaxFragmentLen {
		t.Fatalf("len %d", len(frag))
	}
}

func TestEncodeDraftTooLarge(t *testing.T) {
	_, err := EncodeDraft(Draft{V: 1, Channel: "email", Watches: watches(50, 64)})
	if !errors.Is(err, ErrDraftTooLarge) {
		t.Fatalf("err = %v", err)
	}
}

// Boundary: the cap applies to the base64url payload after "setup=".
func TestEncodeDraftBoundary(t *testing.T) {
	// Unpadded base64 lengths are never 1 mod 4, so 8193 is unreachable: 8192 is the
	// last fitting length and 8194 the first over.
	lenFor := func(n int) int {
		b, err := draftJSON(Draft{V: 1, Channel: "webhook", Target: strings.Repeat("a", n), Watches: []models.Watch{}})
		noErr(t, err)
		return base64.RawURLEncoding.EncodedLen(len(b))
	}
	var n8192, n8193 int
	for n := 1; n < 7000; n++ {
		l := lenFor(n)
		if l == MaxFragmentLen && n8192 == 0 {
			n8192 = n
		}
		if l == MaxFragmentLen+2 && n8193 == 0 {
			n8193 = n
		}
	}
	if n8192 == 0 || n8193 == 0 {
		t.Fatal("no boundary")
	}
	f, err := EncodeDraft(Draft{V: 1, Channel: "webhook", Target: strings.Repeat("a", n8192), Watches: []models.Watch{}})
	noErr(t, err)
	eq(t, MaxFragmentLen, len(f))
	_, err = EncodeDraft(Draft{V: 1, Channel: "webhook", Target: strings.Repeat("a", n8193), Watches: []models.Watch{}})
	if !errors.Is(err, ErrDraftTooLarge) {
		t.Fatalf("err = %v", err)
	}
}

// json.Marshal would turn each of <, > and & into a six-byte \u escape: a
// 2048-char target of them would overflow the cap.
func TestEncodeDraftKeepsHTMLCharacters(t *testing.T) {
	target := "https://e.example/?" + strings.Repeat("<>&", (2048-len("https://e.example/?"))/3)
	d := Draft{V: 1, Channel: "webhook", Target: target, Watches: watches(50, 6)}
	frag, err := EncodeDraft(d)
	noErr(t, err)
	b, err := base64.RawURLEncoding.DecodeString(frag)
	noErr(t, err)
	if !strings.Contains(string(b), `"target":"https://e.example/?<>&<>&`) {
		t.Fatalf("escaped: %.120s", b)
	}
	got, err := DecodeDraft(frag)
	noErr(t, err)
	eq(t, d, got)
}

func TestDecodeDraftRejectsOversized(t *testing.T) {
	_, err := DecodeDraft(strings.Repeat("A", MaxFragmentLen+1))
	if !errors.Is(err, ErrDraftTooLarge) {
		t.Fatalf("err = %v", err)
	}
}

func TestDecodeDraftRejects(t *testing.T) {
	for name, in := range map[string]string{
		"not base64": "!!!not base64!!!",
		"not json":   base64.RawURLEncoding.EncodeToString([]byte("hello")),
		"v2":         base64.RawURLEncoding.EncodeToString([]byte(`{"v":2,"channel":"email","watches":[]}`)),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := DecodeDraft(in)
			if err == nil {
				t.Fatal("want error")
			}
		})
	}
}

func TestSetupURL(t *testing.T) {
	for id, prefix := range map[provider.ID]string{
		provider.Hetzner: "https://serversnag.com/#setup=",
		"ovh":            "https://serversnag.com/ovh/#setup=",
	} {
		u, err := SetupURL("https://serversnag.com", id, Draft{V: 1, Channel: "telegram", Watches: []models.Watch{}})
		noErr(t, err)
		if !strings.HasPrefix(u, prefix) {
			t.Fatalf("%s: %s", id, u)
		}
	}
}
