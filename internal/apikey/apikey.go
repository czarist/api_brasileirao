// Package apikey creates and recognizes API keys. Only the SHA-256 hash of a
// key is stored. The plain key is shown to its owner once.
package apikey

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

const (
	// Prefix starts every key so leaked keys are easy to recognize.
	Prefix = "bra_"
	// secretBytes is the random part of a key.
	secretBytes = 24
	// Length is the full length of a key: the prefix plus the hex secret.
	Length = len(Prefix) + 2*secretBytes
	// shownLength is how much of a key the portal displays after creation.
	shownLength = len(Prefix) + 8
)

// Key is a new API key.
type Key struct {
	Plain   string
	Display string
	Hash    []byte
}

// New returns a random key.
func New() (Key, error) {
	buf := make([]byte, secretBytes)
	if _, err := rand.Read(buf); err != nil {
		return Key{}, fmt.Errorf("generate api key: %w", err)
	}
	plain := Prefix + hex.EncodeToString(buf)
	return Key{Plain: plain, Display: plain[:shownLength], Hash: Hash(plain)}, nil
}

// Hash returns the stored form of a key.
func Hash(plain string) []byte {
	sum := sha256.Sum256([]byte(plain))
	return sum[:]
}

// FromHeader reads a key from an Authorization header value. present reports
// whether the header carried any credential, so a malformed key can be told
// apart from an anonymous request.
func FromHeader(value string) (plain string, present bool, ok bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", false, false
	}
	scheme, token, found := strings.Cut(value, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", true, false
	}
	token = strings.TrimSpace(token)
	if !Valid(token) {
		return "", true, false
	}
	return token, true, true
}

// Valid reports whether value has the shape of a key.
func Valid(value string) bool {
	if len(value) != Length || !strings.HasPrefix(value, Prefix) {
		return false
	}
	for _, r := range value[len(Prefix):] {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}
