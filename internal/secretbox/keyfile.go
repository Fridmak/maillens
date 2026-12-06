package secretbox

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
)

// keyFileName is the Linux key file kept beside secrets.db.
const keyFileName = "secrets.key"

// loadOrCreateKey returns the 32-byte key from path, creating it on first use.
//
// An existing file of the wrong length is an error: the key is never
// regenerated, because a new key would silently make every stored secret
// unreadable. Creation uses O_EXCL so two processes cannot install different
// keys at the same time; the loser reads the winner's key.
func loadOrCreateKey(path string) ([]byte, error) {
	key, err := os.ReadFile(path) // #nosec G304 -- fixed name under the data directory
	switch {
	case err == nil:
		if len(key) != 32 {
			return nil, fmt.Errorf("secretbox: key file %s must be 32 bytes, got %d", path, len(key))
		}
		return key, nil
	case !errors.Is(err, os.ErrNotExist):
		return nil, fmt.Errorf("secretbox: read key file %s: %w", path, err)
	}

	fresh := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, fresh); err != nil {
		return nil, fmt.Errorf("secretbox: generate key: %w", err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- fixed name under the data directory
	if errors.Is(err, os.ErrExist) {
		// Another process created the key after the read above.
		return loadOrCreateKey(path)
	}
	if err != nil {
		return nil, fmt.Errorf("secretbox: create key file %s: %w", path, err)
	}
	written := false
	defer func() {
		if !written {
			_ = os.Remove(path)
		}
	}()
	if _, err := file.Write(fresh); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("secretbox: write key file %s: %w", path, err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("secretbox: sync key file %s: %w", path, err)
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("secretbox: close key file %s: %w", path, err)
	}
	// The key is valid from this point: a later chmod error must not delete it.
	written = true
	if err := os.Chmod(path, 0o600); err != nil && !errors.Is(err, os.ErrPermission) {
		return nil, fmt.Errorf("secretbox: protect key file %s: %w", path, err)
	}
	return fresh, nil
}
