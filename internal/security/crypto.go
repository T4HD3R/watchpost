package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
)

const (
	EncryptedPrefix = "enc:v1:"
	RedactedMask    = "********"
)

// Cipher encrypts and decrypts channel credentials and OAuth secrets using AES-256-GCM.
type Cipher struct {
	aead cipher.AEAD
}

// NewCipher builds an AES-256-GCM cipher from a raw 32-byte key.
func NewCipher(key []byte) (*Cipher, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("master key must be exactly 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm cipher: %w", err)
	}
	return &Cipher{aead: aead}, nil
}

// LoadOrCreateMasterKey resolves the 32-byte master key from explicit config or <dataDir>/.master.key.
// If neither exists, it generates a new cryptographically random key and persists it with 0600 permissions.
func LoadOrCreateMasterKey(configured, dataDir string) ([]byte, bool, error) {
	if strings.TrimSpace(configured) != "" {
		key, err := decodeKey(configured)
		return key, false, err
	}

	keyPath := filepath.Join(dataDir, ".master.key")
	raw, err := os.ReadFile(keyPath)
	if err == nil {
		key, decErr := decodeKey(string(raw))
		return key, false, decErr
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, false, fmt.Errorf("read master key file %q: %w", keyPath, err)
	}

	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return nil, false, fmt.Errorf("create data dir for master key: %w", err)
	}

	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, false, fmt.Errorf("generate master key: %w", err)
	}
	encoded := base64.StdEncoding.EncodeToString(key) + "\n"
	if err := os.WriteFile(keyPath, []byte(encoded), 0o600); err != nil {
		return nil, false, fmt.Errorf("persist master key %q: %w", keyPath, err)
	}
	return key, true, nil
}

func decodeKey(raw string) ([]byte, error) {
	trimmed := strings.TrimSpace(raw)
	if key, err := base64.StdEncoding.DecodeString(trimmed); err == nil && len(key) == 32 {
		return key, nil
	}
	if key, err := base64.RawURLEncoding.DecodeString(trimmed); err == nil && len(key) == 32 {
		return key, nil
	}
	if key, err := hex.DecodeString(trimmed); err == nil && len(key) == 32 {
		return key, nil
	}
	return nil, fmt.Errorf("master key must be 32 bytes encoded as base64 or hex")
}

func (c *Cipher) EncryptString(plaintext string) (string, error) {
	if plaintext == "" || strings.HasPrefix(plaintext, EncryptedPrefix) {
		return plaintext, nil
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	sealed := c.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return EncryptedPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

func (c *Cipher) DecryptString(ciphertext string) (string, error) {
	if ciphertext == "" || !strings.HasPrefix(ciphertext, EncryptedPrefix) {
		return ciphertext, nil
	}
	payload := strings.TrimPrefix(ciphertext, EncryptedPrefix)
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return "", fmt.Errorf("decode encrypted secret: %w", err)
	}
	nonceSize := c.aead.NonceSize()
	if len(data) < nonceSize {
		return "", fmt.Errorf("encrypted secret is truncated")
	}
	plain, err := c.aead.Open(nil, data[:nonceSize], data[nonceSize:], nil)
	if err != nil {
		return "", fmt.Errorf("decrypt secret (check WATCHPOST_MASTER_KEY): %w", err)
	}
	return string(plain), nil
}

// EncryptConfig encrypts all named secret fields in a config map.
// If a secret field holds RedactedMask and previousConfig contains an existing value, the existing encrypted value is preserved.
func (c *Cipher) EncryptConfig(cfg map[string]any, secretFields []string, previous map[string]any) (map[string]any, error) {
	out := maps.Clone(cfg)
	if out == nil {
		out = map[string]any{}
	}
	for _, field := range secretFields {
		raw, exists := out[field]
		if !exists || raw == nil {
			continue
		}
		str, ok := raw.(string)
		if !ok || str == "" {
			continue
		}
		if str == RedactedMask {
			if previous != nil {
				if prevVal, ok := previous[field]; ok {
					out[field] = prevVal
					continue
				}
			}
			delete(out, field)
			continue
		}
		enc, err := c.EncryptString(str)
		if err != nil {
			return nil, fmt.Errorf("encrypt field %q: %w", field, err)
		}
		out[field] = enc
	}
	return out, nil
}

// DecryptConfig returns a shallow copy of cfg with named secret fields decrypted.
func (c *Cipher) DecryptConfig(cfg map[string]any, secretFields []string) (map[string]any, error) {
	out := maps.Clone(cfg)
	if out == nil {
		return map[string]any{}, nil
	}
	for _, field := range secretFields {
		raw, exists := out[field]
		if !exists || raw == nil {
			continue
		}
		str, ok := raw.(string)
		if !ok || str == "" {
			continue
		}
		plain, err := c.DecryptString(str)
		if err != nil {
			return nil, fmt.Errorf("decrypt field %q: %w", field, err)
		}
		out[field] = plain
	}
	return out, nil
}

// RedactConfig masks non-empty secret fields for safe API/UI output.
func RedactConfig(cfg map[string]any, secretFields []string) map[string]any {
	out := maps.Clone(cfg)
	if out == nil {
		return map[string]any{}
	}
	for _, field := range secretFields {
		if raw, exists := out[field]; exists && raw != nil {
			if s, ok := raw.(string); ok && s != "" {
				out[field] = RedactedMask
			}
		}
	}
	return out
}

// StripSecrets removes secret fields completely (used when freezing delivery plan snapshots).
func StripSecrets(cfg map[string]any, secretFields []string) map[string]any {
	out := maps.Clone(cfg)
	if out == nil {
		return map[string]any{}
	}
	for _, field := range secretFields {
		delete(out, field)
	}
	return out
}
