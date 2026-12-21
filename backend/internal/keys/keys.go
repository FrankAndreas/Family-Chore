// Package keys makes a VAPID key pair (push notifications) as .env lines: "backend generate-keys"
// (backend/generate_keys.py), so the README's key step keeps working on the Go image.
package keys

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"fmt"
)

// EnvLines generates a key pair on the P-256 curve and returns the two .env lines Python printed: the raw 32-byte
// private scalar and the 65-byte uncompressed public point, both base64url without padding, each a single-line value.
func EnvLines() ([]string, error) {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("keys: %w", err)
	}
	private := key.Bytes()            // the 32-byte scalar
	public := key.PublicKey().Bytes() // 0x04 || X || Y
	enc := base64.RawURLEncoding
	return []string{
		"VAPID_PRIVATE_KEY=" + enc.EncodeToString(private),
		"VAPID_PUBLIC_KEY=" + enc.EncodeToString(public),
	}, nil
}
