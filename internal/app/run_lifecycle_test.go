package app

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/digest"
	"github.com/Fridmak/maillens/internal/domain"
)

// gateModel blocks every completion until release is closed. It deliberately
// ignores the context so a test can prove that Close waits for the run itself,
// not only for the cancellation signal.
type gateModel struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
	calls   int32
}

// Complete implements digest.Model.
func (m *gateModel) Complete(context.Context, string) (digest.Completion, error) {
	atomic.AddInt32(&m.calls, 1)
	m.once.Do(func() { close(m.started) })
	<-m.release
	return digest.Completion{Content: "ok", Tokens: 3}, nil
}

// newGateApp builds an application with a model that blocks the first run.
func newGateApp(t *testing.T, model digest.Model) *App {
	t.Helper()
	dir := t.TempDir()
	passwordPath := filepath.Join(dir, "password")
	if err := os.WriteFile(passwordPath, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(dir, "key")
	if err := os.WriteFile(keyPath, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	cfg.Email = "user@example.com"
	cfg.PasswordFile = passwordPath
	cfg.LLM.Providers[0].APIKeyFile = keyPath
	cfg.LLM.Providers[0].APIKeyEnv = "MAILDIGEST_TEST_MISSING"
	cfgPath := filepath.Join(dir, "config.json")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	mailbox := &fakeMailbox{
		uids: []string{"u1"},
		messages: map[string]domain.Message{
			"u1": {
				UID: "u1", MessageID: "<m1@example.com>", From: "HR <hr@example.com>",
				Subject: "Приглашение", DateRaw: "Fri, 05 Dec 2026 10:00:00 +0500",
				Date: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC),
				Body: "Приглашаем вас на собеседование.", Link: "https://mail.google.com/x",
			},
		},
	}
	now := time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC)
	application, err := Build(cfgPath,
		WithDialMailbox(func(context.Context) (digest.Mailbox, error) { return mailbox, nil }),
		WithModel(model),
		WithNotifier(&fakeNotifier{}),
		WithClock(func() time.Time { return now }),
		WithParseItems(fakeParse),
		WithLocalClassifier(fakeLocal),
	)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	t.Cleanup(func() { _ = application.Close() })
	return application
}

// TestCloseWaitsForScheduledRun proves that Close does not release the journal
// while a periodic Run pass is still inside the model.
func TestCloseWaitsForScheduledRun(t *testing.T) {
	model := &gateModel{started: make(chan struct{}), release: make(chan struct{})}
	application := newGateApp(t, model)

	runDone := make(chan struct{})
	go func() {
		defer close(runDone)
		_ = application.Run()
	}()
	select {
	case <-model.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the scheduled run did not reach the model")
	}

	closed := make(chan struct{})
	go func() {
		_ = application.Close()
		close(closed)
	}()
	select {
	case <-closed:
		t.Fatal("Close returned while a scheduled run was still active")
	case <-time.After(100 * time.Millisecond):
	}

	close(model.release)
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not return after the run finished")
	}
	<-runDone
}

// TestCloseWaitsForRunOnce proves that the manual entry point is registered
// with the same wait group as the background passes.
func TestCloseWaitsForRunOnce(t *testing.T) {
	model := &gateModel{started: make(chan struct{}), release: make(chan struct{})}
	application := newGateApp(t, model)

	runDone := make(chan struct{})
	go func() {
		defer close(runDone)
		_, _ = application.RunOnce(context.Background(), false, true)
	}()
	select {
	case <-model.started:
	case <-time.After(5 * time.Second):
		t.Fatal("RunOnce did not reach the model")
	}

	closed := make(chan struct{})
	go func() {
		_ = application.Close()
		close(closed)
	}()
	select {
	case <-closed:
		t.Fatal("Close returned while RunOnce was still active")
	case <-time.After(100 * time.Millisecond):
	}

	close(model.release)
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not return after RunOnce finished")
	}
	<-runDone
}

// TestStartupRunBlocksScheduler proves that the startup pass claims the run
// gate synchronously, so the periodic loop cannot start a second digest.
func TestStartupRunBlocksScheduler(t *testing.T) {
	model := &gateModel{started: make(chan struct{}), release: make(chan struct{})}
	application := newGateApp(t, model)

	if err := application.RunStartup(); err != nil {
		t.Fatalf("RunStartup: %v", err)
	}
	application.runMu.Lock()
	busy := application.runBusy
	application.runMu.Unlock()
	if !busy {
		t.Fatal("the startup pass did not claim the run gate")
	}
	// A periodic pass must observe the gate and return without a digest.
	if err := application.Run(); err != nil {
		t.Fatalf("Run during startup: %v", err)
	}
	select {
	case <-model.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the startup pass did not reach the model")
	}
	if calls := atomic.LoadInt32(&model.calls); calls != 1 {
		t.Fatalf("model calls = %d, want exactly one startup run", calls)
	}
	close(model.release)
	application.runWG.Wait()
}

// TestNextRunDelayBacksOffForHeldLock proves that a foreign run lock is not
// retried every second.
func TestNextRunDelayBacksOffForHeldLock(t *testing.T) {
	f := newFixture(t)
	cfg := f.app.Config()
	cfg.MinIntervalMinutes = 2
	if err := f.app.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	runtime := f.app.activeRuntime()
	if err := os.WriteFile(runtime.lockPath, []byte("999"), 0o600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(runtime.lockPath)

	delay := f.app.NextRunDelay()
	if delay < 30*time.Second || delay > busyLockRetry {
		t.Fatalf("NextRunDelay = %s, want the lock backoff", delay)
	}
	perAccount := f.app.NextRunDelayFor(f.app.Config().ActiveAccount)
	if perAccount < 30*time.Second || perAccount > busyLockRetry {
		t.Fatalf("NextRunDelayFor = %s, want the lock backoff", perAccount)
	}

	// An expired lock is taken over by platform.Acquire, so the wait is zero.
	past := time.Now().Add(-runLockTTL - time.Minute)
	if err := os.Chtimes(runtime.lockPath, past, past); err != nil {
		t.Fatal(err)
	}
	if delay := f.app.NextRunDelay(); delay != 0 {
		t.Fatalf("NextRunDelay after lock expiry = %s, want 0", delay)
	}
}

// TestNextRunDelayForDisabledAccount proves that a disabled mailbox never
// reports an immediate or positive delay.
func TestNextRunDelayForDisabledAccount(t *testing.T) {
	f := newFixture(t)
	cfg := f.app.Config()
	cfg.MinIntervalMinutes = 2
	if err := f.app.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	id := cfg.ActiveAccount
	if delay := f.app.NextRunDelayFor(id); delay < 0 {
		t.Fatalf("enabled account delay = %s, want non-negative", delay)
	}
	updated := f.app.Config()
	updated.Accounts[0].Enabled = false
	if err := f.app.SaveConfig(updated); err != nil {
		t.Fatal(err)
	}
	if delay := f.app.NextRunDelayFor(id); delay >= 0 {
		t.Fatalf("disabled account delay = %s, want a negative value", delay)
	}
	if delay := f.app.NextRunDelayFor("missing"); delay >= 0 {
		t.Fatalf("unknown account delay = %s, want a negative value", delay)
	}
}
