//go:build windows

package winwindow

import (
	"strings"
	"testing"
)

func TestActivateZeroHandleIsGone(t *testing.T) {
	if got := Activate(Info{}); got != Gone {
		t.Fatalf("Activate(zero) = %v, want Gone", got)
	}
}

func TestFlashZeroHandleIsNoop(t *testing.T) {
	Flash(Info{})
}

func TestEnumerateReturnsVisibleTitledWindows(t *testing.T) {
	windows, err := Enumerate()
	if err != nil {
		t.Fatalf("Enumerate: %v", err)
	}
	for _, window := range windows {
		if window.Handle == 0 {
			t.Error("enumerated a window with a zero handle")
		}
		if window.PID == 0 {
			t.Errorf("window %#x has no process id", window.Handle)
		}
		if !window.Visible {
			t.Errorf("window %#x is not visible", window.Handle)
		}
		if strings.TrimSpace(window.Title) == "" {
			t.Errorf("window %#x has an empty title", window.Handle)
		}
		if window.Class == "" {
			t.Errorf("window %#x has an empty class", window.Handle)
		}
	}
}
