// Package notify delivers desktop notifications behind a small interface.
//
// The Windows implementation shows a toast through PowerShell, so the rest of
// the program never imports a Windows-specific package and tests can replace
// the runner. A no-op implementation keeps the non-Windows builds and tests
// free of stubs in every caller.
package notify

import (
	"strings"

	"github.com/Fridmak/maillens/internal/domain"
)

// Level is the least important mail that still produces a notification.
//
// The zero value behaves like LevelOff only after Normalize; a missing setting
// in an older config is upgraded to LevelLow so an update never silently stops
// the notifications the user already had.
type Level string

const (
	// LevelOff disables notifications for new mail.
	LevelOff Level = "off"
	// LevelHigh notifies only about important mail.
	LevelHigh Level = "high"
	// LevelMedium notifies about important and medium mail.
	LevelMedium Level = "medium"
	// LevelLow notifies about every new message.
	LevelLow Level = "low"
)

// Valid reports whether the value is one of the documented levels.
func (l Level) Valid() bool {
	switch l {
	case LevelOff, LevelHigh, LevelMedium, LevelLow:
		return true
	default:
		return false
	}
}

// Normalize maps an unknown or empty value to LevelLow.
//
// LevelLow keeps the behaviour of versions before the setting existed: every
// new card produced a notification.
func (l Level) Normalize() Level {
	if l.Valid() {
		return l
	}
	return LevelLow
}

// ParseLevel maps a config or form value to a level.
//
// An empty or unknown value becomes LevelLow; callers that must reject bad
// input check Valid before calling this.
func ParseLevel(value string) Level {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case string(LevelOff):
		return LevelOff
	case string(LevelHigh):
		return LevelHigh
	case string(LevelMedium):
		return LevelMedium
	case string(LevelLow):
		return LevelLow
	default:
		return LevelLow
	}
}

// Allows reports whether a message with the given importance is worth a
// notification at this level.
//
// An unknown importance counts as low, so a classifier bug never hides mail
// that the user asked to hear about. LevelOff allows nothing.
func (l Level) Allows(importance domain.Importance) bool {
	switch l.Normalize() {
	case LevelOff:
		return false
	case LevelHigh:
		return importance == domain.ImportanceHigh
	case LevelMedium:
		return importance == domain.ImportanceHigh || importance == domain.ImportanceMedium
	default:
		return true
	}
}
