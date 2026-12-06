// Package keystore stores LLM API keys in a private local SQLite database.
//
// The database is not encrypted: values are readable by any process that can
// read the file, which is why the file is created with mode 0600 and lives
// under the user's data directory. OS-level encryption (DPAPI on Windows,
// Android Keystore) is a separate step. The package never logs key values.
package keystore

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver, works on Windows and Android
)

// ErrNotFound means the provider has no stored key.
var ErrNotFound = errors.New("keystore: key not found")

// ErrEmpty means the caller tried to store an empty key.
var ErrEmpty = errors.New("keystore: key is empty")

// Store is a SQLite-backed key store.
type Store struct {
	db   *sql.DB
	path string
}

const schema = `
CREATE TABLE IF NOT EXISTS llm_keys (
    provider_id TEXT PRIMARY KEY,
    value       TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);
`

// Open opens or creates the key database and applies the schema.
//
// The parent directory is created with mode 0700 and the database file is
// tightened to 0600. The pool is limited to one connection because every
// operation is a single small statement and the leap to WAL must not be
// repeated per pooled connection.
func Open(path string) (*Store, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("keystore: database path is empty")
	}
	if strings.ContainsAny(path, "?#") {
		return nil, fmt.Errorf("keystore: path must not contain '?' or '#': %s", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("keystore: create directory: %w", err)
	}
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, fmt.Errorf("keystore: open %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("keystore: apply schema: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil && !errors.Is(err, os.ErrPermission) {
		_ = db.Close()
		return nil, fmt.Errorf("keystore: chmod %s: %w", path, err)
	}
	return &Store{db: db, path: path}, nil
}

// dsn builds a connection string with per-connection pragmas.
func dsn(path string) string {
	return "file:" + filepath.ToSlash(path) +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
}

// Get returns the stored key of one provider.
//
// A missing row returns ErrNotFound. The value is trimmed before it is
// returned; the caller must not log it.
func (s *Store) Get(providerID string) (string, error) {
	if s == nil || s.db == nil {
		return "", ErrNotFound
	}
	providerID = strings.TrimSpace(providerID)
	if providerID == "" {
		return "", ErrNotFound
	}
	var value string
	err := s.db.QueryRow(`SELECT value FROM llm_keys WHERE provider_id = ?`, providerID).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("keystore: read %s: %w", providerID, err)
	}
	return strings.TrimSpace(value), nil
}

// Set stores or replaces the key of one provider.
//
// Empty values are rejected: deleting a key is an explicit Delete call.
func (s *Store) Set(providerID, value string) error {
	if s == nil || s.db == nil {
		return errors.New("keystore: store is not open")
	}
	providerID = strings.TrimSpace(providerID)
	value = strings.TrimSpace(value)
	if providerID == "" {
		return errors.New("keystore: provider id is empty")
	}
	if value == "" {
		return ErrEmpty
	}
	updated := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := s.db.Exec(`
		INSERT INTO llm_keys (provider_id, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(provider_id) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		providerID, value, updated); err != nil {
		return fmt.Errorf("keystore: write %s: %w", providerID, err)
	}
	return nil
}

// Delete removes the key of one provider.
//
// A missing row is not an error, so removing a profile twice stays safe.
func (s *Store) Delete(providerID string) error {
	if s == nil || s.db == nil {
		return nil
	}
	providerID = strings.TrimSpace(providerID)
	if providerID == "" {
		return nil
	}
	if _, err := s.db.Exec(`DELETE FROM llm_keys WHERE provider_id = ?`, providerID); err != nil {
		return fmt.Errorf("keystore: delete %s: %w", providerID, err)
	}
	return nil
}

// Close releases the database handle.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}
