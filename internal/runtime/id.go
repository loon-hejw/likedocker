package runtime

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

// newContainerID returns a random 12-hex-char container identifier.
func newContainerID() (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate container id: %w", err)
	}
	return hex.EncodeToString(b), nil
}
