// Package mcp serves ServerSnag's anonymous MCP endpoint and the versioned
// setup-draft format its prepare_alert tool hands to the site.
package mcp

import (
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/provider"
)

const (
	// DraftVersion is the only draft format version the site understands.
	DraftVersion = 1
	// MaxFragmentLen caps the base64url payload after "setup=".
	MaxFragmentLen = 8192
)

// ErrDraftTooLarge means the encoded draft exceeds MaxFragmentLen.
var ErrDraftTooLarge = errors.New("setup draft too large")

// Draft is the alert form pre-fill carried in the site URL fragment.
type Draft struct {
	V       int            `json:"v"`
	Channel string         `json:"channel"`
	Target  string         `json:"target,omitempty"`
	Watches []models.Watch `json:"watches"`
}

// EncodeDraft returns the unpadded base64url JSON of d.
func EncodeDraft(d Draft) (string, error) {
	b, err := draftJSON(d)
	if err != nil {
		return "", fmt.Errorf("encode draft: %w", err)
	}
	if base64.RawURLEncoding.EncodedLen(len(b)) > MaxFragmentLen {
		return "", ErrDraftTooLarge
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// draftJSON encodes d without HTML escaping: json.Marshal (and MarshalNoEscape,
// whose "NoEscape" is about allocation) turns <, > and & into six-byte \u
// escapes, which can push a valid target past MaxFragmentLen. Nothing renders
// this JSON as HTML; the site parses it with JSON.parse.
func draftJSON(d Draft) ([]byte, error) {
	return json.MarshalWithOption(d, json.DisableHTMLEscape())
}

// DecodeDraft is the inverse of EncodeDraft and the Go twin of the site parser.
func DecodeDraft(fragment string) (Draft, error) {
	var d Draft
	if len(fragment) > MaxFragmentLen {
		return d, ErrDraftTooLarge
	}
	b, err := base64.RawURLEncoding.DecodeString(fragment)
	if err != nil {
		return d, fmt.Errorf("decode draft: %w", err)
	}
	if err := json.Unmarshal(b, &d); err != nil {
		return d, fmt.Errorf("decode draft: %w", err)
	}
	if d.V != DraftVersion {
		return d, fmt.Errorf("unsupported draft version %d", d.V)
	}
	return d, nil
}

// SetupURL returns the provider's page on the site with the encoded draft in
// its fragment: the home page for Hetzner, /<id>/ for any other provider.
// siteURL has no trailing slash, like the manage URL.
func SetupURL(siteURL string, id provider.ID, d Draft) (string, error) {
	f, err := EncodeDraft(d)
	if err != nil {
		return "", err
	}
	page := "/"
	if id != provider.Hetzner {
		page = "/" + string(id) + "/"
	}
	return siteURL + page + "#setup=" + f, nil
}
