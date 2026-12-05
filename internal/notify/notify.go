// Package notify delivers desktop notifications behind a small interface.
//
// The Windows implementation shows a toast through PowerShell, so the rest of
// the program never imports a Windows-specific package and tests can replace
// the runner. A no-op implementation keeps the non-Windows builds and tests
// free of stubs in every caller.
package notify

// Notifier sends one desktop notification.
type Notifier interface {
	// Notify shows a notification with the given title and message.
	//
	// The url is optional: an empty value shows a notification without the
	// "Открыть" button. Implementations must not treat the arguments as
	// trusted markup and must not store any secrets from them.
	Notify(title, message, url string) error
}

// Noop is a notifier that discards every notification.
//
// It is used in tests and on platforms without a toast API.
type Noop struct{}

// Notify implements Notifier and always succeeds.
func (Noop) Notify(string, string, string) error {
	return nil
}
