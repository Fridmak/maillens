// Package uistate stores where the running MailLens server listens.
//
// A second launch must find the first one instead of starting another server
// and failing on a busy port. The file is written after Listen and removed on
// a clean shutdown; a stale file is detected by probing /health.
package uistate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// State describes one running server.
type State struct {
	BaseURL string `json:"base_url"`
	PID     int    `json:"pid"`
	Config  string `json:"config,omitempty"`
	Exe     string `json:"exe,omitempty"`
	Version string `json:"version,omitempty"`
	Started string `json:"started,omitempty"`
}

// Path returns the default location under the user's local app data.
func Path() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "MailLens", "ui.json")
}

// Read loads the state file.
func Read(path string) (State, error) {
	payload, err := os.ReadFile(path)
	if err != nil {
		return State{}, fmt.Errorf("uistate: read: %w", err)
	}
	var state State
	if err := json.Unmarshal(payload, &state); err != nil {
		return State{}, fmt.Errorf("uistate: parse: %w", err)
	}
	return state, nil
}

// Write stores the state atomically.
func Write(path string, state State) error {
	if state.Started == "" {
		state.Started = time.Now().UTC().Format(time.RFC3339)
	}
	payload, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("uistate: encode: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("uistate: create dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "ui.tmp-*")
	if err != nil {
		return fmt.Errorf("uistate: temp file: %w", err)
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("uistate: write: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("uistate: close: %w", err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("uistate: replace: %w", err)
	}
	return nil
}

// Remove deletes the state file, ignoring a missing file.
func Remove(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("uistate: remove: %w", err)
	}
	return nil
}
