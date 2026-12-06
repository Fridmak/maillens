//go:build !windows

package main

// registerProtocol is a no-op outside Windows.
func registerProtocol(string) error { return nil }

// focusMailLens is a no-op outside Windows.
func focusMailLens([]string) {}

// focusExistingWindow has no window to focus outside Windows.
func focusExistingWindow() bool { return false }

// installScheduledTask has no Task Scheduler outside Windows.
func installScheduledTask(string) error { return nil }

// removeScheduledTask has no Task Scheduler outside Windows.
func removeScheduledTask() error { return nil }

// startMenuShortcut has no Start menu outside Windows.
func startMenuShortcut() error { return nil }

// removeStartMenuShortcut has no Start menu outside Windows.
func removeStartMenuShortcut() error { return nil }

// detachConsole is a no-op outside Windows.
func detachConsole() {}
