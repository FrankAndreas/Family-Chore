package keys_test

import (
	"crypto/ecdh"
	"encoding/base64"
	"slices"
	"strings"
	"testing"

	"github.com/frankandreas/family-chore/backend-go/internal/keys"
)

func envOf(t *testing.T, lines []string) map[string]string {
	t.Helper()
	env := map[string]string{}
	for _, line := range lines {
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("not a .env line: %q", line)
		}
		env[k] = v
	}
	return env
}

func TestGenerateKeysOutputsUsableEnvLines(t *testing.T) {
	lines, err := keys.EnvLines()
	if err != nil {
		t.Fatal(err)
	}
	env := envOf(t, lines)

	// No JWT secret any more: the login is the family hub's (spec 2026-10-30)
	names := make([]string, 0, 2)
	for k := range env {
		names = append(names, k)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"VAPID_PRIVATE_KEY", "VAPID_PUBLIC_KEY"}) {
		t.Fatalf("names = %v", names)
	}

	// The private key is a raw 32-byte scalar; its public key is the other line (base64url, no padding)
	raw, err := base64.RawURLEncoding.DecodeString(env["VAPID_PRIVATE_KEY"])
	if err != nil || len(raw) != 32 {
		t.Fatalf("private key: %d bytes, %v", len(raw), err)
	}
	private, err := ecdh.P256().NewPrivateKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	got := base64.RawURLEncoding.EncodeToString(private.PublicKey().Bytes())
	if got != env["VAPID_PUBLIC_KEY"] {
		t.Errorf("public key = %s, want %s", env["VAPID_PUBLIC_KEY"], got)
	}
	if strings.ContainsAny(env["VAPID_PRIVATE_KEY"]+env["VAPID_PUBLIC_KEY"], "=+/ \n") {
		t.Error("a key is not plain base64url")
	}
}

func TestGenerateKeysAreRandom(t *testing.T) {
	a, _ := keys.EnvLines()
	b, _ := keys.EnvLines()
	if slices.Equal(a, b) {
		t.Error("two calls gave the same keys")
	}
}
