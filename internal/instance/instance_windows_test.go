//go:build windows

package instance

import "testing"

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
