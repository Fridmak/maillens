// Package winwindow identifies and activates the MailLens app window.
//
// MailLens runs inside an Edge or Chrome app-mode window, so a window is
// selected by three independent conditions: its process is a supported
// browser, its class is Chromium's top-level window class, and its title ends
// with the MailLens marker. An ordinary browser tab can carry the marker in
// the middle of its title, but never at the end, so it is never selected.
//
// Info, Policy, Rank and Result are platform-independent and tested on every
// OS. Enumerate, Activate and Flash are implemented on Windows and stubbed
// elsewhere, so the package builds on any platform.
package winwindow

import (
	"fmt"
	"strings"

	"github.com/Fridmak/maillens/internal/uimark"
)

// DefaultClass is the top-level window class that Chromium browsers register
// for their windows.
const DefaultClass = "Chrome_WidgetWin_1"

// defaultClasses and defaultImages back the zero-value Policy. They are never
// modified; accessors copy them before returning.
var (
	defaultClasses = []string{DefaultClass}
	defaultImages  = []string{"msedge.exe", "chrome.exe"}
)

// Info describes one top-level window.
type Info struct {
	// Handle is the native window handle (HWND).
	Handle uintptr
	// PID is the identifier of the process that owns the window.
	PID uint32
	// Class is the window class name, for example DefaultClass.
	Class string
	// Title is the window title as returned by GetWindowTextW.
	Title string
	// Image is the full executable path of the owning process. It is empty
	// when the process cannot be opened, for example because it runs with
	// higher privileges; such a window never matches a Policy.
	Image string
	// Visible reports whether the window is visible.
	Visible bool
	// Minimized reports whether the window is minimized (iconic).
	Minimized bool
}

// Policy selects the windows MailLens may raise.
//
// The zero value is usable and accepts a visible Edge or Chrome window whose
// title ends with the default marker. Empty fields fall back to those
// defaults instead of matching everything, so an incomplete policy fails
// closed.
type Policy struct {
	// TitleSuffix is the required title suffix; empty means
	// uimark.TitleSuffix.
	TitleSuffix string
	// Classes lists accepted window class names, compared case-insensitively;
	// empty means DefaultClass.
	Classes []string
	// Images lists accepted executable file names, compared case-insensitively
	// and without directories; empty means msedge.exe and chrome.exe.
	Images []string
}

// DefaultPolicy returns the policy for a MailLens app-mode window.
func DefaultPolicy() Policy {
	return Policy{
		TitleSuffix: uimark.TitleSuffix,
		Classes:     append([]string(nil), defaultClasses...),
		Images:      append([]string(nil), defaultImages...),
	}
}

// Match reports whether info is a MailLens app window accepted by the policy.
//
// The window must be visible, its class and executable name must be allowed,
// and its title must end with the marker. A minimized window still matches: it
// can be restored, and Rank prefers a non-minimized window when several match.
func (p Policy) Match(info Info) bool {
	if !info.Visible {
		return false
	}
	if !uimark.MatchesSuffix(info.Title, p.suffix()) {
		return false
	}
	return p.matchClass(info.Class) && p.matchImage(info.Image)
}

// suffix returns the configured marker or the default one.
func (p Policy) suffix() string {
	if p.TitleSuffix == "" {
		return uimark.TitleSuffix
	}
	return p.TitleSuffix
}

// matchClass reports whether class is one of the accepted classes.
func (p Policy) matchClass(class string) bool {
	class = strings.TrimSpace(class)
	if class == "" {
		return false
	}
	classes := p.Classes
	if len(classes) == 0 {
		classes = defaultClasses
	}
	for _, candidate := range classes {
		if strings.EqualFold(class, strings.TrimSpace(candidate)) {
			return true
		}
	}
	return false
}

// matchImage reports whether image names one of the accepted executables.
func (p Policy) matchImage(image string) bool {
	name := imageName(strings.TrimSpace(image))
	if name == "" {
		return false
	}
	images := p.Images
	if len(images) == 0 {
		images = defaultImages
	}
	for _, candidate := range images {
		if strings.EqualFold(name, imageName(strings.TrimSpace(candidate))) {
			return true
		}
	}
	return false
}

// imageName returns the executable file name without its directory.
//
// Info.Image from Win32 uses backslashes, while tests and callers on other
// platforms may use forward slashes. Both separators are handled here instead
// of using filepath.Base, whose behavior depends on the host OS.
func imageName(image string) string {
	if index := strings.LastIndexAny(image, `/\`); index >= 0 {
		return image[index+1:]
	}
	return image
}

// Rank picks the window to raise among candidates that already match a Policy.
//
// A non-minimized window is preferred over a minimized one. Among equally
// restored windows the first candidate wins, because Enumerate returns windows
// in Z-order and the topmost window is the one the user saw last. An empty
// slice reports false and a zero Info.
func Rank(candidates []Info) (Info, bool) {
	if len(candidates) == 0 {
		return Info{}, false
	}
	for _, candidate := range candidates {
		if !candidate.Minimized {
			return candidate, true
		}
	}
	return candidates[0], true
}

// Result reports what Activate achieved.
//
// The zero value is not a result: a caller that forgets to store the returned
// value must not read it as Focused.
type Result int

const (
	// Focused means the window became the foreground window.
	Focused Result = iota + 1
	// Refused means the window is alive but Windows kept another window in the
	// foreground; Activate flashed the window instead.
	Refused
	// Gone means the window no longer exists.
	Gone
)

// String returns the lowercase result name used in logs.
func (r Result) String() string {
	switch r {
	case Focused:
		return "focused"
	case Refused:
		return "refused"
	case Gone:
		return "gone"
	default:
		return fmt.Sprintf("Result(%d)", int(r))
	}
}
