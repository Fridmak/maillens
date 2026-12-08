package schedule

import (
	"context"
	"time"
)

// Controller describes what the loop needs from an application.
//
// The implementation decides whether a run is due and how long to wait; the
// loop only owns the timer and the wake channel. Keeping the policy outside
// lets the desktop and Android share one loop without sharing their
// composition.
type Controller interface {
	// Due reports whether a run should start now.
	Due() bool
	// NextRunDelay reports the wait before the next check.
	//
	// A negative value means automatic runs are disabled.
	NextRunDelay() time.Duration
	// WakeCh is closed or receives a value when the wait must be recomputed.
	WakeCh() <-chan struct{}
	// Run starts one run. Errors are logged by the implementation.
	Run() error
}

// Loop asks the controller for a run until ctx is cancelled.
//
// A disabled controller sleeps for an hour and still wakes on the wake
// channel, so enabling the interval takes effect immediately. The one second
// floor keeps a failing controller from spinning.
func Loop(ctx context.Context, controller Controller) {
	for {
		wait := controller.NextRunDelay()
		if wait < 0 {
			wait = time.Hour
		}
		// Recompute at least once a minute so a suspended machine resumes with
		// the wall clock, not with a timer that slept through the pause.
		if wait > time.Minute {
			wait = time.Minute
		}
		if wait < time.Second {
			wait = time.Second
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-controller.WakeCh():
			timer.Stop()
			continue
		case <-timer.C:
		}
		if !controller.Due() {
			continue
		}
		_ = controller.Run()
	}
}
