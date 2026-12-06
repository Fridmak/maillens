package app

import "testing"

// TestAnyAccountReadyIgnoresActiveOnly proves that the mobile scheduler can
// keep running while the selected mailbox is incomplete but another enabled
// mailbox has a password.
func TestAnyAccountReadyIgnoresActiveOnly(t *testing.T) {
	t.Setenv("GMAIL_APP_PASSWORD", "")
	f := newFixture(t)
	first := f.app.Config().ActiveAccount
	if first == "" {
		t.Fatal("fixture has no active account")
	}
	if !f.app.AnyAccountReady() {
		t.Fatal("the fixture account must be ready")
	}
	if err := f.app.keys.DeletePassword(first); err != nil {
		t.Fatalf("delete first password: %v", err)
	}
	if f.app.AnyAccountReady() {
		t.Fatal("an account without a password must not be ready")
	}

	second, err := f.app.AddAccount("second@example.com", "imap.gmail.com", "second-secret", false)
	if err != nil {
		t.Fatalf("add second account: %v", err)
	}
	if second.ID == first {
		t.Fatal("second account reused the first id")
	}
	if err := f.app.SetActiveAccount(first); err != nil {
		t.Fatalf("restore active account: %v", err)
	}
	if f.app.Config().ActiveAccount != first {
		t.Fatal("active account was not restored")
	}
	if !f.app.AnyAccountReady() {
		t.Fatal("a ready second account must keep background enabled")
	}
}

// TestRunProcessesAllEnabledAccounts proves that the background pass is not
// limited to the selected account.
func TestRunProcessesAllEnabledAccounts(t *testing.T) {
	f := newFixture(t)
	first := f.app.Config().ActiveAccount
	second, err := f.app.AddAccount("second@example.com", "imap.gmail.com", "second-secret", false)
	if err != nil {
		t.Fatalf("add second account: %v", err)
	}
	if err := f.app.SetActiveAccount(first); err != nil {
		t.Fatalf("restore active account: %v", err)
	}
	if err := f.app.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	for _, id := range []string{first, second.ID} {
		runtime := f.app.runtimeFor(id)
		if runtime == nil {
			t.Fatalf("account %s has no runtime", id)
		}
		state := runtime.runState.Snapshot()
		if state.LastAttempt.IsZero() || state.LastSuccess.IsZero() {
			t.Fatalf("account %s did not complete a run: %+v", id, state)
		}
	}
}
