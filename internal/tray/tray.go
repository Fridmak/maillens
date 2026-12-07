// Package tray owns the optional Windows notification-area icon.
//
// The tray is deliberately tiny: it exposes only "open the UI" and "quit the
// server". Linux and Android builds use a no-op stub, so the server logic stays
// platform-neutral.
package tray

// Options describes the tray icon and its two actions.
type Options struct {
	// Title is the tooltip and the menu title.
	Title string
	// OnOpen brings the UI to the foreground.
	OnOpen func()
	// OnQuit asks the server to stop gracefully.
	OnQuit func()
}
