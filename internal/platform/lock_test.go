package platform

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAcquireCreatesLockWithPID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.lock")
	lock, err := Acquire(path, time.Hour)
	if err != nil {
		t.Fatalf("Acquire returned an error: %v", err)
	}
	defer func() {
		if err := lock.Release(); err != nil {
			t.Errorf("Release returned an error: %v", err)
		}
	}()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("lock file is unreadable: %v", err)
	}
	pid := strings.TrimSpace(string(data))
	if pid != strconv.Itoa(os.Getpid()) {
		t.Errorf("lock file contains pid %q, want %d", pid, os.Getpid())
	}
	if !Active(path, time.Hour) {
		t.Error("Active is false for a fresh lock")
	}
}

func TestAcquireRejectsSecondRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.lock")
	lock, err := Acquire(path, time.Hour)
	if err != nil {
		t.Fatalf("first Acquire returned an error: %v", err)
	}
	defer func() { _ = lock.Release() }()

	second, err := Acquire(path, time.Hour)
	if err == nil {
		_ = second.Release()
		t.Fatal("second Acquire succeeded while the lock was held")
	}
	if !strings.Contains(err.Error(), "held by pid "+strconv.Itoa(os.Getpid())) {
		t.Errorf("error %q does not name the holder", err)
	}
}

func TestAcquireTakesOverStaleLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.lock")
	if err := os.WriteFile(path, []byte("999\n"), 0o600); err != nil {
		t.Fatalf("write stale lock: %v", err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatalf("age the lock: %v", err)
	}
	if Active(path, 30*time.Minute) {
		t.Error("stale lock is reported as active")
	}
	lock, err := Acquire(path, 30*time.Minute)
	if err != nil {
		t.Fatalf("Acquire did not take over the stale lock: %v", err)
	}
	defer func() { _ = lock.Release() }()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("lock file is unreadable: %v", err)
	}
	if !strings.Contains(string(data), strconv.Itoa(os.Getpid())) {
		t.Errorf("stale lock was not replaced, content is %q", string(data))
	}
}

func TestAcquireValidation(t *testing.T) {
	if _, err := Acquire("", time.Hour); err == nil {
		t.Error("Acquire accepted an empty path")
	}
	if _, err := Acquire("   ", time.Hour); err == nil {
		t.Error("Acquire accepted a blank path")
	}
	path := filepath.Join(t.TempDir(), "run.lock")
	if _, err := Acquire(path, 0); err == nil {
		t.Error("Acquire accepted a zero stale duration")
	}
	if _, err := Acquire(path, -time.Minute); err == nil {
		t.Error("Acquire accepted a negative stale duration")
	}
	missing := filepath.Join(t.TempDir(), "missing", "run.lock")
	if _, err := Acquire(missing, time.Hour); err == nil {
		t.Error("Acquire succeeded in a missing directory")
	}
}

func TestReleaseIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.lock")
	lock, err := Acquire(path, time.Hour)
	if err != nil {
		t.Fatalf("Acquire returned an error: %v", err)
	}
	if err := lock.Release(); err != nil {
		t.Fatalf("Release returned an error: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("lock file still exists after Release: %v", err)
	}
	if err := lock.Release(); err != nil {
		t.Errorf("second Release returned an error: %v", err)
	}
	var nilLock *Lock
	if err := nilLock.Release(); err != nil {
		t.Errorf("Release on nil returned an error: %v", err)
	}
}

func TestActive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.lock")
	if Active(path, time.Hour) {
		t.Error("Active is true for a missing file")
	}
	if err := os.WriteFile(path, []byte("1\n"), 0o600); err != nil {
		t.Fatalf("write lock: %v", err)
	}
	if !Active(path, time.Hour) {
		t.Error("Active is false for a fresh file")
	}
	if !Active(path, 0) {
		t.Error("Active with a zero stale duration is false for an existing file")
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatalf("age the lock: %v", err)
	}
	if Active(path, time.Hour) {
		t.Error("Active is true for a stale file")
	}
}
