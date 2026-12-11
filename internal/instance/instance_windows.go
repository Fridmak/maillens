//go:build windows

package instance

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	kernel32                         = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutex                  = kernel32.NewProc("CreateMutexW")
	procReleaseMutex                 = kernel32.NewProc("ReleaseMutex")
	procCloseHandle                  = kernel32.NewProc("CloseHandle")
	procWaitForSingle                = kernel32.NewProc("WaitForSingleObject")
	errorAlreadyExists syscall.Errno = 183

	waitObject0    uintptr = 0
	waitAbandoned  uintptr = 0x80
	waitTimeout    uintptr = 0x102
	waitFailed     uintptr = 0xFFFFFFFF
)

// lockState holds the Windows mutex handle.
type lockState struct {
	handle uintptr
	// owned reports whether this process holds mutex ownership, which needs
	// an explicit ReleaseMutex before the handle closes. Existence locks
	// created by acquire are unowned and only track the name.
	owned bool
}

// acquire creates a named mutex and reports whether it already existed.
//
// The name lives in the current session, so two users can each run their own
// copy of the application.
func acquire(name string) (*Lock, bool, error) {
	ptr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, false, fmt.Errorf("instance: name: %w", err)
	}
	handle, _, callErr := procCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(ptr)))
	if handle == 0 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return nil, false, fmt.Errorf("instance: create mutex: %w", callErr)
		}
		return nil, false, fmt.Errorf("instance: create mutex failed")
	}
	if callErr == errorAlreadyExists {
		// Wait briefly for the owner to finish creating its window, then give
		// up; the caller then looks for an existing window.
		procWaitForSingle.Call(handle, 8000)
		procCloseHandle.Call(handle)
		return nil, false, nil
	}
	return &Lock{state: lockState{handle: handle}}, true, nil
}

// release closes the mutex handle, which frees the name.
func (l *Lock) release() {
	if l.state.handle != 0 {
		if l.state.owned {
			procReleaseMutex.Call(l.state.handle)
		}
		procCloseHandle.Call(l.state.handle)
		l.state.handle = 0
	}
}

// acquireWait creates the named mutex as its owner, or waits up timeoutMs
// for the current owner to release it.
//
// A successful wait grants ownership to this process, which is what makes
// the launcher lock serialize two quick clicks: the second caller blocks
// until the first releases, then owns the lock itself. A timeout reports
// acquired=false without an error.
func acquireWait(name string, timeoutMs uint32) (*Lock, bool, error) {
	ptr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, false, fmt.Errorf("instance: name: %w", err)
	}
	handle, _, callErr := procCreateMutex.Call(0, 1, uintptr(unsafe.Pointer(ptr)))
	if handle == 0 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return nil, false, fmt.Errorf("instance: create mutex: %w", callErr)
		}
		return nil, false, fmt.Errorf("instance: create mutex failed")
	}
	if callErr != errorAlreadyExists {
		return &Lock{state: lockState{handle: handle, owned: true}}, true, nil
	}
	ret, _, _ := procWaitForSingle.Call(handle, uintptr(timeoutMs))
	switch ret {
	case waitObject0, waitAbandoned:
		return &Lock{state: lockState{handle: handle, owned: true}}, true, nil
	case waitTimeout:
		procCloseHandle.Call(handle)
		return nil, false, nil
	default:
		procCloseHandle.Call(handle)
		return nil, false, fmt.Errorf("instance: wait for mutex %s: %d", name, ret)
	}
}
