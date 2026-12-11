//go:build windows

package instance

import (
	"runtime"
	"testing"
	"time"
)

func TestSecondAcquireFailsUntilRelease(t *testing.T) {
	name := `Local\MailLens.Test.SingleInstance`
	first, ok, err := Acquire(name)
	if err != nil || !ok {
		t.Fatalf("first acquire: ok=%v err=%v", ok, err)
	}
	second, ok, err := Acquire(name)
	if err != nil {
		t.Fatalf("second acquire: %v", err)
	}
	if ok {
		second.Release()
		t.Fatal("second acquire succeeded while the lock is held")
	}
	first.Release()

	third, ok, err := Acquire(name)
	if err != nil || !ok {
		t.Fatalf("acquire after release: ok=%v err=%v", ok, err)
	}
	third.Release()
}

func TestAcquireWaitSerializesAndTimesOut(t *testing.T) {
	name := `Local\MailLens.Test.Waiter`
	// A Windows mutex is owned per OS thread and recursive for that thread,
	// so owner and contenders must each run on a locked thread.
	held := make(chan struct{})
	releaseOwner := make(chan struct{})
	ownerDone := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		first, ok, err := AcquireWait(name, time.Second)
		if err != nil || !ok {
			t.Errorf("owner acquire-wait: ok=%v err=%v", ok, err)
			close(held)
			close(ownerDone)
			return
		}
		close(held)
		<-releaseOwner
		first.Release()
		close(ownerDone)
	}()
	<-held

	contender := func(timeout time.Duration) chan bool {
		done := make(chan bool, 1)
		go func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			lock, ok, err := AcquireWait(name, timeout)
			if ok {
				lock.Release()
			}
			done <- err == nil && ok
		}()
		return done
	}

	if got := <-contender(50 * time.Millisecond); got {
		t.Error("short acquire-wait succeeded while the lock was held")
	}
	acquired := contender(5 * time.Second)
	close(releaseOwner)
	<-ownerDone
	if !<-acquired {
		t.Error("waiter did not acquire after release")
	}
}
