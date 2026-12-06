// Package schedule turns the configured interval and the durable run state
// into a wait time, so the desktop and Android loops share one policy.
package schedule

import (
	"time"

	"github.com/Fridmak/maillens/internal/runstate"
)

// Backoff is how long the scheduler waits after a failed run.
const Backoff = 5 * time.Minute

// Due reports whether a run should start now.
//
// A non-positive interval disables automatic runs. A recent failure blocks the
// run until Backoff has passed, so a broken mailbox or API key is not retried
// on every tick.
func Due(state runstate.State, interval time.Duration, now time.Time) bool {
	if interval <= 0 {
		return false
	}
	if !state.LastErrorAt.IsZero() && now.Sub(state.LastErrorAt) < Backoff {
		return false
	}
	if state.LastAttempt.IsZero() {
		return true
	}
	return now.Sub(state.LastAttempt) >= interval
}

// Delay reports how long to wait before asking again.
//
// It returns 0 when a run is due and a negative duration when automatic runs
// are disabled.
func Delay(state runstate.State, interval time.Duration, now time.Time) time.Duration {
	if interval <= 0 {
		return -1
	}
	if !state.LastErrorAt.IsZero() && now.Sub(state.LastErrorAt) < Backoff {
		return nonNegative(Backoff - now.Sub(state.LastErrorAt))
	}
	if state.LastAttempt.IsZero() {
		return 0
	}
	return nonNegative(interval - now.Sub(state.LastAttempt))
}

// nonNegative clamps a negative remainder to zero. The loop applies its own
// one second floor, so a due run still reports zero here.
func nonNegative(delay time.Duration) time.Duration {
	if delay < 0 {
		return 0
	}
	return delay
}
