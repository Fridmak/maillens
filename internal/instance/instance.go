// Package instance provides a per-user single-instance lock.
//
// The lock is a named mutex on Windows and a no-op elsewhere; the desktop
// launcher relies on it to serialize two quick clicks before a window exists.
package instance

import (
	"math"
	"time"
)

// Lock represents a held single-instance lock.
type Lock struct {
	state lockState
}

// Acquire tries to take the named lock.
//
// The second result is false when another process already holds it. Callers
// must call Release on a successful lock.
func Acquire(name string) (*Lock, bool, error) {
	return acquire(name)
}

// AcquireWait waits up to timeout for the named lock and reports whether it
// was taken.
//
// Unlike Acquire, a successful wait grants ownership, so a released lock can
// be re-taken by the waiter: this is the serialization the desktop launcher
// needs between two quick clicks. A timeout reports acquired=false without
// an error, so callers can fall back to their unlocked path.
func AcquireWait(name string, timeout time.Duration) (*Lock, bool, error) {
	ms := timeout.Milliseconds()
	if ms < 0 {
		ms = 0
	}
	if ms > math.MaxUint32 {
		ms = math.MaxUint32
	}
	return acquireWait(name, uint32(ms))
}

// Release frees the lock. A nil lock is a no-op.
func (l *Lock) Release() {
	if l == nil {
		return
	}
	l.release()
}
