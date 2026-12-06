package keystore

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Fridmak/maillens/internal/secretbox"
)

// newTestBox returns an AES box with a fixed test key.
func newTestBox(t *testing.T, fill byte) secretbox.Box {
	t.Helper()
	key := bytes.Repeat([]byte{fill}, 32)
	box, err := secretbox.NewAESGCM(key)
	if err != nil {
		t.Fatalf("test box: %v", err)
	}
	return box
}

func TestSetGetDelete(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "secrets.db"), newTestBox(t, 1))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer store.Close()

	if _, err := store.Get("free"); !errors.Is(err, ErrNotFound) || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing key error = %v, want ErrNotFound and os.ErrNotExist", err)
	}
	if err := store.Set("free", "  sk-test  "); err != nil {
		t.Fatalf("set: %v", err)
	}
	value, err := store.Get("free")
	if err != nil || value != "sk-test" {
		t.Fatalf("get = %q, %v", value, err)
	}
	if err := store.Set("free", "sk-next"); err != nil {
		t.Fatalf("replace: %v", err)
	}
	if value, _ := store.Get("free"); value != "sk-next" {
		t.Fatalf("replace = %q", value)
	}
	if err := store.Set("free", "  "); !errors.Is(err, ErrEmpty) {
		t.Fatalf("empty set error = %v", err)
	}
	if err := store.Delete("free"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := store.Get("free"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete = %v", err)
	}
	if err := store.Delete("free"); err != nil {
		t.Fatalf("second delete: %v", err)
	}
}

func TestPasswordNamespaceIsSeparate(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "secrets.db"), newTestBox(t, 2))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer store.Close()

	if err := store.SetPassword("same", "gmail-password"); err != nil {
		t.Fatalf("set password: %v", err)
	}
	if err := store.Set("same", "api-key"); err != nil {
		t.Fatalf("set key: %v", err)
	}
	if password, err := store.GetPassword("same"); err != nil || password != "gmail-password" {
		t.Fatalf("password = %q, %v", password, err)
	}
	if key, err := store.Get("same"); err != nil || key != "api-key" {
		t.Fatalf("key = %q, %v", key, err)
	}
	if err := store.DeletePassword("same"); err != nil {
		t.Fatalf("delete password: %v", err)
	}
	if _, err := store.GetPassword("same"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted password = %v", err)
	}
	if key, err := store.Get("same"); err != nil || key != "api-key" {
		t.Fatalf("deleting the password removed the key: %q %v", key, err)
	}
}

func TestPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows reports synthesized permission bits")
	}
	path := filepath.Join(t.TempDir(), "nested", "secrets.db")
	store, err := Open(path, newTestBox(t, 3))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer store.Close()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("mode = %o, want 600", mode)
	}
	dirInfo, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if mode := dirInfo.Mode().Perm(); mode != 0o700 {
		t.Fatalf("dir mode = %o, want 700", mode)
	}
}

func TestOpenErrors(t *testing.T) {
	if _, err := Open("  ", newTestBox(t, 4)); err == nil {
		t.Fatal("empty path must fail")
	}
	if _, err := Open(filepath.Join(t.TempDir(), "a?b.db"), newTestBox(t, 4)); err == nil {
		t.Fatal("path with a query separator must fail")
	}
}

func TestPersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.db")
	box := newTestBox(t, 5)
	first, err := Open(path, box)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := first.Set("p", "value"); err != nil {
		t.Fatalf("set: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	second, err := Open(path, box)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer second.Close()
	value, err := second.Get("p")
	if err != nil || value != "value" {
		t.Fatalf("value = %q, %v", value, err)
	}
}

func TestRawFilesContainNoPlaintext(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secrets.db")
	store, err := Open(path, newTestBox(t, 6))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	const apiKey = "sk-raw-file-must-not-contain-this"
	const password = "gmail-raw-file-must-not-contain-this"
	if err := store.Set("p", apiKey); err != nil {
		t.Fatalf("set key: %v", err)
	}
	if err := store.SetPassword("acc", password); err != nil {
		t.Fatalf("set password: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	for _, name := range []string{"secrets.db", "secrets.db-wal", "secrets.db-shm"} {
		payload, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if bytes.Contains(payload, []byte(apiKey)) || bytes.Contains(payload, []byte(password)) {
			t.Fatalf("%s contains a plaintext secret", name)
		}
	}
}

func TestWrongKeyFailsClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.db")
	first, err := Open(path, newTestBox(t, 7))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := first.Set("p", "top-secret"); err != nil {
		t.Fatalf("set: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := Open(path, newTestBox(t, 8))
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer second.Close()
	value, err := second.Get("p")
	if err == nil {
		t.Fatalf("wrong key returned %q", value)
	}
	if !errors.Is(err, ErrDecrypt) {
		t.Fatalf("wrong key error = %v, want ErrDecrypt", err)
	}
	if value != "" {
		t.Fatalf("wrong key returned a value: %q", value)
	}
}

func TestMigratesLegacyPlaintextTable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secrets.db")
	raw, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatalf("open raw: %v", err)
	}
	if _, err := raw.Exec(`CREATE TABLE llm_keys (provider_id TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at TEXT NOT NULL)`); err != nil {
		t.Fatalf("schema: %v", err)
	}
	const secret = "sk-legacy-plaintext-must-go"
	if _, err := raw.Exec(`INSERT INTO llm_keys (provider_id, value, updated_at) VALUES ('default', ?, '2026-01-01T00:00:00Z')`, secret); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	store, err := Open(path, newTestBox(t, 9))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer store.Close()
	value, err := store.Get("default")
	if err != nil || value != secret {
		t.Fatalf("migrated value = %q, %v", value, err)
	}

	var name string
	if err := store.db.QueryRow(`SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'llm_keys'`).Scan(&name); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("legacy table still exists: %v", err)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		payload, err := os.ReadFile(path + suffix)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatalf("read %s: %v", suffix, err)
		}
		if bytes.Contains(payload, []byte(secret)) {
			t.Fatalf("%s still contains the legacy plaintext", suffix)
		}
	}
}

func TestMigrationEncryptsBeforeWriting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secrets.db")
	raw, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`CREATE TABLE llm_keys (provider_id TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO llm_keys VALUES ('p', 'secret-value', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	// Opening with a box must not leave the ciphertext equal to the value.
	store, err := Open(path, newTestBox(t, 10))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer store.Close()
	var payload []byte
	if err := store.db.QueryRow(`SELECT value FROM secrets WHERE namespace = ? AND id = 'p'`, namespaceLLM).Scan(&payload); err != nil {
		t.Fatalf("read stored value: %v", err)
	}
	if bytes.Equal(payload, []byte("secret-value")) {
		t.Fatal("migrated value was stored as plaintext")
	}
}
