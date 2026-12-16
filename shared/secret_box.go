package emailnotifier

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// Secrets saved in the invsys database (the Hacienda P12 file, its PIN and the
// ATV API password) are encrypted with AES-256-GCM, same format as shao.
// The key comes ONLY from INVSYS_ENCRYPTION_KEY (no fallback: these secrets
// sign tax documents, so they get their own key).
//
// IMPORTANT: set it once and never change it. If it changes, the saved P12,
// PIN and passwords can not be read and every company must upload them again.
func secretKey() ([]byte, error) {
	raw := strings.TrimSpace(os.Getenv("INVSYS_ENCRYPTION_KEY"))
	if raw == "" {
		return nil, errors.New("no encryption key: set INVSYS_ENCRYPTION_KEY in the environment")
	}
	if len(raw) < 32 {
		return nil, errors.New("INVSYS_ENCRYPTION_KEY is too short: use at least 32 random characters")
	}
	sum := sha256.Sum256([]byte("invsys-secret-box:" + raw))
	return sum[:], nil
}

// EncryptionKeyReady tells if the key is configured (used by the setup).
func EncryptionKeyReady() error {
	_, err := secretKey()
	return err
}

// EncryptSecret encrypts a text and returns "v1:" + base64(nonce|ciphertext).
func EncryptSecret(plain string) (string, error) {
	return EncryptBytes([]byte(plain))
}

// EncryptBytes encrypts binary data (the P12 file) with the same format.
func EncryptBytes(plain []byte) (string, error) {
	key, err := secretKey()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, plain, nil)
	return "v1:" + base64.StdEncoding.EncodeToString(sealed), nil
}

// DecryptSecret reverses EncryptSecret.
func DecryptSecret(stored string) (string, error) {
	plain, err := DecryptBytes(stored)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// DecryptBytes reverses EncryptBytes.
func DecryptBytes(stored string) ([]byte, error) {
	if !strings.HasPrefix(stored, "v1:") {
		return nil, errors.New("unknown secret format")
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, "v1:"))
	if err != nil {
		return nil, fmt.Errorf("invalid secret encoding: %w", err)
	}
	key, err := secretKey()
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(data) < gcm.NonceSize() {
		return nil, errors.New("invalid secret")
	}
	plain, err := gcm.Open(nil, data[:gcm.NonceSize()], data[gcm.NonceSize():], nil)
	if err != nil {
		return nil, errors.New("the secret could not be decrypted (was INVSYS_ENCRYPTION_KEY changed?)")
	}
	return plain, nil
}
