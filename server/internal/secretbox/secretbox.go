// Package secretbox seals (encrypts) secrets and sensitive files before they are stored, and opens
// them when the server needs them.
//
// Two separate boxes are used by the server, each with its own master key from the environment:
//   - the settings box (SETTINGS_ENCRYPTION_KEY) for payment, SMS, maps and AI keys;
//   - the sensitive box (SENSITIVE_ENCRYPTION_KEY) for KYC documents and prescriptions.
//
// A master key never lives in the database, so a stolen database backup cannot be read.
// Sealing uses AES-256-GCM, which also detects any change to the sealed data.
//
// Key rotation: build the box with the new key and the old key. Values sealed with the old key
// still open, NeedsReseal reports them, and a job re-seals them with the new key.
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// prefix marks text produced by Seal, so sealed values can be told apart from plain ones.
const prefix = "sb1:"

// MinKeyLength is the shortest master key accepted, in characters.
const MinKeyLength = 32

// ErrCannotOpen means the sealed data was changed, damaged, or sealed with an unknown key.
var ErrCannotOpen = errors.New("sealed data could not be opened (wrong key or changed data)")

// Box seals and opens data with one current master key and, during a rotation, one old key.
type Box struct {
	// current seals new data and is tried first when opening.
	current cipher.AEAD
	// previous is the old key during a rotation (nil otherwise); it only opens, never seals.
	previous cipher.AEAD
}

// New builds a Box from the master key text.
func New(masterKey string) (*Box, error) { return NewWithOld(masterKey, "") }

// NewWithOld builds a Box from the current master key and an optional previous key.
func NewWithOld(masterKey, oldKey string) (*Box, error) {
	cur, err := aeadFor(masterKey)
	if err != nil {
		return nil, err
	}
	b := &Box{current: cur}
	if oldKey != "" {
		if oldKey == masterKey {
			return nil, errors.New("the old key must differ from the new key")
		}
		if b.previous, err = aeadFor(oldKey); err != nil {
			return nil, fmt.Errorf("old key: %w", err)
		}
	}
	return b, nil
}

// aeadFor turns a master key text into an AES-256-GCM cipher. The text is hashed with SHA-256
// so that any long random string can be used as the key.
func aeadFor(masterKey string) (cipher.AEAD, error) {
	if len(masterKey) < MinKeyLength {
		return nil, fmt.Errorf("encryption key must be at least %d characters", MinKeyLength)
	}
	sum := sha256.Sum256([]byte(masterKey))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Seal encrypts plain text and returns printable text that is safe to store.
// An empty input gives an empty output, which means "no secret saved".
func (b *Box) Seal(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	raw, err := b.SealBytes([]byte(plain), "")
	if err != nil {
		return "", err
	}
	return prefix + base64.RawStdEncoding.EncodeToString(raw), nil
}

// Open decrypts text made by Seal.
func (b *Box) Open(sealedText string) (string, error) {
	if sealedText == "" {
		return "", nil
	}
	if !strings.HasPrefix(sealedText, prefix) {
		return "", errors.New("value is not a sealed secret")
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(sealedText, prefix))
	if err != nil {
		return "", ErrCannotOpen
	}
	plain, err := b.OpenBytes(raw, "")
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// SealBytes encrypts a file or other binary data. bindTo is extra text that must be given again
// to open it (for example "kyc:1234"): it ties the sealed bytes to one record, so they cannot be
// copied onto another person's record and opened there.
func (b *Box) SealBytes(plain []byte, bindTo string) ([]byte, error) {
	nonce := make([]byte, b.current.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	// The random nonce is stored in front of the encrypted bytes; it is not secret.
	return b.current.Seal(nonce, nonce, plain, []byte(bindTo)), nil
}

// OpenBytes decrypts data made by SealBytes, given the same bindTo text.
func (b *Box) OpenBytes(sealed []byte, bindTo string) ([]byte, error) {
	if plain, err := openWith(b.current, sealed, bindTo); err == nil {
		return plain, nil
	}
	if b.previous != nil {
		if plain, err := openWith(b.previous, sealed, bindTo); err == nil {
			return plain, nil
		}
	}
	return nil, ErrCannotOpen
}

// NeedsReseal reports whether sealed text opens only with the old key (so it should be re-sealed).
func (b *Box) NeedsReseal(sealedText string) bool {
	if b.previous == nil || !strings.HasPrefix(sealedText, prefix) {
		return false
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(sealedText, prefix))
	if err != nil {
		return false
	}
	if _, err := openWith(b.current, raw, ""); err == nil {
		return false
	}
	_, err = openWith(b.previous, raw, "")
	return err == nil
}

// openWith tries to open sealed bytes with one cipher.
func openWith(aead cipher.AEAD, sealed []byte, bindTo string) ([]byte, error) {
	n := aead.NonceSize()
	if len(sealed) < n+aead.Overhead() {
		return nil, ErrCannotOpen
	}
	return aead.Open(nil, sealed[:n], sealed[n:], []byte(bindTo))
}

// Hint returns a safe preview of a secret for the admin screen, for example "sk-a…9f2c".
// It never reveals more than the first 4 and last 4 characters, and nothing of short secrets.
func Hint(secret string) string {
	if secret == "" {
		return ""
	}
	r := []rune(secret)
	if len(r) <= 12 {
		return "••••"
	}
	return string(r[:4]) + "…" + string(r[len(r)-4:])
}
