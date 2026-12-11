package digest

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/platform"
)

// LoadDigest reads digest.json.
func LoadDigest(path string) (domain.Digest, error) {
	return readDigest(path)
}

// readDigest loads digest.json. A missing file returns os.ErrNotExist wrapped
// with the path, so callers can distinguish it from a broken file.
func readDigest(path string) (domain.Digest, error) {
	payload, err := os.ReadFile(path) // #nosec G304 -- digest path from config
	if errors.Is(err, os.ErrNotExist) {
		return domain.Digest{}, fmt.Errorf("digest: %s: %w", path, os.ErrNotExist)
	}
	if err != nil {
		return domain.Digest{}, fmt.Errorf("digest: read %s: %w", path, err)
	}
	var result domain.Digest
	if err := json.Unmarshal(payload, &result); err != nil {
		return domain.Digest{}, fmt.Errorf("digest: parse %s: %w", path, err)
	}
	return result, nil
}

// digestFilePaths returns the three output paths, switching to dry-run names.
func digestFilePaths(paths Paths, dryRun bool) (jsonPath, htmlPath, mdPath string) {
	jsonPath = paths.DigestJSON
	htmlPath = paths.DigestHTML
	mdPath = paths.DigestMD
	if !dryRun {
		return jsonPath, htmlPath, mdPath
	}
	return sibling(paths.DigestJSON, "digest.dryrun.json"),
		sibling(paths.DigestHTML, "digest.dryrun.html"),
		sibling(paths.DigestMD, "digest.dryrun.md")
}

func sibling(path, name string) string {
	if path == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(path), name)
}

// writeJSON writes the digest atomically.
func writeJSON(path string, digest domain.Digest) error {
	if path == "" {
		return nil
	}
	payload, err := json.MarshalIndent(digest, "", "  ")
	if err != nil {
		return fmt.Errorf("digest: encode: %w", err)
	}
	return writeFile(path, payload)
}

// writeFile writes bytes through a unique temporary file and a rename.
func writeFile(path string, payload []byte) error {
	if path == "" {
		return nil
	}
	if err := platform.WriteFileAtomic(path, payload, 0o600); err != nil {
		return fmt.Errorf("digest: write %s: %w", path, err)
	}
	return nil
}
