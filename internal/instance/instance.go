// Package instance provides a per-user single-instance lock.
//
// The lock is a named mutex on Windows and a no-op elsewhere; the desktop
// launcher relies on it to serialize two quick clicks before a window exists.
package instance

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

// Release frees the lock. A nil lock is a no-op.
func (l *Lock) Release() {
	if l == nil {
		return
	}
	l.release()
}
