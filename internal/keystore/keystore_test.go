package keystore

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSetGetDelete(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "secrets.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer store.Close()

	if _, err := store.Get("free"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing key error = %v, want ErrNotFound", err)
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

func TestPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows reports synthesized permission bits")
	}
	path := filepath.Join(t.TempDir(), "nested", "secrets.db")
	store, err := Open(path)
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
	if _, err := Open("  "); err == nil {
		t.Fatal("empty path must fail")
	}
	if _, err := Open(filepath.Join(t.TempDir(), "a?b.db")); err == nil {
		t.Fatal("path with a query separator must fail")
	}
}

func TestPersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.db")
	first, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := first.Set("p", "value"); err != nil {
		t.Fatalf("set: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	second, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer second.Close()
	value, err := second.Get("p")
	if err != nil || value != "value" {
		t.Fatalf("value = %q, %v", value, err)
	}
}
