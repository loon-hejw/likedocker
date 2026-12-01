package id

import (
	"crypto/rand"
	"encoding/hex"
	"regexp"
)

var pattern = regexp.MustCompile(`^[0-9a-f]{24}$`)

func Valid(id string) bool { return pattern.MatchString(id) }

func New() (string, error) {
	return randomHex(12)
}

// NewShort preserves the 12-character IDs used for pipeline runs.
func NewShort() (string, error) {
	return randomHex(6)
}

func randomHex(size int) (string, error) {
	b := make([]byte, size)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
