// Package runstate persists when the last digest run happened.
//
// The scheduler must survive a process restart and prove that a run happened
// even when it found no new mail. usage.json cannot serve that role: it is
// only written when messages are processed, so an empty mailbox would look
// like a missing check forever.
package runstate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// State is the durable scheduler state.
type State struct {
	// LastAttempt is when the last run started, successful or not.
	LastAttempt time.Time `json:"last_attempt,omitempty"`
	// LastSuccess is when the last run completed without an error.
	LastSuccess time.Time `json:"last_success,omitempty"`
	// LastError is the message of the last failed run.
	LastError string `json:"last_error,omitempty"`
	// LastErrorAt is when that failure happened.
	LastErrorAt time.Time `json:"last_error_at,omitempty"`
}

// Store reads and writes the state file atomically.
//
// A Store is safe for concurrent use. File errors are returned to the caller,
// which logs them: losing the schedule silently would hide a broken disk.
type Store struct {
	path string
	now  func() time.Time
	mu   sync.Mutex
	file State
}

// Open loads the state file, treating a missing file as an empty state.
//
// A malformed file is reported but does not stop the application: the
// scheduler starts from zero and the next completed run rewrites the file.
func Open(path string, now func() time.Time) (*Store, error) {
	if now == nil {
		now = time.Now
	}
	store := &Store{path: path, now: now}
	payload, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return store, fmt.Errorf("runstate: read %s: %w", path, err)
	}
	var file State
	if err := json.Unmarshal(payload, &file); err != nil {
		return store, fmt.Errorf("runstate: parse %s: %w", path, err)
	}
	store.file = file
	return store, nil
}

// Snapshot returns a copy of the current state.
func (s *Store) Snapshot() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.file
}

// LastAttempt returns when the last run started, or the zero time.
func (s *Store) LastAttempt() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.file.LastAttempt
}

// Attempt records the start of a run.
func (s *Store) Attempt() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.file.LastAttempt = s.now().UTC()
	return s.writeLocked()
}

// Seed records a historical attempt when the state file is new.
//
// It keeps the existing timestamp when one is already present, so restarting
// an upgraded installation does not reset the interval.
func (s *Store) Seed(at time.Time) error {
	if at.IsZero() {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.file.LastAttempt.IsZero() {
		return nil
	}
	s.file.LastAttempt = at.UTC()
	return s.writeLocked()
}

// Success records a completed run and clears the previous error.
func (s *Store) Success() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	s.file.LastSuccess = now
	s.file.LastError = ""
	s.file.LastErrorAt = time.Time{}
	return s.writeLocked()
}

// Failure records a failed run.
func (s *Store) Failure(runErr error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.file.LastErrorAt = s.now().UTC()
	if runErr != nil {
		s.file.LastError = runErr.Error()
	}
	return s.writeLocked()
}

// writeLocked persists the state. The caller holds s.mu.
func (s *Store) writeLocked() error {
	payload, err := json.MarshalIndent(s.file, "", "  ")
	if err != nil {
		return fmt.Errorf("runstate: encode: %w", err)
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("runstate: create directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "run-state.tmp-*")
	if err != nil {
		return fmt.Errorf("runstate: create temp file: %w", err)
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("runstate: write: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("runstate: sync: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("runstate: close: %w", err)
	}
	if err := os.Rename(name, s.path); err != nil {
		return fmt.Errorf("runstate: replace: %w", err)
	}
	return nil
}
