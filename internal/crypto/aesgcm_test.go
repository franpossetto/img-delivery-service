package crypto

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"testing"
)

func TestParseMasterKey(t *testing.T) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}

	hexKey := hex.EncodeToString(raw)
	b64Key := base64.StdEncoding.EncodeToString(raw)
	rawB64Key := base64.RawStdEncoding.EncodeToString(raw)

	for _, tc := range []struct {
		name    string
		input   string
		wantErr bool
	}{
		{"hex", hexKey, false},
		{"base64", b64Key, false},
		{"raw base64", rawB64Key, false},
		{"empty", "", true},
		{"short", "abcd", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseMasterKey(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !bytes.Equal(got, raw) {
				t.Fatalf("decoded key mismatch")
			}
		})
	}
}

func TestCipherRoundTrip(t *testing.T) {
	key := bytes.Repeat([]byte{0x42}, 32)
	c, err := NewCipher(key)
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}

	secret := "super-secret-s3-key-12345"
	enc1, err := c.Encrypt(secret)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	enc2, err := c.Encrypt(secret)
	if err != nil {
		t.Fatalf("Encrypt 2: %v", err)
	}
	if enc1 == enc2 {
		t.Fatalf("expected unique nonces per encryption")
	}

	dec, err := c.Decrypt(enc1)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if dec != secret {
		t.Fatalf("got %q, want %q", dec, secret)
	}

	// Empty string round-trips as empty string.
	if empty, err := c.Encrypt(""); err != nil || empty != "" {
		t.Fatalf("empty encrypt = (%q, %v)", empty, err)
	}
	if empty, err := c.Decrypt(""); err != nil || empty != "" {
		t.Fatalf("empty decrypt = (%q, %v)", empty, err)
	}

	// Tampered ciphertext fails authentication.
	tampered := enc1[:len(enc1)-2] + "AA"
	if _, err := c.Decrypt(tampered); !errors.Is(err, ErrInvalidCiphertext) {
		t.Fatalf("expected ErrInvalidCiphertext, got %v", err)
	}
}
