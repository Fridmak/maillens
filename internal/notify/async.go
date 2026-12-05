package notify

// Async wraps a notifier and delivers notifications in the background.
//
// A Windows toast starts PowerShell and can block for several seconds; a digest
// run must not wait for it. Tests use a synchronous fake, so the wrapper is
// applied only in the application wiring.
func Async(inner Notifier) Notifier {
	if inner == nil {
		return Noop{}
	}
	return asyncNotifier{inner: inner}
}

type asyncNotifier struct {
	inner Notifier
}

// Notify starts the inner notification and returns immediately.
func (a asyncNotifier) Notify(title, message, url string) error {
	go func() {
		_ = a.inner.Notify(title, message, url)
	}()
	return nil
}
