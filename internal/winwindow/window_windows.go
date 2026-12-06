//go:build windows

package winwindow

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procEnumWindows              = user32.NewProc("EnumWindows")
	procGetWindowTextLengthW     = user32.NewProc("GetWindowTextLengthW")
	procGetWindowTextW           = user32.NewProc("GetWindowTextW")
	procGetClassNameW            = user32.NewProc("GetClassNameW")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procIsIconic                 = user32.NewProc("IsIconic")
	procIsWindow                 = user32.NewProc("IsWindow")
	procShowWindow               = user32.NewProc("ShowWindow")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procBringWindowToTop         = user32.NewProc("BringWindowToTop")
	procAttachThreadInput        = user32.NewProc("AttachThreadInput")
	procGetWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
	procFlashWindowEx            = user32.NewProc("FlashWindowEx")

	procOpenProcess               = kernel32.NewProc("OpenProcess")
	procQueryFullProcessImageName = kernel32.NewProc("QueryFullProcessImageNameW")
	procCloseHandle               = kernel32.NewProc("CloseHandle")
	procGetCurrentThreadID        = kernel32.NewProc("GetCurrentThreadId")
)

const (
	swShow    = 5
	swRestore = 9

	processQueryLimitedInformation = 0x1000

	// focusTimeout bounds the wait for the foreground switch. Windows performs
	// the switch asynchronously, so SetForegroundWindow's return value alone is
	// not proof that the window was raised.
	focusTimeout = 600 * time.Millisecond
	focusPoll    = 20 * time.Millisecond

	// titleBufferChars caps the title of one window. MailLens page names are
	// short, so a longer title belongs to another window and is only inspected
	// to be rejected.
	titleBufferChars = 2048
	classBufferChars = 256
	imageBufferChars = 1024

	flashAll               = 0x00000003
	flashTimerNoForeground = 0x0000000C
)

// flashWindowInfo mirrors the Win32 FLASHWINFO structure.
type flashWindowInfo struct {
	Size    uint32
	Window  uintptr
	Flags   uint32
	Count   uint32
	Timeout uint32
}

// enumSink collects windows during one Enumerate call.
//
// EnumWindows passes no caller data to its callback, so the collector is
// package state; enumMu serializes callers and keeps concurrent enumerations
// from mixing their results.
var (
	enumMu   sync.Mutex
	enumSink []Info
)

// enumCallback appends one visible, titled window to enumSink.
var enumCallback = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
	if info, ok := inspect(hwnd); ok {
		enumSink = append(enumSink, info)
	}
	return 1
})

// Enumerate returns every visible top-level window with a non-empty title.
//
// The result follows the Z-order in which EnumWindows reports the windows, so
// the first entries are the windows closest to the user. A window whose
// process cannot be opened, for example because it runs elevated, is returned
// with an empty Image and is rejected by Policy.
//
// Enumerate serializes concurrent calls because the Win32 callback has no
// per-call context.
func Enumerate() ([]Info, error) {
	enumMu.Lock()
	defer enumMu.Unlock()

	enumSink = enumSink[:0]
	ok, _, callErr := procEnumWindows.Call(enumCallback, 0)
	windows := append([]Info(nil), enumSink...)
	enumSink = enumSink[:0]
	if ok == 0 {
		return nil, fmt.Errorf("winwindow: enumerate windows: %w", callErr)
	}
	return windows, nil
}

// inspect reads the fields of one window and reports whether it is visible and
// titled.
func inspect(hwnd uintptr) (Info, bool) {
	if visible, _, _ := procIsWindowVisible.Call(hwnd); visible == 0 {
		return Info{}, false
	}
	title := windowText(hwnd)
	if strings.TrimSpace(title) == "" {
		return Info{}, false
	}
	pid := windowPID(hwnd)
	if pid == 0 {
		return Info{}, false
	}
	return Info{
		Handle:    hwnd,
		PID:       pid,
		Class:     windowClass(hwnd),
		Title:     title,
		Image:     processImage(pid),
		Visible:   true,
		Minimized: isIconic(hwnd),
	}, true
}

// windowText returns the window title. GetWindowTextLengthW sizes the buffer
// first, so a long title is not cut before its suffix can be checked.
func windowText(hwnd uintptr) string {
	length, _, _ := procGetWindowTextLengthW.Call(hwnd)
	if length == 0 {
		return ""
	}
	if length > titleBufferChars {
		length = titleBufferChars
	}
	buffer := make([]uint16, length+1)
	copied, _, _ := procGetWindowTextW.Call(hwnd,
		uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)))
	return syscall.UTF16ToString(buffer[:copied])
}

// windowClass returns the window class name.
func windowClass(hwnd uintptr) string {
	buffer := make([]uint16, classBufferChars)
	copied, _, _ := procGetClassNameW.Call(hwnd,
		uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)))
	return syscall.UTF16ToString(buffer[:copied])
}

// windowPID returns the process identifier that owns the window.
func windowPID(hwnd uintptr) uint32 {
	var pid uint32
	procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return pid
}

// processImage returns the full executable path of pid, or an empty string
// when the process cannot be queried.
func processImage(pid uint32) string {
	handle, _, _ := procOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(pid))
	if handle == 0 {
		return ""
	}
	defer procCloseHandle.Call(handle)

	buffer := make([]uint16, imageBufferChars)
	size := uint32(imageBufferChars)
	ok, _, _ := procQueryFullProcessImageName.Call(handle, 0,
		uintptr(unsafe.Pointer(&buffer[0])), uintptr(unsafe.Pointer(&size)))
	if ok == 0 {
		return ""
	}
	if size > imageBufferChars {
		size = imageBufferChars
	}
	return syscall.UTF16ToString(buffer[:size])
}

// Activate raises the window described by info and reports the outcome.
//
// The calling thread is locked to the OS thread because AttachThreadInput and
// SetForegroundWindow act on the input queue of the calling thread. A
// minimized window is restored and a hidden one is shown first. If Windows
// still keeps another window in the foreground after the attempt, the window
// is flashed and Refused is returned; the caller must not open a second window
// in that case. A window that no longer exists yields Gone.
func Activate(info Info) Result {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hwnd := info.Handle
	if !windowExists(hwnd) {
		return Gone
	}
	reveal(hwnd)
	if foregroundWindow() == hwnd {
		return Focused
	}

	foregroundTID := windowThread(foregroundWindow())
	targetTID := windowThread(hwnd)
	currentTID, _, _ := procGetCurrentThreadID.Call()

	attachedForeground := attachThread(currentTID, foregroundTID)
	attachedTarget := false
	if targetTID != foregroundTID {
		attachedTarget = attachThread(currentTID, targetTID)
	}

	procBringWindowToTop.Call(hwnd)
	raised, _, _ := procSetForegroundWindow.Call(hwnd)

	// Detach in reverse order so every thread returns to its original input
	// queue even when the switch failed.
	if attachedTarget {
		procAttachThreadInput.Call(currentTID, targetTID, 0)
	}
	if attachedForeground {
		procAttachThreadInput.Call(currentTID, foregroundTID, 0)
	}

	if raised == 0 && !windowExists(hwnd) {
		return Gone
	}
	if waitForForeground(hwnd) {
		return Focused
	}
	if !windowExists(hwnd) {
		return Gone
	}
	Flash(info)
	return Refused
}

// attachThread connects the input queue of currentTID to otherTID and reports
// whether the connection was made.
func attachThread(currentTID, otherTID uintptr) bool {
	if currentTID == 0 || otherTID == 0 || currentTID == otherTID {
		return false
	}
	ok, _, _ := procAttachThreadInput.Call(currentTID, otherTID, 1)
	return ok != 0
}

// reveal restores a minimized window or shows a hidden one.
func reveal(hwnd uintptr) {
	if isIconic(hwnd) {
		procShowWindow.Call(hwnd, swRestore)
		return
	}
	if visible, _, _ := procIsWindowVisible.Call(hwnd); visible == 0 {
		procShowWindow.Call(hwnd, swShow)
	}
}

// waitForForeground reports whether hwnd became the foreground window within
// focusTimeout.
func waitForForeground(hwnd uintptr) bool {
	deadline := time.Now().Add(focusTimeout)
	for {
		if foregroundWindow() == hwnd {
			return true
		}
		if !windowExists(hwnd) {
			return false
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(focusPoll)
	}
}

// Flash flashes the window's taskbar button until it reaches the foreground.
//
// It is a no-op when the window no longer exists.
func Flash(info Info) {
	if !windowExists(info.Handle) {
		return
	}
	flashInfo := flashWindowInfo{
		Size:   uint32(unsafe.Sizeof(flashWindowInfo{})),
		Window: info.Handle,
		Flags:  flashAll | flashTimerNoForeground,
	}
	procFlashWindowEx.Call(uintptr(unsafe.Pointer(&flashInfo)))
}

// windowExists reports whether hwnd is a live window handle.
func windowExists(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	ok, _, _ := procIsWindow.Call(hwnd)
	return ok != 0
}

// foregroundWindow returns the current foreground window, or zero.
func foregroundWindow() uintptr {
	hwnd, _, _ := procGetForegroundWindow.Call()
	return hwnd
}

// windowThread returns the identifier of the thread that owns hwnd.
func windowThread(hwnd uintptr) uintptr {
	if hwnd == 0 {
		return 0
	}
	thread, _, _ := procGetWindowThreadProcessID.Call(hwnd, 0)
	return thread
}

// isIconic reports whether the window is minimized.
func isIconic(hwnd uintptr) bool {
	iconic, _, _ := procIsIconic.Call(hwnd)
	return iconic != 0
}
