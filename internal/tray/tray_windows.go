//go:build windows

package tray

import (
	"errors"
	"os"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	wmClose       = 0x0010
	wmDestroy     = 0x0002
	wmCommand     = 0x0111
	wmNull        = 0x0000
	wmApp         = 0x8000
	wmContextMenu = 0x007B
	wmLButtonUp   = 0x0202
	wmLButtonDbl  = 0x0203
	wmRButtonUp   = 0x0205

	nimAdd    = 0x00000000
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	mfString    = 0x00000000
	mfSeparator = 0x00000800

	tpmRightButton  = 0x0002
	tpmBottomAlign  = 0x0020
	wsExToolWindow  = 0x00000080
	idiApplication  = 32512
	menuOpenCommand = 1
	menuQuitCommand = 2
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")

	procRegisterClassExW = user32.NewProc("RegisterClassExW")
	procCreateWindowExW  = user32.NewProc("CreateWindowExW")
	procDefWindowProcW   = user32.NewProc("DefWindowProcW")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procGetMessageW      = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessageW = user32.NewProc("DispatchMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procPostMessageW     = user32.NewProc("PostMessageW")
	procCreatePopupMenu  = user32.NewProc("CreatePopupMenu")
	procAppendMenuW      = user32.NewProc("AppendMenuW")
	procTrackPopupMenu   = user32.NewProc("TrackPopupMenu")
	procDestroyMenu      = user32.NewProc("DestroyMenu")
	procGetCursorPos     = user32.NewProc("GetCursorPos")
	procSetForeground    = user32.NewProc("SetForegroundWindow")
	procLoadIconW        = user32.NewProc("LoadIconW")
	procExtractIconExW   = shell32.NewProc("ExtractIconExW")
	procShellNotifyIcon  = shell32.NewProc("Shell_NotifyIconW")
	procRegisterMessageW = user32.NewProc("RegisterWindowMessageW")
	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	procUnregisterClassW = user32.NewProc("UnregisterClassW")
)

type point struct {
	X int32
	Y int32
}

type message struct {
	HWnd     uintptr
	Message  uint32
	WParam   uintptr
	LParam   uintptr
	Time     uint32
	Pt       point
	LPrivate uint32
}

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClassExtra int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type notifyIconData struct {
	Size             uint32
	HWnd             uintptr
	ID               uint32
	Flags            uint32
	CallbackMessage  uint32
	Icon             uintptr
	Tip              [128]uint16
	State            uint32
	StateMask        uint32
	Info             [256]uint16
	TimeoutOrVersion uint32
	InfoTitle        [64]uint16
	InfoFlags        uint32
	GUID             [16]byte
	BalloonIcon      uintptr
}

// state is process-global because MailLens starts at most one tray icon.
// The window procedure is a package callback, so it cannot capture opts.
type state struct {
	opts      Options
	hwnd      uintptr
	className *uint16
	icon      uintptr
	nid       notifyIconData
	done      chan struct{}
	once      sync.Once
	// taskbarCreated is the registered Explorer-restart broadcast message.
	taskbarCreated uint32
}

var (
	current   *state
	currentMu sync.Mutex
)

func setCurrent(s *state) {
	currentMu.Lock()
	current = s
	currentMu.Unlock()
}

func currentState() *state {
	currentMu.Lock()
	defer currentMu.Unlock()
	return current
}

func clearCurrent(s *state) {
	currentMu.Lock()
	if current == s {
		current = nil
	}
	currentMu.Unlock()
}

// Start creates the tray icon and returns a function that removes it.
//
// The call returns after the icon is installed. The message loop runs on a
// locked OS thread, as required by the Win32 window API. A server that cannot
// create the icon keeps running; the caller only logs the error.
func Start(opts Options) (func(), error) {
	className, err := syscall.UTF16PtrFromString("MailLensTrayWindow")
	if err != nil {
		return nil, err
	}
	s := &state{opts: opts, className: className, done: make(chan struct{})}
	setCurrent(s)
	ready := make(chan error, 1)
	go s.run(ready)
	if err := <-ready; err != nil {
		return nil, err
	}
	return s.stop, nil
}

func (s *state) run(ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	instance, _, _ := procGetModuleHandleW.Call(0)
	wc := wndClassEx{
		Size:      uint32(unsafe.Sizeof(wndClassEx{})),
		WndProc:   syscall.NewCallback(windowProc),
		Instance:  instance,
		ClassName: s.className,
	}
	if atom, _, callErr := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		ready <- errors.New("tray: RegisterClassExW failed: " + callErr.Error())
		return
	}

	title, _ := syscall.UTF16PtrFromString(s.opts.Title)
	hwnd, _, callErr := procCreateWindowExW.Call(
		wsExToolWindow,
		uintptr(unsafe.Pointer(s.className)),
		uintptr(unsafe.Pointer(title)),
		0, 0, 0, 0, 0,
		0, 0, instance, 0,
	)
	if hwnd == 0 {
		ready <- errors.New("tray: CreateWindowExW failed: " + callErr.Error())
		return
	}
	s.hwnd = hwnd

	icon := s.loadIcon()
	if icon == 0 {
		icon, _, _ = procLoadIconW.Call(0, idiApplication)
	}
	s.icon = icon

	s.nid = notifyIconData{
		Size:            uint32(unsafe.Sizeof(notifyIconData{})),
		HWnd:            hwnd,
		ID:              1,
		Flags:           nifMessage | nifIcon | nifTip,
		CallbackMessage: wmApp + 1,
		Icon:            icon,
	}
	setTip(&s.nid.Tip, s.opts.Title)
	if taskbarName, err := syscall.UTF16PtrFromString("TaskbarCreated"); err == nil {
		ret, _, _ := procRegisterMessageW.Call(uintptr(unsafe.Pointer(taskbarName)))
		s.taskbarCreated = uint32(ret) // #nosec G115 -- registered message ids fit in 32 bits
	}
	if !s.addIcon() {
		procDestroyWindow.Call(hwnd)
		procUnregisterClassW.Call(uintptr(unsafe.Pointer(s.className)), instance)
		ready <- errors.New("tray: Shell_NotifyIcon failed")
		return
	}
	ready <- nil

	var msg message
	for {
		got, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(got) <= 0 { // #nosec G115 -- GetMessageW returns a signed 32-bit result in a uintptr
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}

	s.removeIcon()
	procDestroyWindow.Call(hwnd)
	procUnregisterClassW.Call(uintptr(unsafe.Pointer(s.className)), instance)
	close(s.done)
}

func setTip(dst *[128]uint16, value string) {
	runes := []rune(value)
	if len(runes) > 127 {
		runes = runes[:127]
	}
	for i, r := range runes {
		if r > 0xFFFF {
			r = '?'
		}
		dst[i] = uint16(r) // #nosec G115 -- guarded to the UTF-16 code unit range above
	}
}

func (s *state) loadIcon() uintptr {
	exe, err := os.Executable()
	if err != nil {
		return 0
	}
	path, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		return 0
	}
	var large, small uintptr
	got, _, _ := procExtractIconExW.Call(
		uintptr(unsafe.Pointer(path)),
		0,
		uintptr(unsafe.Pointer(&large)),
		uintptr(unsafe.Pointer(&small)),
		1,
	)
	if got == 0 {
		return 0
	}
	if small != 0 {
		return small
	}
	return large
}

func (s *state) removeIcon() {
	if s.nid.HWnd != 0 {
		procShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&s.nid)))
		s.nid.HWnd = 0
	}
}

func (s *state) stop() {
	s.once.Do(func() {
		if s.hwnd != 0 {
			procPostMessageW.Call(s.hwnd, wmClose, 0, 0)
		}
		// An open context menu runs a modal loop that delays WM_CLOSE; bound
		// the wait so shutdown never hangs on the tray thread.
		select {
		case <-s.done:
		case <-time.After(5 * time.Second):
		}
		clearCurrent(s)
	})
}

// addIcon installs (or re-installs) the shell notification icon.
func (s *state) addIcon() bool {
	if s.nid.HWnd == 0 {
		return false
	}
	ok, _, _ := procShellNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&s.nid)))
	return ok != 0
}

func windowProc(hwnd uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	s := currentState()
	if s == nil {
		ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wparam, lparam)
		return ret
	}
	if s.taskbarCreated != 0 && msg == s.taskbarCreated {
		// Explorer restarted and dropped every tray icon; re-add ours.
		s.nid.HWnd = hwnd
		s.addIcon()
		return 0
	}
	switch msg {
	case wmApp + 1:
		switch uint32(lparam) & 0xFFFF { // #nosec G115 -- the callback message stores the mouse message in the low word
		case wmLButtonUp, wmLButtonDbl:
			call(s.opts.OnOpen)
		case wmRButtonUp, wmContextMenu:
			s.showMenu(hwnd)
		}
		return 0
	case wmCommand:
		// TrackPopupMenu posts the chosen item here. Dispatch the action from
		// the message queue so the menu can close before the server stops.
		switch wparam & 0xFFFF { // #nosec G115 -- a menu command id fits in the low word
		case menuOpenCommand:
			call(s.opts.OnOpen)
		case menuQuitCommand:
			call(s.opts.OnQuit)
		}
		return 0
	case wmClose:
		s.removeIcon()
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	default:
		ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wparam, lparam)
		return ret
	}
}

func (s *state) showMenu(hwnd uintptr) {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	openLabel, _ := syscall.UTF16PtrFromString("Открыть MailLens")
	quitLabel, _ := syscall.UTF16PtrFromString("Выйти")
	procAppendMenuW.Call(menu, mfString, menuOpenCommand, uintptr(unsafe.Pointer(openLabel)))
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)
	procAppendMenuW.Call(menu, mfString, menuQuitCommand, uintptr(unsafe.Pointer(quitLabel)))

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForeground.Call(hwnd)
	procTrackPopupMenu.Call(
		menu,
		tpmRightButton|tpmBottomAlign,
		uintptr(pt.X), // #nosec G115 -- cursor coordinates are passed back to the same Win32 API
		uintptr(pt.Y), // #nosec G115 -- cursor coordinates are passed back to the same Win32 API
		0,
		hwnd,
		0,
	)
	procDestroyMenu.Call(menu)
	procPostMessageW.Call(hwnd, wmNull, 0, 0)
}

func call(fn func()) {
	if fn != nil {
		go fn()
	}
}
