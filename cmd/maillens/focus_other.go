//go:build !windows

package main

// registerProtocol is a no-op outside Windows.
func registerProtocol() error { return nil }

// focusMailLens is a no-op outside Windows.
func focusMailLens([]string) {}

// detachConsole is a no-op outside Windows.
func detachConsole() {}
