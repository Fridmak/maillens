package schedule

import (
	"context"
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/runstate"
)

func TestDueHonoursInterval(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	interval := 2 * time.Minute

	if !Due(runstate.State{}, interval, now) {
		t.Fatal("an empty state must be due")
	}
	if Due(runstate.State{LastAttempt: now.Add(-time.Minute)}, interval, now) {
		t.Fatal("run started inside the interval")
	}
	if !Due(runstate.State{LastAttempt: now.Add(-3 * time.Minute)}, interval, now) {
		t.Fatal("run started before the interval")
	}
	if Due(runstate.State{}, 0, now) {
		t.Fatal("a zero interval must disable runs")
	}
}

func TestDueBacksOffAfterFailure(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	state := runstate.State{LastErrorAt: now.Add(-time.Minute)}
	if Due(state, time.Minute, now) {
		t.Fatal("run retried immediately after a failure")
	}
	state.LastErrorAt = now.Add(-Backoff - time.Second)
	if !Due(state, time.Minute, now) {
		t.Fatal("run not retried after the backoff")
	}
}

func TestDelayReportsRemainingTime(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	if got := Delay(runstate.State{}, 0, now); got >= 0 {
		t.Fatalf("disabled delay = %s, want negative", got)
	}
	if got := Delay(runstate.State{}, 2*time.Minute, now); got != 0 {
		t.Fatalf("due delay = %s, want 0", got)
	}
	state := runstate.State{LastAttempt: now.Add(-30 * time.Second)}
	if got := Delay(state, 2*time.Minute, now); got != 90*time.Second {
		t.Fatalf("delay = %s, want 1m30s", got)
	}
}

func TestLoopRunsOnceWhenDue(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ran := make(chan struct{}, 1)
	loop := &fakeController{
		delay: 0,
		due:   true,
		wake:  make(chan struct{}),
		run: func() error {
			ran <- struct{}{}
			cancel()
			return nil
		},
	}
	go Loop(ctx, loop)

	select {
	case <-ran:
	case <-time.After(2 * time.Second):
		t.Fatal("loop did not run a due job")
	}
}

func TestLoopStopsOnContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	loop := &fakeController{delay: time.Hour, wake: make(chan struct{}), run: func() error {
		t.Error("disabled loop ran")
		return nil
	}}
	done := make(chan struct{})
	go func() {
		Loop(ctx, loop)
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("loop did not stop")
	}
}

type fakeController struct {
	delay time.Duration
	due   bool
	wake  chan struct{}
	run   func() error
}

func (f *fakeController) NextRunDelay() time.Duration { return f.delay }
func (f *fakeController) Due() bool                   { return f.due }
func (f *fakeController) WakeCh() <-chan struct{}     { return f.wake }
func (f *fakeController) Run() error                  { return f.run() }
