package mobile

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/app"
	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/digest"
	"github.com/Fridmak/maillens/internal/domain"
)

// mobileMailbox is the minimal IMAP double needed to reach the model.
type mobileMailbox struct{ message domain.Message }

// SelectINBOX implements digest.Mailbox.
func (m *mobileMailbox) SelectINBOX(context.Context) (string, error) { return "1", nil }

// SearchUnseenSince implements digest.Mailbox.
func (m *mobileMailbox) SearchUnseenSince(context.Context, time.Time) ([]string, error) {
	return []string{m.message.UID}, nil
}

// Fetch implements digest.Mailbox.
func (m *mobileMailbox) Fetch(context.Context, string) (domain.Message, error) {
	return m.message, nil
}

// Close implements digest.Mailbox.
func (m *mobileMailbox) Close() error { return nil }

// cancellableModel blocks until the run context is cancelled.
type cancellableModel struct {
	started chan struct{}
	once    sync.Once
}

// Complete implements digest.Model.
func (m *cancellableModel) Complete(ctx context.Context, _ string) (digest.Completion, error) {
	m.once.Do(func() { close(m.started) })
	<-ctx.Done()
	return digest.Completion{}, ctx.Err()
}

// newLifecycleApp builds an application with the given model.
func newLifecycleApp(t *testing.T, model digest.Model) *app.App {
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
	mailbox := &mobileMailbox{message: domain.Message{
		UID: "u1", MessageID: "<m1@example.com>", From: "HR <hr@example.com>",
		Subject: "Приглашение", DateRaw: "Fri, 05 Dec 2026 10:00:00 +0500",
		Date: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC),
		Body: "Приглашаем вас на собеседование.", Link: "https://mail.google.com/x",
	}}
	now := time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC)
	application, err := app.Build(cfgPath,
		app.WithDialMailbox(func(context.Context) (digest.Mailbox, error) { return mailbox, nil }),
		app.WithModel(model),
		app.WithClock(func() time.Time { return now }),
		app.WithParseItems(func(_ string, messages []domain.Message) ([]domain.Item, error) {
			items := make([]domain.Item, 0, len(messages))
			for index, message := range messages {
				items = append(items, domain.Item{
					Index: index + 1, UID: message.UID, MessageID: message.MessageID,
					Subject: message.Subject, From: message.From, Date: message.DateRaw,
					Importance: domain.ImportanceHigh, Category: domain.CategoryQuestion,
					Summary: "суть", Link: message.Link,
				})
			}
			return items, nil
		}),
		app.WithLocalClassifier(func(messages []domain.Message) []domain.Item {
			items, _ := fakeItems(messages)
			return items
		}),
	)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	t.Cleanup(func() { _ = application.Close() })
	return application
}

// fakeItems is the local-classifier fallback used by newLifecycleApp.
func fakeItems(messages []domain.Message) ([]domain.Item, error) {
	items := make([]domain.Item, 0, len(messages))
	for index, message := range messages {
		items = append(items, domain.Item{
			Index: index + 1, UID: message.UID, MessageID: message.MessageID,
			Subject: message.Subject, From: message.From, Date: message.DateRaw,
			Importance: domain.ImportanceHigh, Category: domain.CategoryQuestion,
			Summary: "суть", Link: message.Link,
		})
	}
	return items, nil
}

// TestStopCancelsRunBeforeWaitingForScheduler proves that Stop aborts a digest
// blocked on the model instead of waiting for its thirty-minute timeout.
func TestStopCancelsRunBeforeWaitingForScheduler(t *testing.T) {
	model := &cancellableModel{started: make(chan struct{})}
	application := newLifecycleApp(t, model)

	scheduleDone := make(chan struct{})
	go func() {
		_ = application.Run()
		close(scheduleDone)
	}()
	select {
	case <-model.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the run did not reach the model")
	}

	serveDone := make(chan struct{})
	close(serveDone)
	instance := &App{
		application:  application,
		stop:         make(chan struct{}),
		scheduleDone: scheduleDone,
		serveDone:    serveDone,
	}
	stopped := make(chan struct{})
	go func() {
		instance.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("Stop waited for the scheduler before cancelling the run")
	}
}

// TestSecondStartWaitsForStop proves that a quick stop-to-start cycle cannot
// run two Go servers or delete the lock of a live digest.
func TestSecondStartWaitsForStop(t *testing.T) {
	dir := t.TempDir()
	first, err := start(dir)
	if err != nil {
		t.Fatalf("first Start: %v", err)
	}
	defer first.Stop()

	lock := filepath.Join(dir, "run.lock")
	if err := os.WriteFile(lock, []byte("123"), 0o600); err != nil {
		t.Fatal(err)
	}

	type startResult struct {
		app *App
		err error
	}
	secondResult := make(chan startResult, 1)
	go func() {
		app, startErr := start(dir)
		secondResult <- startResult{app: app, err: startErr}
	}()
	select {
	case result := <-secondResult:
		if result.app != nil {
			result.app.Stop()
		}
		t.Fatalf("a second Start completed while the first instance was running: %v", result.err)
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := os.Stat(lock); err != nil {
		t.Fatalf("the blocked start removed a live run lock: %v", err)
	}

	first.Stop()
	var second *App
	select {
	case result := <-secondResult:
		if result.err != nil {
			t.Fatalf("the waiting Start failed after Stop: %v", result.err)
		}
		second = result.app
	case <-time.After(5 * time.Second):
		t.Fatal("the waiting Start did not resume after Stop")
	}
	if second == nil {
		t.Fatal("the waiting Start returned no instance")
	}
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		second.Stop()
		t.Fatalf("the new instance did not clear the stale lock: %v", err)
	}
	second.Stop()
}
