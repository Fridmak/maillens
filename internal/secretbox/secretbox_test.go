package secretbox

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// testKey is a fixed AES key used only by the tests.
func testKey(fill byte) []byte {
	key := make([]byte, 32)
	for index := range key {
		key[index] = fill
	}
	return key
}

func TestAESGCMRoundTrip(t *testing.T) {
	box, err := NewAESGCM(testKey(7))
	if err != nil {
		t.Fatalf("box: %v", err)
	}
	for _, plaintext := range [][]byte{[]byte("sk-test-secret"), []byte("пароль приложения")} {
		sealed, err := box.Seal(plaintext)
		if err != nil {
			t.Fatalf("seal: %v", err)
		}
		if bytes.Contains(sealed, plaintext) {
			t.Fatalf("ciphertext contains the plaintext")
		}
		opened, err := box.Open(sealed)
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		if !bytes.Equal(opened, plaintext) {
			t.Fatalf("opened = %q, want %q", opened, plaintext)
		}
	}
}

func TestAESGCMDoesNotReuseNonces(t *testing.T) {
	box, err := NewAESGCM(testKey(9))
	if err != nil {
		t.Fatal(err)
	}
	first, err := box.Seal([]byte("same"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := box.Seal([]byte("same"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(first, second) {
		t.Fatal("two seals produced the same ciphertext")
	}
}

func TestAESGCMWrongKeyFails(t *testing.T) {
	first, err := NewAESGCM(testKey(1))
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewAESGCM(testKey(2))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := first.Seal([]byte("top-secret"))
	if err != nil {
		t.Fatal(err)
	}
	opened, err := second.Open(sealed)
	if err == nil {
		t.Fatalf("wrong key returned %q", opened)
	}
	if !errors.Is(err, ErrInvalidCiphertext) {
		t.Fatalf("wrong key error = %v, want ErrInvalidCiphertext", err)
	}
	if opened != nil {
		t.Fatalf("wrong key returned plaintext %q", opened)
	}
}

func TestAESGCMRejectsTamperedAndShortValues(t *testing.T) {
	box, err := NewAESGCM(testKey(3))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := box.Seal([]byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	tampered := append([]byte(nil), sealed...)
	tampered[len(tampered)-1] ^= 0xff
	for name, value := range map[string][]byte{
		"tampered": tampered,
		"short":    {formatVersion},
		"version":  append([]byte{9}, sealed[1:]...),
	} {
		if plaintext, err := box.Open(value); err == nil {
			t.Fatalf("%s value returned %q", name, plaintext)
		}
	}
}

func TestNewAESGCMRejectsBadKeyLength(t *testing.T) {
	for _, key := range [][]byte{nil, make([]byte, 16), make([]byte, 31), make([]byte, 33)} {
		if _, err := NewAESGCM(key); err == nil {
			t.Fatalf("key length %d accepted", len(key))
		}
	}
}

func TestLoadOrCreateKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, keyFileName)
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("key file already exists: %v", err)
	}
	first, err := loadOrCreateKey(path)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if len(first) != 32 {
		t.Fatalf("key length = %d", len(first))
	}
	second, err := loadOrCreateKey(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !bytes.Equal(first, second) {
		t.Fatal("the second call generated a new key")
	}
}

func TestLoadOrCreateKeyRejectsBrokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), keyFileName)
	if err := os.WriteFile(path, []byte("too-short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadOrCreateKey(path); err == nil {
		t.Fatal("a broken key file was accepted")
	}
	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(payload) != "too-short" {
		t.Fatalf("the broken key was rewritten: %q", payload)
	}
}

func TestWrapVersion(t *testing.T) {
	wrapped := wrapVersion([]byte{1, 2})
	if len(wrapped) != 3 || wrapped[0] != formatVersion {
		t.Fatalf("wrapped = %v", wrapped)
	}
	payload, err := unwrapVersion(wrapped)
	if err != nil || !bytes.Equal(payload, []byte{1, 2}) {
		t.Fatalf("round trip = %v, %v", payload, err)
	}
}

func TestUnwrapVersion(t *testing.T) {
	if _, err := unwrapVersion(nil); !errors.Is(err, ErrInvalidCiphertext) {
		t.Fatalf("nil error = %v", err)
	}
	if _, err := unwrapVersion([]byte{formatVersion}); !errors.Is(err, ErrInvalidCiphertext) {
		t.Fatalf("empty payload error = %v", err)
	}
	payload, err := unwrapVersion([]byte{formatVersion, 1, 2})
	if err != nil || !bytes.Equal(payload, []byte{1, 2}) {
		t.Fatalf("payload = %v, %v", payload, err)
	}
}
