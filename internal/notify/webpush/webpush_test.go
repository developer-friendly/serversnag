package webpush

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"testing"

	wp "github.com/SherClockHolmes/webpush-go"
	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/notify/notifytest"
)

func subscriptionJSON(t *testing.T, endpoint string) string {
	t.Helper()
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	if _, err := rand.Read(auth); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(notify.PushSubscription{
		Endpoint: endpoint,
		Keys: notify.PushKeys{
			P256dh: base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()),
			Auth:   base64.RawURLEncoding.EncodeToString(auth),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func newSender(t *testing.T, srv *notifytest.Server) *Sender {
	t.Helper()
	priv, pub, err := wp.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	return New(srv.Client(), pub, priv, "mailto:alerts@serversnag.com")
}

func TestSendHeaders(t *testing.T) {
	srv := notifytest.NewServer(t)
	srv.Status = http.StatusCreated
	d := notify.Destination{Channel: notify.ChannelWebPush, Target: subscriptionJSON(t, srv.URL+"/push/abc")}
	if err := newSender(t, srv).Send(context.Background(), d, notifytest.Alert); err != nil {
		t.Fatal(err)
	}
	r := srv.Last(t)
	if r.Path != "/push/abc" || r.Header.Get("TTL") != "300" || r.Header.Get("Urgency") != "high" || r.Header.Get("Topic") != "cax21-fsn1" {
		t.Fatalf("headers %+v", r.Header)
	}
	if r.Header.Get("Content-Encoding") != "aes128gcm" || len(r.Body) == 0 {
		t.Fatalf("payload not encrypted: %q", r.Header.Get("Content-Encoding"))
	}
}

func TestSendGoneIsPermanent(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusGone} {
		srv := notifytest.NewServer(t)
		srv.Status = status
		d := notify.Destination{Target: subscriptionJSON(t, srv.URL)}
		if err := newSender(t, srv).Send(context.Background(), d, notifytest.Alert); !errors.Is(err, notify.ErrPermanent) {
			t.Fatalf("%d: %v", status, err)
		}
	}
}

func TestSendBadTargetIsPermanent(t *testing.T) {
	srv := notifytest.NewServer(t)
	if err := newSender(t, srv).Send(context.Background(), notify.Destination{Target: "{"}, notifytest.Alert); !errors.Is(err, notify.ErrPermanent) {
		t.Fatalf("got %v", err)
	}
}

// The VAPID JWT's sub must read mailto:<address> exactly once: webpush-go adds
// the scheme itself, and Apple's push service rejects a malformed sub.
func TestVAPIDSubjectHasOneMailto(t *testing.T) {
	for _, subject := range []string{"mailto:alerts@serversnag.com", "alerts@serversnag.com"} {
		srv := notifytest.NewServer(t)
		srv.Status = http.StatusCreated
		priv, pub, err := wp.GenerateVAPIDKeys()
		if err != nil {
			t.Fatal(err)
		}
		d := notify.Destination{Channel: notify.ChannelWebPush, Target: subscriptionJSON(t, srv.URL+"/push/abc")}
		if err := New(srv.Client(), pub, priv, subject).Send(context.Background(), d, notifytest.Alert); err != nil {
			t.Fatal(err)
		}
		jwt, _, _ := strings.Cut(strings.TrimPrefix(srv.Last(t).Header.Get("Authorization"), "vapid t="), ",")
		parts := strings.Split(jwt, ".")
		if len(parts) != 3 {
			t.Fatalf("authorization %q", srv.Last(t).Header.Get("Authorization"))
		}
		raw, err := base64.RawURLEncoding.DecodeString(parts[1])
		if err != nil {
			t.Fatal(err)
		}
		var claims struct {
			Sub string `json:"sub"`
		}
		if err := json.Unmarshal(raw, &claims); err != nil {
			t.Fatal(err)
		}
		if claims.Sub != "mailto:alerts@serversnag.com" {
			t.Fatalf("subject %q gave sub %q", subject, claims.Sub)
		}
	}
}
