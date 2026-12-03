package api

// The v1 contract of the subscription endpoints: what the site sends and
// reads when someone sets up, views and edits alerts. Goldens are the
// behaviour of v1.0.0 and are never regenerated to make a change pass.

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/notify"
	"github.com/developer-friendly/serversnag/internal/testharness/v1contract"
	"github.com/developer-friendly/serversnag/internal/token"
)

// seen is what a client sees of one call.
type seen struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

func capture(t *testing.T, name string, rec *httptest.ResponseRecorder) {
	t.Helper()
	b, err := json.Marshal(seen{Status: rec.Code, Body: json.RawMessage(v1contract.Normalize(rec.Body.String()))})
	if err != nil {
		t.Fatalf("%s: %v\n%s", name, err, rec.Body.String())
	}
	v1contract.Compatible(t, name, b)
}

func TestV1Subscriptions(t *testing.T) {
	// The request the deployed site sends: watches without a provider.
	sub := newSubFixture(t)
	created, _ := sub.create(t, "webhook", "https://example.com/hook", models.Watch{ServerType: "cax21", Location: "fsn1"})
	if created.Code != http.StatusCreated {
		t.Fatalf("subscribe answered %d: %s", created.Code, created.Body.String())
	}
	capture(t, "subscribe-webhook.json", created)

	rejected, _ := sub.create(t, "webhook", "https://example.com/hook2", models.Watch{ServerType: "nope", Location: "fsn1"})
	capture(t, "subscribe-unknown-pair.json", rejected)

	f, _ := newManageFixture(t)
	id := f.seed(notify.ChannelWebhook, "https://example.com/seeded")
	bearer := f.tok.Token(token.PurposeManage, id)
	capture(t, "manage-get.json", f.do(t, http.MethodGet, "/api/v1/subscriptions/me", bearer, nil))

	watches := []models.Watch{{ServerType: "cax21", Location: "*"}, {ServerType: "cx23", Location: "fsn1"}}
	capture(t, "manage-patch.json", f.do(t, http.MethodPatch, "/api/v1/subscriptions/me", bearer, PatchRequest{Watches: &watches}))
	capture(t, "manage-get-after-patch.json", f.do(t, http.MethodGet, "/api/v1/subscriptions/me", bearer, nil))
}
