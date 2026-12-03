package api

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"time"

	altcha "github.com/altcha-org/altcha-lib-go/v2"
	"github.com/goccy/go-json"

	"github.com/developer-friendly/serversnag/internal/httperr"
)

var (
	// ErrAltchaInvalid: the payload is malformed, expired, forged or unsolved.
	ErrAltchaInvalid = errors.New("altcha: invalid")
	// ErrAltchaReplay: the challenge was already spent.
	ErrAltchaReplay = errors.New("altcha: replayed")
)

// ReplayStore remembers spent challenge signatures until they expire.
type ReplayStore interface {
	MarkUsed(ctx context.Context, signature string, expiresAt time.Time) (fresh bool, err error)
}

// AltchaConfig: HMACKey signs challenges; Cost is PBKDF2 iterations.
type AltchaConfig struct {
	HMACKey string
	TTL     time.Duration
	Cost    int
}

// Altcha issues and verifies proof-of-work challenges (PBKDF2/SHA-256).
type Altcha struct {
	cfg    AltchaConfig
	replay ReplayStore
}

// NewAltcha builds the issuer/verifier.
func NewAltcha(cfg AltchaConfig, replay ReplayStore) *Altcha {
	return &Altcha{cfg: cfg, replay: replay}
}

// Challenge is GET /api/v1/altcha/challenge.
func (a *Altcha) Challenge(w http.ResponseWriter, _ *http.Request) {
	exp := time.Now().Add(a.cfg.TTL)
	ch, err := altcha.CreateChallenge(altcha.CreateChallengeOptions{
		Algorithm:           "PBKDF2/SHA-256",
		Cost:                a.cfg.Cost,
		KeyLength:           32,
		KeyPrefix:           "00",
		ExpiresAt:           &exp,
		DeriveKey:           altcha.DeriveKeyPBKDF2(),
		HMACSignatureSecret: a.cfg.HMACKey,
	})
	if err != nil {
		httperr.Internal(w)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httperr.WriteBody(w, http.StatusOK, ch)
}

// Verify checks the widget's base64 payload and spends its challenge.
func (a *Altcha) Verify(ctx context.Context, payload string) error {
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || len(raw) == 0 {
		return ErrAltchaInvalid
	}
	var p altcha.Payload
	if err := json.Unmarshal(raw, &p); err != nil || p.Challenge.Signature == "" {
		return ErrAltchaInvalid
	}
	res, err := altcha.VerifySolution(altcha.VerifySolutionOptions{
		Challenge:           p.Challenge,
		Solution:            p.Solution,
		DeriveKey:           altcha.DeriveKeyPBKDF2(),
		HMACSignatureSecret: a.cfg.HMACKey,
	})
	if err != nil || !res.Verified || res.Expired {
		return ErrAltchaInvalid
	}
	fresh, err := a.replay.MarkUsed(ctx, p.Challenge.Signature, time.Unix(p.Challenge.Parameters.ExpiresAt, 0))
	if err != nil {
		return fmt.Errorf("altcha: record use: %w", err)
	}
	if !fresh {
		return ErrAltchaReplay
	}
	return nil
}
