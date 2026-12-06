//go:build !windows && !linux && !android

package secretbox

import "fmt"

// Open refuses to guess a cipher on an unsupported platform.
//
// A silent fallback to a local key file or plaintext would be worse than a
// clear startup error. A new port belongs here only with a platform-owned key.
func Open(string) (Box, error) {
	return nil, fmt.Errorf("%w: no cipher for this platform", ErrUnsupported)
}

// HasKey reports true so keystore.Open surfaces the unsupported-cipher error.
func HasKey(string) bool { return true }
