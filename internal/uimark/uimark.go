// Package uimark defines the window title marker that identifies a MailLens
// window.
//
// Every page title ends with TitleSuffix (" — MailLens"), and the Windows
// focus code accepts only titles that end with that suffix. A browser tab
// titled "... — MailLens — Личный: Microsoft Edge" carries the app name in the
// middle and is deliberately rejected: raising that tab's window would steal
// focus from an ordinary browser session.
package uimark

import (
	"strings"
	"unicode"
)

// TitleSuffix is the marker that every MailLens page title ends with.
const TitleSuffix = " — MailLens"

// appName is the bare application name used when a page has no name.
const appName = "MailLens"

// Title returns the window title for page.
//
// The page name is trimmed and TitleSuffix is appended unless the name already
// ends with it, so Title is idempotent for every non-empty name. An empty page
// name is the one exception: Title returns "MailLens" without the suffix,
// because "MailLens — MailLens" would name the application twice and the
// suffix exists to separate a page name from the application name. Such a
// title is not recognized by Matches, so a caller that needs the window to be
// found later must always pass a non-empty page name.
func Title(page string) string {
	name := strings.TrimSpace(page)
	if name == "" {
		return appName
	}
	if strings.HasSuffix(name, TitleSuffix) {
		return name
	}
	return name + TitleSuffix
}

// Matches reports whether title identifies a MailLens window.
//
// Trailing whitespace is ignored because Windows may preserve it in a window
// title. The comparison is case-sensitive: the marker belongs to MailLens, and
// a program that writes " — maillens" must not be raised in its place.
func Matches(title string) bool {
	return MatchesSuffix(title, TitleSuffix)
}

// MatchesSuffix reports whether title ends with suffix after trailing
// whitespace is trimmed.
//
// An empty suffix reports false for every title: it would match any window, so
// the marker must always be explicit.
func MatchesSuffix(title, suffix string) bool {
	if suffix == "" {
		return false
	}
	return strings.HasSuffix(strings.TrimRightFunc(title, unicode.IsSpace), suffix)
}
