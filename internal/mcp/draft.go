// Package mcp serves ServerSnag's anonymous MCP endpoint and the versioned
// setup-draft format its prepare_alert tool hands to the site.
package mcp

import (
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/models"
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
	b, err := json.Marshal(d)
	if err != nil {
		return "", fmt.Errorf("encode draft: %w", err)
	}
	if base64.RawURLEncoding.EncodedLen(len(b)) > MaxFragmentLen {
		return "", ErrDraftTooLarge
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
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

// SetupURL returns siteURL + "/#setup=" + the encoded draft; siteURL has no
// trailing slash, like the manage URL.
func SetupURL(siteURL string, d Draft) (string, error) {
	f, err := EncodeDraft(d)
	if err != nil {
		return "", err
	}
	return siteURL + "/#setup=" + f, nil
}
