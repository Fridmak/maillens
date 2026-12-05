package digest

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"os"
	"path/filepath"
	"time"

	"github.com/Fridmak/maillens/internal/domain"
)

// LoadDigest reads digest.json.
func LoadDigest(path string) (domain.Digest, error) {
	return readDigest(path)
}

// FilterByCutoff returns the cards the user should see for the given cutoff.
func FilterByCutoff(items []domain.Item, cutoff string) []domain.Item {
	return filterByCutoff(items, cutoff)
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
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("digest: create temp for %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer func() {
		_ = os.Remove(tmpName)
	}()
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("digest: write %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("digest: close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("digest: replace %s: %w", path, err)
	}
	return nil
}

// parseMailDate parses an RFC 5322 date with a few practical fallbacks.
func parseMailDate(value string) (time.Time, error) {
	if parsed, err := mail.ParseDate(value); err == nil {
		return parsed, nil
	}
	for _, layout := range []string{time.RFC1123Z, time.RFC1123, time.RFC3339, "2 Jan 2006 15:04:05 -0700"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, fmt.Errorf("digest: parse date %q", value)
}
