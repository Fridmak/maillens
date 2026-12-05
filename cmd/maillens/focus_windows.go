//go:build windows

package main

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"
)

var (
	user32              = syscall.NewLazyDLL("user32.dll")
	procEnumWindows     = user32.NewProc("EnumWindows")
	procGetWindowTextW  = user32.NewProc("GetWindowTextW")
	procIsWindowVisible = user32.NewProc("IsWindowVisible")
	procSetForeground   = user32.NewProc("SetForegroundWindow")
	procShowWindow      = user32.NewProc("ShowWindow")
	focusFound          uintptr
)

// focusMailLens focuses the existing MailLens app window, or opens a new
// app-mode window when none is visible.
func focusMailLens(args []string) {
	target := "http://127.0.0.1:47821/"
	for _, arg := range args {
		parsed, err := url.Parse(arg)
		if err != nil || parsed.Scheme != "maillens" {
			continue
		}
		if raw := parsed.Query().Get("url"); isLoopbackURL(raw) {
			target = raw
		}
	}
	if focusExistingWindow() {
		return
	}
	openBrowser(target)
}

// isLoopbackURL accepts only the local digest URL passed by the toast.
func isLoopbackURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return false
	}
	switch strings.ToLower(parsed.Hostname()) {
	case "127.0.0.1", "localhost", "::1":
		return true
	default:
		return false
	}
}

// focusExistingWindow restores and raises the first visible window whose title
// contains MailLens.
func focusExistingWindow() bool {
	focusFound = 0
	procEnumWindows.Call(focusWindowCallback, 0)
	if focusFound == 0 {
		return false
	}
	procShowWindow.Call(focusFound, 9) // SW_RESTORE
	procSetForeground.Call(focusFound)
	return true
}

var focusWindowCallback = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
	visible, _, _ := procIsWindowVisible.Call(hwnd)
	if visible == 0 {
		return 1
	}
	buf := make([]uint16, 512)
	length, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if length == 0 {
		return 1
	}
	title := syscall.UTF16ToString(buf)
	if strings.Contains(title, "MailLens") || strings.Contains(title, "Дайджест почты") {
		focusFound = hwnd
		return 0
	}
	return 1
})

// registerProtocol adds a per-user maillens:// handler used by toast clicks.
func registerProtocol() error {
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable: %w", err)
	}
	command := fmt.Sprintf(`"%s" --focus "%%1"`, executable)
	steps := [][]string{
		{"add", `HKCU\Software\Classes\maillens`, "/ve", "/d", "URL:MailLens", "/f"},
		{"add", `HKCU\Software\Classes\maillens`, "/v", "URL Protocol", "/d", "", "/f"},
		{"add", `HKCU\Software\Classes\maillens\shell\open\command`, "/ve", "/d", command, "/f"},
	}
	for _, step := range steps {
		output, err := exec.Command("reg.exe", step...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(output)))
		}
	}
	return nil
}
