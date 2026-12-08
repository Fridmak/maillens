package app

import (
	"context"
	"testing"
	"time"
)

// TestRemoveAccountWaitsForRunOnce proves that removing a mailbox during its
// RunOnce keeps the journal open until the run has finished and the config no
// longer references the mailbox.
func TestRemoveAccountWaitsForRunOnce(t *testing.T) {
	model := &gateModel{started: make(chan struct{}), release: make(chan struct{})}
	application := newGateApp(t, model)

	second, err := application.AddAccount("second@example.com", "imap.gmail.com", "secret", false)
	if err != nil {
		t.Fatalf("add account: %v", err)
	}
	if err := application.SetActiveAccount(second.ID); err != nil {
		t.Fatalf("select second: %v", err)
	}
	runtime := application.runtimeFor(second.ID)
	if runtime == nil {
		t.Fatal("the second mailbox has no runtime")
	}

	runDone := make(chan error, 1)
	go func() {
		_, runErr := application.RunOnce(context.Background(), false, true)
		runDone <- runErr
	}()
	select {
	case <-model.started:
	case <-time.After(5 * time.Second):
		t.Fatal("RunOnce did not reach the model")
	}

	removed := make(chan error, 1)
	go func() { removed <- application.RemoveAccount(second.ID) }()
	select {
	case err := <-removed:
		t.Fatalf("removal returned while the run was active: %v", err)
	case <-time.After(150 * time.Millisecond):
	}

	// The journal must still be usable while the run is blocked.
	if _, err := runtime.journal.Count(context.Background()); err != nil {
		t.Fatalf("journal was closed under the run: %v", err)
	}

	close(model.release)
	select {
	case err := <-removed:
		if err != nil {
			t.Fatalf("remove account: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("removal did not finish after the run")
	}
	select {
	case err := <-runDone:
		if err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunOnce did not finish")
	}

	if application.runtimeFor(second.ID) != nil {
		t.Fatal("runtime survived a successful removal")
	}
	if _, err := runtime.journal.Count(context.Background()); err == nil {
		t.Fatal("journal is still open after removal")
	}
}
