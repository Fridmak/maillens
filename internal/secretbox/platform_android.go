//go:build android

package secretbox

import "fmt"

// Open refuses to run without an external cipher on Android.
//
// Android Keystore is reachable only from Java, so the mobile package adapts a
// SecretCipher implementation and passes it through app.WithSecretBox. Falling
// back to a local key file here would put the key next to the database on a
// device that has a hardware-backed store.
func Open(string) (Box, error) {
	return nil, fmt.Errorf("%w: external cipher required", ErrUnsupported)
}

// HasKey reports true so keystore.Open reaches the explicit cipher error
// instead of reporting a lost key file that does not exist on Android.
func HasKey(string) bool { return true }
