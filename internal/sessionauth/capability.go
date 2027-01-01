// Package sessionauth separates a client session's bearer capability from the
// non-secret session identifier stored in the database and shown to admins.
package sessionauth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const prefix = "es1_"

// Issue generates a 256-bit capability and derives its storage identifier.
// Only the identifier is persisted; the capability is returned once.
func Issue() (capability, id string, err error) {
	var raw [32]byte
	if _, err = rand.Read(raw[:]); err != nil {
		return "", "", err
	}
	capability = prefix + hex.EncodeToString(raw[:])
	id, _ = Canonical(capability)
	return
}

// Canonical maps exactly one valid, versioned capability to its storage ID.
// A storage ID is never itself a valid capability.
func Canonical(capability string) (string, bool) {
	if !strings.HasPrefix(capability, prefix) || len(capability) != len(prefix)+64 {
		return "", false
	}
	raw, err := hex.DecodeString(capability[len(prefix):])
	if err != nil || hex.EncodeToString(raw) != capability[len(prefix):] {
		return "", false
	}
	sum := sha256.Sum256([]byte(capability))
	return hex.EncodeToString(sum[:]), true
}

// ClientID accepts legacy IDs only during an explicitly configured migration.
// New storage IDs are 64 hexadecimal characters, so they cannot be used as
// legacy client credentials even during the migration.
func ClientID(value string, allowLegacy bool) (string, bool) {
	if id, ok := Canonical(value); ok {
		return id, true
	}
	if !allowLegacy || len(value) != 32 {
		return "", false
	}
	raw, err := hex.DecodeString(value)
	if err != nil || hex.EncodeToString(raw) != value {
		return "", false
	}
	return value, true
}
