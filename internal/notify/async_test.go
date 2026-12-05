package notify

import (
	"testing"
	"time"
)

type recordingInner struct {
	calls chan string
	err   error
}

func (r *recordingInner) Notify(title, _ string, _ string) error {
	r.calls <- title
	return r.err
}

func TestAsyncReturnsImmediately(t *testing.T) {
	inner := &recordingInner{calls: make(chan string, 1)}
	wrapped := Async(inner)
	if err := wrapped.Notify("Заголовок", "текст", "http://127.0.0.1/"); err != nil {
		t.Fatalf("async notify returned an error: %v", err)
	}
	select {
	case title := <-inner.calls:
		if title != "Заголовок" {
			t.Fatalf("title=%q", title)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("inner notifier was not called")
	}
}

func TestAsyncNilUsesNoop(t *testing.T) {
	wrapped := Async(nil)
	if err := wrapped.Notify("a", "b", "c"); err != nil {
		t.Fatalf("nil async: %v", err)
	}
}
