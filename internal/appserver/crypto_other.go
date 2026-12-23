//go:build !windows

package appserver

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// loadOrCreateMasterKey manages a 0600 local 256-bit key in the user's config directory.
func loadOrCreateMasterKey(dataDir string) ([]byte, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	keyPath := filepath.Join(dataDir, ".keyfile")
	if existing, err := os.ReadFile(keyPath); err == nil && len(existing) == 32 {
		return existing, nil
	}
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}
	if err := os.WriteFile(keyPath, key, 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

// EncryptKey seals an API key with AES-256-GCM before writing settings.json.
func EncryptKey(dataDir string, plain string) string {
	if plain == "" {
		return ""
	}
	key, err := loadOrCreateMasterKey(dataDir)
	if err != nil {
		return plain
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return plain
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return plain
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return plain
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return "gcm:" + base64.StdEncoding.EncodeToString(sealed)
}

// DecryptKey unseals an AES-256-GCM key entry from settings.json.
func DecryptKey(dataDir string, stored string) string {
	if stored == "" {
		return ""
	}
	if strings.HasPrefix(stored, "gcm:") {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, "gcm:"))
		if err != nil {
			return ""
		}
		key, err := loadOrCreateMasterKey(dataDir)
		if err != nil {
			return ""
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			return ""
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil || len(raw) < gcm.NonceSize() {
			return ""
		}
		ns := gcm.NonceSize()
		plain, err := gcm.Open(nil, raw[:ns], raw[ns:], nil)
		if err != nil {
			return ""
		}
		return string(plain)
	}
	if strings.HasPrefix(stored, "enc:") || strings.HasPrefix(stored, "dpapi:") {
		return ""
	}
	return stored
}
