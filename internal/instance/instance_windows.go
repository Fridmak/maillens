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
	procCloseHandle                  = kernel32.NewProc("CloseHandle")
	procWaitForSingle                = kernel32.NewProc("WaitForSingleObject")
	errorAlreadyExists syscall.Errno = 183
)

// lockState holds the Windows mutex handle.
type lockState struct {
	handle uintptr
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
		procCloseHandle.Call(l.state.handle)
		l.state.handle = 0
	}
}
