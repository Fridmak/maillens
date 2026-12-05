//go:build windows

package main

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32              = syscall.NewLazyDLL("user32.dll")
	procEnumWindows     = user32.NewProc("EnumWindows")
	procGetWindowTextW  = user32.NewProc("GetWindowTextW")
	procIsWindowVisible = user32.NewProc("IsWindowVisible")
	procSetForeground   = user32.NewProc("SetForegroundWindow")
	procShowWindow      = user32.NewProc("ShowWindow")
	procBringToTop      = user32.NewProc("BringWindowToTop")
	procSwitchToWindow  = user32.NewProc("SwitchToThisWindow")
	procGetForeground   = user32.NewProc("GetForegroundWindow")
	procAttachInput     = user32.NewProc("AttachThreadInput")
	procWindowPID       = user32.NewProc("GetWindowThreadProcessId")
	kernel32            = syscall.NewLazyDLL("kernel32.dll")
	procOpenProcess     = kernel32.NewProc("OpenProcess")
	procProcessImage    = kernel32.NewProc("QueryFullProcessImageNameW")
	procCloseHandle     = kernel32.NewProc("CloseHandle")
	procFreeConsole     = kernel32.NewProc("FreeConsole")
	focusFound          uintptr
)

// detachConsole releases the console window so the server keeps running
// without a visible terminal.
func detachConsole() {
	procFreeConsole.Call()
}

// focusMailLens focuses the existing MailLens app window, or opens a new
// app-mode window when none is visible.
func focusMailLens(args []string) {
	// The protocol handler is a console binary; detach immediately so its
	// console window does not steal focus from the app window.
	procFreeConsole.Call()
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
	foreground, _, _ := procGetForeground.Call()
	foregroundThread, _, _ := procWindowPID.Call(foreground, 0)
	targetThread, _, _ := procWindowPID.Call(focusFound, 0)
	attached := foregroundThread != 0 && targetThread != 0 && foregroundThread != targetThread
	if attached {
		procAttachInput.Call(foregroundThread, targetThread, 1)
	}
	procShowWindow.Call(focusFound, 9) // SW_RESTORE
	procBringToTop.Call(focusFound)
	procSetForeground.Call(focusFound)
	procSwitchToWindow.Call(focusFound, 1)
	if attached {
		procAttachInput.Call(foregroundThread, targetThread, 0)
	}
	// Windows may still refuse the foreground switch. If it did, the caller
	// opens an app-mode window instead of silently doing nothing.
	time.Sleep(80 * time.Millisecond)
	current, _, _ := procGetForeground.Call()
	return current == focusFound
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
	if !strings.Contains(title, "MailLens") && !strings.Contains(title, "Дайджест почты") {
		return 1
	}
	if !isBrowserWindow(hwnd) {
		return 1
	}
	focusFound = hwnd
	return 0
})

// isBrowserWindow checks the window process so a console or editor titled
// MailLens is never raised instead of the app window.
func isBrowserWindow(hwnd uintptr) bool {
	var pid uint32
	procWindowPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return false
	}
	handle, _, _ := procOpenProcess.Call(0x1000, 0, uintptr(pid)) // PROCESS_QUERY_LIMITED_INFORMATION
	if handle == 0 {
		return false
	}
	defer procCloseHandle.Call(handle)
	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	ok, _, _ := procProcessImage.Call(handle, 0,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if ok == 0 {
		return false
	}
	name := strings.ToLower(syscall.UTF16ToString(buf[:size]))
	return strings.HasSuffix(name, `\msedge.exe`) || strings.HasSuffix(name, `\chrome.exe`)
}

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
