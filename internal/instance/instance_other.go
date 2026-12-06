//go:build !windows

package instance

// acquire is a no-op outside Windows: the loopback port remains the guard.
func acquire(string) (*Lock, bool, error) {
	return &Lock{state: lockState{}}, true, nil
}

// release is a no-op outside Windows.
func (l *Lock) release() {}

// lockState is empty because the platform has no native lock.
type lockState struct{}
