package runstate

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStorePersistsAcrossReopen(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "run-state.json")
	store, err := Open(path, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Attempt(); err != nil {
		t.Fatal(err)
	}
	if err := store.Failure(errors.New("imap: timeout")); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(path, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	state := reopened.Snapshot()
	if !state.LastAttempt.Equal(now) {
		t.Fatalf("LastAttempt = %s, want %s", state.LastAttempt, now)
	}
	if state.LastError != "imap: timeout" {
		t.Fatalf("LastError = %q", state.LastError)
	}
	if !state.LastErrorAt.Equal(now) {
		t.Fatalf("LastErrorAt = %s", state.LastErrorAt)
	}
}

func TestSuccessClearsFailure(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store, err := Open(filepath.Join(t.TempDir(), "run-state.json"), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Failure(errors.New("boom")); err != nil {
		t.Fatal(err)
	}
	if err := store.Success(); err != nil {
		t.Fatal(err)
	}
	state := store.Snapshot()
	if state.LastError != "" || !state.LastErrorAt.IsZero() {
		t.Fatalf("failure not cleared: %+v", state)
	}
	if !state.LastSuccess.Equal(now) {
		t.Fatalf("LastSuccess = %s", state.LastSuccess)
	}
}

func TestOpenToleratesBrokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-state.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path, time.Now)
	if err == nil {
		t.Fatal("expected a parse error for a broken file")
	}
	if store == nil {
		t.Fatal("a broken file must still return a usable store")
	}
	if !store.LastAttempt().IsZero() {
		t.Fatal("broken file produced an attempt time")
	}
}
