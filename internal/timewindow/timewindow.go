// Package timewindow resolves the mail window from user settings.
//
// One calendar date must mean the same thing on every platform. The cutoff is
// therefore always midnight in the user's location, never UTC and never the
// process location: the Android WebView reports Go's time.Local as UTC, so
// relying on it would shift the window by the device offset.
package timewindow

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Mode tells which setting produced the window.
type Mode uint8

const (
	// ModeCutoff means a fixed calendar date was configured.
	ModeCutoff Mode = iota
	// ModeDays means a rolling lookback of DaysBack days was configured.
	ModeDays
)

// searchSlack widens the IMAP search by one day.
//
// IMAP SINCE has daily precision and compares the server's INTERNALDATE,
// while the window is checked against the Date header. Searching one day
// earlier keeps messages received shortly after midnight in the result; the
// exact boundary is enforced locally by Contains.
const searchSlackDays = 1

// Window is a resolved, inclusive lower bound for mail dates.
type Window struct {
	// From is the first moment inside the window.
	From time.Time
	// Location is the user's time zone.
	Location *time.Location
	// Mode records which setting produced the window.
	Mode Mode
	// Cutoff is the configured calendar date for ModeCutoff.
	Cutoff string
	// DaysBack is the configured lookback for ModeDays.
	DaysBack int
}

// Resolve turns the configured cutoff or lookback into a window.
//
// A non-empty cutoff wins over daysBack. Cutoff is parsed as the start of that
// calendar day in loc. DaysBack counts whole local days back from the start of
// today, so "7" means the window starts at midnight seven days ago.
//
// Resolve returns an error for a nil location, an invalid date, or a
// non-positive daysBack when no cutoff is set. Silently falling back to UTC or
// to a default lookback would hide configuration mistakes.
func Resolve(now time.Time, loc *time.Location, cutoff string, daysBack int) (Window, error) {
	if loc == nil {
		return Window{}, errors.New("timewindow: location is required")
	}
	text := strings.TrimSpace(cutoff)
	if text != "" {
		day, err := ParseDate(text, loc)
		if err != nil {
			return Window{}, err
		}
		return Window{From: day, Location: loc, Mode: ModeCutoff, Cutoff: text}, nil
	}
	if daysBack <= 0 {
		return Window{}, fmt.Errorf("timewindow: days_back must be positive, got %d", daysBack)
	}
	local := now.In(loc)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc).
		AddDate(0, 0, -daysBack)
	return Window{From: start, Location: loc, Mode: ModeDays, DaysBack: daysBack}, nil
}

// ParseDate parses a YYYY-MM-DD calendar date at midnight in loc.
func ParseDate(text string, loc *time.Location) (time.Time, error) {
	if loc == nil {
		return time.Time{}, errors.New("timewindow: location is required")
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return time.Time{}, errors.New("timewindow: date is empty")
	}
	moment, err := time.ParseInLocation("2006-01-02", trimmed, loc)
	if err != nil {
		return time.Time{}, fmt.Errorf("timewindow: date %q: %w", text, err)
	}
	return moment, nil
}

// Valid reports whether the window can be used for filtering.
func (w Window) Valid() bool {
	return w.Location != nil && !w.From.IsZero()
}

// Contains reports whether a mail date belongs to the window.
//
// A zero date is treated as unknown and kept: hiding mail because its Date
// header is unparseable would silently lose messages.
func (w Window) Contains(moment time.Time) bool {
	if !w.Valid() || moment.IsZero() {
		return true
	}
	return !moment.Before(w.From)
}

// SearchFrom is the date to pass to IMAP SEARCH SINCE.
//
// It is one local day earlier than From. The extra day compensates for the
// difference between INTERNALDATE and the Date header, so the exact check can
// stay local and inclusive.
func (w Window) SearchFrom() time.Time {
	if !w.Valid() {
		return w.From
	}
	local := w.From.In(w.Location)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, w.Location).
		AddDate(0, 0, -searchSlackDays)
}

// FiltersDisplay reports whether the window hides already stored cards.
//
// A fixed cutoff defines what the user asked to see, so stored cards older
// than it are hidden. A rolling lookback only limits fetching: cards that were
// already collected stay visible until they are marked as read.
func (w Window) FiltersDisplay() bool {
	return w.Mode == ModeCutoff && w.Valid()
}

// DisplayCutoff returns the calendar date shown in the page header.
func (w Window) DisplayCutoff() string {
	if w.Mode != ModeCutoff {
		return ""
	}
	return w.Cutoff
}

// ZoneLabel returns a human-readable zone name and offset.
func (w Window) ZoneLabel() string {
	if w.Location == nil {
		return ""
	}
	name, offset := w.From.In(w.Location).Zone()
	sign := "+"
	if offset < 0 {
		sign = "-"
		offset = -offset
	}
	return fmt.Sprintf("%s (UTC%s%02d:%02d)", name, sign, offset/3600, offset%3600/60)
}
