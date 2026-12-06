package uistate

import (
	"path/filepath"
	"testing"
)

func TestWriteReadRemove(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ui.json")
	if err := Write(path, State{BaseURL: "http://127.0.0.1:47821/", PID: 42, Version: "1.1.0"}); err != nil {
		t.Fatal(err)
	}
	state, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if state.BaseURL != "http://127.0.0.1:47821/" || state.PID != 42 {
		t.Fatalf("state = %+v", state)
	}
	if state.Started == "" {
		t.Fatal("started timestamp is empty")
	}
	if err := Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(path); err == nil {
		t.Fatal("removed file is still readable")
	}
	if err := Remove(path); err != nil {
		t.Fatalf("second remove: %v", err)
	}
}
