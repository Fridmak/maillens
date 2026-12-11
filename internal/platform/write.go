package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// WriteFileAtomic writes payload to path through a temporary sibling file.
//
// The parent directory is created when missing, the payload is written and
// synced, the file is chmodded to perm, and the temporary file is renamed
// over path. The temporary file is removed when any step fails, so a crash
// never leaves a half-written destination behind. Every JSON state writer
// goes through this helper so the durability guarantees cannot drift between
// copies.
func WriteFileAtomic(path string, payload []byte, perm os.FileMode) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("platform: write path is empty")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("platform: create directory %q: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("platform: create temp file for %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("platform: write temp file for %s: %w", path, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("platform: sync temp file for %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("platform: close temp file for %s: %w", path, err)
	}
	if perm != 0 {
		if err := os.Chmod(tmpName, perm); err != nil {
			return fmt.Errorf("platform: chmod temp file for %s: %w", path, err)
		}
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("platform: replace %s: %w", path, err)
	}
	return nil
}
