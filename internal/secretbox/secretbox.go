// Package secretbox seals small secrets with a platform-held key.
//
// A Box encrypts one value at a time before it reaches SQLite, so neither the
// database nor its WAL ever contains a plaintext secret. Every platform owns
// the key: Windows uses DPAPI in the current user profile, Android delegates
// to the Keystore through the mobile package, and Linux keeps a 0600 key file
// next to the database.
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
)

// ErrInvalidCiphertext means the payload is not a value produced by this
// package, was tampered with, or belongs to another key.
var ErrInvalidCiphertext = errors.New("secretbox: ciphertext is invalid")

// ErrKeyMissing means the local key file is absent while encrypted values
// already exist, so the secrets cannot be recovered without the old key.
var ErrKeyMissing = errors.New("secretbox: encryption key is missing")

// ErrUnsupported means the platform cannot provide a key without an external
// cipher implementation.
var ErrUnsupported = errors.New("secretbox: platform cipher is not available")

// formatVersion prefixes every ciphertext this package produces. It lets a
// future key or algorithm change recognise old values instead of treating
// them as corruption.
const formatVersion byte = 1

// Box seals and opens one secret at a time.
//
// Implementations must be safe for concurrent use. Seal returns a new slice and
// must not keep the plaintext; Open returns a new slice that the caller owns.
type Box interface {
	// Seal encrypts plaintext with a fresh nonce and returns ciphertext.
	//
	// The result is opaque: callers store it as a BLOB and never parse it.
	Seal(plaintext []byte) ([]byte, error)
	// Open decrypts a value produced by Seal.
	//
	// A value from another key, a truncated value or a tampered value returns
	// an error wrapping ErrInvalidCiphertext. The plaintext is never returned
	// together with an error.
	Open(ciphertext []byte) ([]byte, error)
}

// aesBox is an AES-256-GCM box used by the Linux implementation and tests.
type aesBox struct {
	aead cipher.AEAD
}

// NewAESGCM builds an AES-256-GCM box from a 32-byte key.
//
// The key must come from a platform key store or crypto/rand; the box does not
// create or persist it. A key of any other length returns an error.
func NewAESGCM(key []byte) (Box, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("secretbox: AES-256 key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("secretbox: create AES cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("secretbox: create GCM: %w", err)
	}
	return aesBox{aead: aead}, nil
}

// Seal encrypts plaintext with a random nonce.
func (b aesBox) Seal(plaintext []byte) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("secretbox: generate nonce: %w", err)
	}
	out := make([]byte, 1, 1+len(nonce)+len(plaintext)+b.aead.Overhead())
	out[0] = formatVersion
	out = append(out, nonce...)
	return b.aead.Seal(out, nonce, plaintext, nil), nil
}

// Open decrypts a value produced by Seal.
func (b aesBox) Open(ciphertext []byte) ([]byte, error) {
	if len(ciphertext) < 1+b.aead.NonceSize()+b.aead.Overhead() {
		return nil, fmt.Errorf("%w: value is too short", ErrInvalidCiphertext)
	}
	if ciphertext[0] != formatVersion {
		return nil, fmt.Errorf("%w: unsupported version %d", ErrInvalidCiphertext, ciphertext[0])
	}
	nonce := ciphertext[1 : 1+b.aead.NonceSize()]
	plaintext, err := b.aead.Open(nil, nonce, ciphertext[1+b.aead.NonceSize():], nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidCiphertext, err)
	}
	return plaintext, nil
}

// wrapVersion prefixes an opaque platform ciphertext with the format byte.
func wrapVersion(payload []byte) []byte {
	out := make([]byte, 1+len(payload))
	out[0] = formatVersion
	copy(out[1:], payload)
	return out
}

// unwrapVersion validates and strips the format byte.
func unwrapVersion(ciphertext []byte) ([]byte, error) {
	if len(ciphertext) < 2 {
		return nil, fmt.Errorf("%w: value is too short", ErrInvalidCiphertext)
	}
	if ciphertext[0] != formatVersion {
		return nil, fmt.Errorf("%w: unsupported version %d", ErrInvalidCiphertext, ciphertext[0])
	}
	return ciphertext[1:], nil
}
