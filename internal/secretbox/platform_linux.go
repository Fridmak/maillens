//go:build linux && !android

package secretbox

import (
	"errors"
	"os"
	"path/filepath"
)

// keyPath returns the key file path for one data directory.
func keyPath(dataDir string) string {
	return filepath.Join(dataDir, keyFileName)
}

// Open returns an AES-256-GCM box backed by dataDir/secrets.key.
//
// The key file is created with 0600 on first use. A missing key is only
// acceptable when no encrypted values exist; keystore.Open checks that and
// returns ErrKeyMissing before this function would create a fresh key. A
// broken key file is always an error and is never regenerated.
func Open(dataDir string) (Box, error) {
	if dataDir == "" {
		return nil, errors.New("secretbox: data directory is empty")
	}
	key, err := loadOrCreateKey(keyPath(dataDir))
	if err != nil {
		return nil, err
	}
	return NewAESGCM(key)
}

// HasKey reports whether the Linux key file already exists.
func HasKey(dataDir string) bool {
	info, err := os.Stat(keyPath(dataDir))
	return err == nil && info.Mode().IsRegular()
}
