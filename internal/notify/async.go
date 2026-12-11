package notify

import "sync"

// Async wraps a notifier and delivers notifications in the background.
//
// A Windows toast starts PowerShell and can block for several seconds; a digest
// run must not wait for it. Tests use a synchronous fake, so the wrapper is
// applied only in the application wiring. Close waits for the deliveries
// already started, so shutdown does not cut a toast off mid-flight.
func Async(inner Notifier) Notifier {
	if inner == nil {
		return Noop{}
	}
	return &asyncNotifier{inner: inner}
}

type asyncNotifier struct {
	inner Notifier
	wg    sync.WaitGroup
}

// Notify starts the inner notification and returns immediately.
func (a *asyncNotifier) Notify(title, message, url string) error {
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		_ = a.inner.Notify(title, message, url)
	}()
	return nil
}

// Close waits for every delivery started so far.
func (a *asyncNotifier) Close() {
	a.wg.Wait()
}
