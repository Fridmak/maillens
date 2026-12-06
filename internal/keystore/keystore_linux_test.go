//go:build linux && !android

package keystore

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Fridmak/maillens/internal/secretbox"
)

// TestMissingLinuxKeyFailsClosed verifies that losing secrets.key is an error
// and that the platform key is not silently regenerated while encrypted rows
// exist.
func TestMissingLinuxKeyFailsClosed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secrets.db")
	store, err := Open(path, nil)
	if err != nil {
		t.Fatalf("first open: %v", err)
	}
	if err := store.Set("p", "secret"); err != nil {
		t.Fatalf("set: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	keyPath := filepath.Join(dir, "secrets.key")
	if err := os.Remove(keyPath); err != nil {
		t.Fatalf("remove key: %v", err)
	}
	if _, err := Open(path, nil); !errors.Is(err, secretbox.ErrKeyMissing) {
		t.Fatalf("missing key error = %v, want ErrKeyMissing", err)
	}
	if _, err := os.Stat(keyPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the missing key was silently regenerated: %v", err)
	}
}
