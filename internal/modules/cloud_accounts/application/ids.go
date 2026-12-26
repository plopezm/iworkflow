package application

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

// NewID returns a new internal identifier. It is injected so tests control it.
type NewID func() (string, error)

// Clock returns the current time. It is injected so tests control expiry.
type Clock func() time.Time

// RandomID returns 128 random bits in hex.
func RandomID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate id: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
