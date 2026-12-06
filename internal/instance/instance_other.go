//go:build !windows

package instance

// acquire is a no-op outside Windows: the loopback port remains the guard.
func acquire(string) (*Lock, bool, error) {
	return &Lock{}, true, nil
}

// release is a no-op outside Windows.
func (l *Lock) release() {}
