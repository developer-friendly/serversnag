// Package token makes the capability tokens in ServerSnag links.
//
// Manage and unsubscribe tokens are derived from the destination ID with an
// HMAC, so every alert can carry a working link without storing a secret per
// destination. Verify tokens are random, single use and stored hashed.
package token

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
)

// Purpose separates what a derived token may do.
type Purpose string

const (
	PurposeManage      Purpose = "manage"
	PurposeUnsubscribe Purpose = "unsubscribe"
)

// ErrInvalid means the token is malformed, forged or for another purpose.
var ErrInvalid = errors.New("token: invalid")

const (
	idLen  = 8
	macLen = 16
)

var b64 = base64.RawURLEncoding

// Deriver derives and checks manage and unsubscribe tokens.
type Deriver struct{ key []byte }

// NewDeriver uses key (TOKEN_HMAC_KEY) for every token. Rotating it revokes
// every link at once.
func NewDeriver(key string) *Deriver { return &Deriver{key: []byte(key)} }

func (d *Deriver) mac(p Purpose, idBytes []byte) []byte {
	h := hmac.New(sha256.New, d.key)
	h.Write([]byte(p))
	h.Write(idBytes)
	return h.Sum(nil)[:macLen]
}

// Token returns base64url(id || HMAC(purpose || id)[:16]), 32 characters.
func (d *Deriver) Token(p Purpose, id int64) string {
	buf := make([]byte, idLen, idLen+macLen)
	binary.BigEndian.PutUint64(buf, uint64(id)) // #nosec G115 -- TSIDs are positive
	return b64.EncodeToString(append(buf, d.mac(p, buf)...))
}

// Parse returns the destination ID in tok when it was made for p with this key.
func (d *Deriver) Parse(p Purpose, tok string) (int64, error) {
	raw, err := b64.DecodeString(tok)
	if err != nil || len(raw) != idLen+macLen {
		return 0, ErrInvalid
	}
	if !hmac.Equal(raw[idLen:], d.mac(p, raw[:idLen])) {
		return 0, ErrInvalid
	}
	return int64(binary.BigEndian.Uint64(raw[:idLen])), nil // #nosec G115 -- round-trips Token's input
}

// NewVerify returns a random single-use token and the hash to store.
func NewVerify() (plain, hash string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("token: random: %w", err)
	}
	plain = b64.EncodeToString(buf)
	return plain, HashVerify(plain), nil
}

// HashVerify is how verify tokens are stored and looked up.
func HashVerify(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}
