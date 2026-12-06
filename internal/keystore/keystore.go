// Package keystore stores secrets encrypted in a private local SQLite database.
//
// Values are sealed with a platform-owned key through secretbox before they
// reach SQLite, so the database file and its WAL contain ciphertext only. The
// file is still created with mode 0600 and lives under the user's data
// directory; the platform key is the protection, not the file mode.
package keystore

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Fridmak/maillens/internal/secretbox"

	_ "modernc.org/sqlite" // pure-Go driver, works on Windows and Android
)

// ErrNotFound means the requested secret has no stored value.
var ErrNotFound = errors.New("keystore: key not found")

// ErrEmpty means the caller tried to store an empty value.
var ErrEmpty = errors.New("keystore: key is empty")

// ErrDecrypt means a stored value could not be opened with the current key.
//
// The caller must treat this as a lost secret: report it to the user and ask
// for the value again. It must never fall back to plaintext.
var ErrDecrypt = errors.New("keystore: secret cannot be decrypted")

// Namespaces separate unrelated secret kinds in one table.
const (
	namespaceLLM   = "llm"
	namespaceGmail = "gmail"
)

// Store is a SQLite-backed encrypted secret store.
type Store struct {
	db   *sql.DB
	path string
	box  secretbox.Box
}

const schema = `
CREATE TABLE IF NOT EXISTS secrets (
    namespace  TEXT NOT NULL,
    id         TEXT NOT NULL,
    value      BLOB NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (namespace, id)
);
`

// Open opens or creates the secret database and applies the schema.
//
// A nil box asks the platform for its key: DPAPI on Windows, the external
// Android cipher (which must be supplied through app.WithSecretBox) and the
// Linux key file beside the database. A missing Linux key is rejected with
// secretbox.ErrKeyMissing when encrypted rows already exist, so a lost key
// never silently re-encrypts new values under a new one.
//
// The parent directory is created with mode 0700 and the database file is
// tightened to 0600. The pool is limited to one connection because every
// operation is a single small statement and the leap to WAL must not be
// repeated per pooled connection.
func Open(path string, box secretbox.Box) (*Store, error) {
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
	closeOnError := func(err error) (*Store, error) {
		_ = db.Close()
		return nil, err
	}
	if _, err := db.Exec(schema); err != nil {
		return closeOnError(fmt.Errorf("keystore: apply schema: %w", err))
	}
	if box == nil {
		dir := filepath.Dir(path)
		if !secretbox.HasKey(dir) {
			rows, err := hasSecrets(db)
			if err != nil {
				return closeOnError(err)
			}
			if rows {
				return closeOnError(fmt.Errorf("%w under %s; restore the key or re-enter every secret", secretbox.ErrKeyMissing, dir))
			}
		}
		box, err = secretbox.Open(dir)
		if err != nil {
			return closeOnError(fmt.Errorf("keystore: open cipher: %w", err))
		}
	}
	if err := migrateLegacyKeys(db, box); err != nil {
		return closeOnError(err)
	}
	if err := os.Chmod(path, 0o600); err != nil && !errors.Is(err, os.ErrPermission) {
		return closeOnError(fmt.Errorf("keystore: chmod %s: %w", path, err))
	}
	return &Store{db: db, path: path, box: box}, nil
}

// dsn builds a connection string with per-connection pragmas.
//
// secure_delete overwrites deleted cells, so the one-time migration from the
// old plaintext table does not leave readable values in free pages.
func dsn(path string) string {
	return "file:" + filepath.ToSlash(path) +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=secure_delete(1)"
}

// hasSecrets reports whether the encrypted table already holds a value.
func hasSecrets(db *sql.DB) (bool, error) {
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM secrets`).Scan(&count); err != nil {
		return false, fmt.Errorf("keystore: count secrets: %w", err)
	}
	return count > 0, nil
}

// migrateLegacyKeys moves the old plaintext llm_keys table into secrets.
//
// Every value is sealed before the transaction writes it. A read or seal
// failure rolls the whole migration back; dropping the table and the VACUUM
// afterwards remove the plaintext pages. The function is idempotent: an
// installation that never had the old table is left untouched.
func migrateLegacyKeys(db *sql.DB, box secretbox.Box) error {
	var name string
	err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'llm_keys'`).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("keystore: inspect legacy table: %w", err)
	}

	type legacyKey struct {
		id    string
		value string
	}
	rows, err := db.Query(`SELECT provider_id, value FROM llm_keys`)
	if err != nil {
		return fmt.Errorf("keystore: read legacy keys: %w", err)
	}
	var keys []legacyKey
	for rows.Next() {
		var key legacyKey
		if err := rows.Scan(&key.id, &key.value); err != nil {
			_ = rows.Close()
			return fmt.Errorf("keystore: scan legacy key: %w", err)
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("keystore: read legacy keys: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("keystore: close legacy rows: %w", err)
	}

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("keystore: begin migration: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	updated := time.Now().UTC().Format(time.RFC3339Nano)
	for _, key := range keys {
		id := strings.TrimSpace(key.id)
		if id == "" {
			return errors.New("keystore: legacy key has an empty provider id")
		}
		if strings.TrimSpace(key.value) == "" {
			return fmt.Errorf("keystore: legacy key %s is empty", id)
		}
		sealed, err := box.Seal([]byte(key.value))
		if err != nil {
			return fmt.Errorf("keystore: encrypt legacy key %s: %w", id, err)
		}
		if _, err := tx.Exec(`
			INSERT INTO secrets (namespace, id, value, updated_at) VALUES (?, ?, ?, ?)
			ON CONFLICT(namespace, id) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
			namespaceLLM, id, sealed, updated); err != nil {
			return fmt.Errorf("keystore: migrate legacy key %s: %w", id, err)
		}
	}
	if _, err := tx.Exec(`DROP TABLE llm_keys`); err != nil {
		return fmt.Errorf("keystore: drop legacy table: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("keystore: commit migration: %w", err)
	}
	return compact(db)
}

// compact checkpoints the WAL and rebuilds the database.
//
// VACUUM copies only live (encrypted) rows into a new file, so the plaintext
// pages left by the old table do not survive. The second checkpoint truncates
// the WAL written by VACUUM itself.
func compact(db *sql.DB) error {
	for _, statement := range []string{
		`PRAGMA wal_checkpoint(TRUNCATE)`,
		`VACUUM`,
		`PRAGMA wal_checkpoint(TRUNCATE)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			return fmt.Errorf("keystore: compact after migration: %w", err)
		}
	}
	return nil
}

// Get returns the stored LLM key of one provider.
//
// A missing row returns an error satisfying errors.Is(err, ErrNotFound) and
// errors.Is(err, os.ErrNotExist), which lets callers fall back to the legacy
// environment or file sources. A decrypt failure returns ErrDecrypt and no
// value. The value is trimmed before it is returned; the caller must not log
// it.
func (s *Store) Get(providerID string) (string, error) {
	return s.get(namespaceLLM, providerID)
}

// Set stores or replaces the LLM key of one provider.
//
// Empty values are rejected: deleting a key is an explicit Delete call.
func (s *Store) Set(providerID, value string) error {
	return s.set(namespaceLLM, providerID, value)
}

// Delete removes the LLM key of one provider.
//
// A missing row is not an error, so removing a profile twice stays safe.
func (s *Store) Delete(providerID string) error {
	return s.delete(namespaceLLM, providerID)
}

// GetPassword returns the app password of one mailbox.
//
// The lookup and error rules match Get.
func (s *Store) GetPassword(accountID string) (string, error) {
	return s.get(namespaceGmail, accountID)
}

// SetPassword stores or replaces the app password of one mailbox.
func (s *Store) SetPassword(accountID, value string) error {
	return s.set(namespaceGmail, accountID, value)
}

// DeletePassword removes the app password of one mailbox.
func (s *Store) DeletePassword(accountID string) error {
	return s.delete(namespaceGmail, accountID)
}

// get opens one stored value.
func (s *Store) get(namespace, id string) (string, error) {
	if s == nil || s.db == nil {
		return "", ErrNotFound
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return "", ErrNotFound
	}
	var payload []byte
	err := s.db.QueryRow(`SELECT value FROM secrets WHERE namespace = ? AND id = ?`, namespace, id).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%w: %w", ErrNotFound, os.ErrNotExist)
	}
	if err != nil {
		return "", fmt.Errorf("keystore: read %s/%s: %w", namespace, id, err)
	}
	if s.box == nil {
		return "", fmt.Errorf("%w: %s/%s: cipher is not configured", ErrDecrypt, namespace, id)
	}
	plaintext, err := s.box.Open(payload)
	if err != nil {
		return "", fmt.Errorf("%w: %s/%s: %v", ErrDecrypt, namespace, id, err)
	}
	return strings.TrimSpace(string(plaintext)), nil
}

// set seals and stores one value.
func (s *Store) set(namespace, id, value string) error {
	if s == nil || s.db == nil {
		return errors.New("keystore: store is not open")
	}
	id = strings.TrimSpace(id)
	value = strings.TrimSpace(value)
	if id == "" {
		return errors.New("keystore: id is empty")
	}
	if value == "" {
		return ErrEmpty
	}
	if s.box == nil {
		return errors.New("keystore: cipher is not configured")
	}
	sealed, err := s.box.Seal([]byte(value))
	if err != nil {
		return fmt.Errorf("keystore: encrypt %s/%s: %w", namespace, id, err)
	}
	updated := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := s.db.Exec(`
		INSERT INTO secrets (namespace, id, value, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(namespace, id) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		namespace, id, sealed, updated); err != nil {
		return fmt.Errorf("keystore: write %s/%s: %w", namespace, id, err)
	}
	return nil
}

// delete removes one value.
func (s *Store) delete(namespace, id string) error {
	if s == nil || s.db == nil {
		return nil
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	if _, err := s.db.Exec(`DELETE FROM secrets WHERE namespace = ? AND id = ?`, namespace, id); err != nil {
		return fmt.Errorf("keystore: delete %s/%s: %w", namespace, id, err)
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
