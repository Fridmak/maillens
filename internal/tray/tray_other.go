//go:build !windows

package tray

// Start is a no-op outside Windows: Linux and Android do not use a desktop
// notification area. It still returns a stop function so main stays uniform.
func Start(_ Options) (func(), error) {
	return func() {}, nil
}
