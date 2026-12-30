package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

const keySize = 32

var (
	ErrInvalidKey        = errors.New("invalid master key: expected 32-byte hex (64 chars) or base64")
	ErrInvalidCiphertext = errors.New("invalid ciphertext")
)

// Cipher provides AES-256-GCM authenticated encryption for secrets at rest.
type Cipher struct {
	aead cipher.AEAD
}

// ParseMasterKey decodes a 32-byte key from 64-char hex or base64.
func ParseMasterKey(raw string) ([]byte, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, ErrInvalidKey
	}
	if len(trimmed) == keySize*2 {
		if key, err := hex.DecodeString(trimmed); err == nil && len(key) == keySize {
			return key, nil
		}
	}
	if key, err := base64.StdEncoding.DecodeString(trimmed); err == nil && len(key) == keySize {
		return key, nil
	}
	if key, err := base64.RawStdEncoding.DecodeString(trimmed); err == nil && len(key) == keySize {
		return key, nil
	}
	return nil, ErrInvalidKey
}

// NewCipher constructs an AES-256-GCM Cipher from a 32-byte key.
func NewCipher(key []byte) (*Cipher, error) {
	if len(key) != keySize {
		return nil, ErrInvalidKey
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	return &Cipher{aead: aead}, nil
}

// NewCipherFromString parses raw (hex or base64) and constructs an AES-256-GCM Cipher.
func NewCipherFromString(raw string) (*Cipher, error) {
	key, err := ParseMasterKey(raw)
	if err != nil {
		return nil, err
	}
	return NewCipher(key)
}

// Encrypt encrypts plaintext with a random nonce and returns base64(nonce || ciphertext).
func (c *Cipher) Encrypt(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	sealed := c.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt decodes base64(nonce || ciphertext) and authenticates/decrypts it.
func (c *Cipher) Decrypt(encoded string) (string, error) {
	if encoded == "" {
		return "", nil
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", ErrInvalidCiphertext
	}
	nonceSize := c.aead.NonceSize()
	if len(raw) < nonceSize {
		return "", ErrInvalidCiphertext
	}
	nonce, ciphertext := raw[:nonceSize], raw[nonceSize:]
	plain, err := c.aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", ErrInvalidCiphertext
	}
	return string(plain), nil
}
