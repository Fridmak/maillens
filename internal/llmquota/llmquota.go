// Package llmquota counts daily requests to a public free model provider.
//
// The count is local and best-effort: it protects the shared free endpoint
// from a runaway digest run and lets the UI show how much of the safe daily
// budget is left. The state is a small JSON file under the data directory so
// the count survives restarts. A lost or unreadable file resets the counter,
// which is the safe direction for the user but weakens the cap for one day.
package llmquota

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// State is the request count and temporary pause of one local day.
type State struct {
	// Date is the local calendar day in YYYY-MM-DD form.
	Date string `json:"date"`
	// Requests is the number of model requests attempted that day.
	Requests int `json:"requests"`
	// Notified reports that the once-a-day warning was already sent.
	Notified bool `json:"notified"`
	// BlockedUntil is the end of a provider-requested pause in RFC3339 form.
	// It is cleared together with the counter on a new day.
	BlockedUntil string `json:"blocked_until,omitempty"`
}

// Store keeps the counter of the current day.
//
// It is safe for concurrent use: the settings page may render a snapshot
// while a background run takes a request slot.
type Store struct {
	path     string
	now      func() time.Time
	location *time.Location
	mu       sync.Mutex
	state    State
}

// Open loads the counter file, treating a missing or broken file as a fresh
// day. An empty path keeps the counter in memory only.
func Open(path string, now func() time.Time, location *time.Location) *Store {
	if now == nil {
		now = time.Now
	}
	if location == nil {
		location = time.Local
	}
	store := &Store{path: path, now: now, location: location}
	if path != "" {
		if payload, err := os.ReadFile(path); err == nil { // #nosec G304 -- data-dir path
			var loaded State
			if json.Unmarshal(payload, &loaded) == nil {
				store.state = loaded
			}
		}
	}
	store.roll()
	return store
}

// Snapshot returns today's state without changing the count.
func (s *Store) Snapshot() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.roll()
	return s.state
}

// Take reserves one request slot.
//
// The second result is false when limit is positive and today's count already
// reached it. A non-positive limit always allows the request.
func (s *Store) Take(limit int) (State, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.roll()
	if limit > 0 && s.state.Requests >= limit {
		return s.state, false
	}
	s.state.Requests++
	s.save()
	return s.state, true
}

// Block pauses requests for d and returns the new state.
//
// The pause end is stored as an absolute RFC3339 moment, so it survives a
// restart and expires even while the process is not running. A non-positive
// duration clears the pause. The daily counter is not changed.
func (s *Store) Block(d time.Duration) State {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.roll()
	if d <= 0 {
		s.state.BlockedUntil = ""
	} else {
		s.state.BlockedUntil = s.now().Add(d).UTC().Format(time.RFC3339)
	}
	s.save()
	return s.state
}

// Blocked reports whether requests are paused right now.
func (s *Store) Blocked() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.roll()
	until := blockedUntil(s.state)
	return !until.IsZero() && s.now().Before(until)
}

// BlockedUntilTime returns the end of the current pause, or the zero time.
func (s *Store) BlockedUntilTime() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.roll()
	return blockedUntil(s.state)
}

// blockedUntil parses the stored pause end; a broken value means no pause.
func blockedUntil(state State) time.Time {
	text := state.BlockedUntil
	if text == "" {
		return time.Time{}
	}
	moment, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return time.Time{}
	}
	return moment
}

// ClaimNotification reports whether this caller is the first to warn today.
//
// The flag is stored in the counter file, so a run that starts later on the
// same day does not repeat the notification.
func (s *Store) ClaimNotification() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.roll()
	if s.state.Notified {
		return false
	}
	s.state.Notified = true
	s.save()
	return true
}

// roll resets the state when the local day changed and drops an expired pause.
func (s *Store) roll() {
	today := s.now().In(s.location).Format("2006-01-02")
	if s.state.Date != today {
		s.state = State{Date: today}
		s.save()
		return
	}
	if until := blockedUntil(s.state); !until.IsZero() && !s.now().Before(until) {
		s.state.BlockedUntil = ""
		s.save()
	}
}

// save writes the state atomically; a failure leaves the in-memory counter
// authoritative for this process, so the cap is still enforced while running.
func (s *Store) save() {
	if s.path == "" {
		return
	}
	payload, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return
	}
	payload = append(payload, '\n')
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	defer func() {
		if tmpName != "" {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return
	}
	if err := tmp.Close(); err != nil {
		return
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return
	}
	tmpName = ""
	_ = os.Chmod(s.path, 0o600)
}
