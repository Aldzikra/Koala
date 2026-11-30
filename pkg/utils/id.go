// Package utils contains small, dependency-free helpers shared across Koala.
package utils

import (
	"crypto/rand"
	"encoding/hex"
)

// NewID returns a random identifier with the supplied prefix, for example
// "msg_9f2c...". Random IDs are sufficient for M1; ULIDs arrive with the
// persistent session store in M2.
func NewID(prefix string) string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand.Read does not fail on supported platforms. Returning a
		// short ID keeps the process alive if it ever does.
		return prefix + "_" + "00000000000000000000000000000000"
	}
	return prefix + "_" + hex.EncodeToString(b[:])
}
