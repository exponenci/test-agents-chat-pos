package id

import (
	"crypto/rand"
	"encoding/hex"
)

// New returns a random opaque 128-bit identifier without prescribing a UUID
// representation to public contracts.
func New() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
