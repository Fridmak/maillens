package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/Fridmak/maillens/internal/config"
)

// TestMutateConfigStartsFromLatestSnapshot proves that a mutation waiting for
// cfgMut re-reads the snapshot after the previous change was stored.
func TestMutateConfigStartsFromLatestSnapshot(t *testing.T) {
	f := newFixture(t)
	first := f.app.Accounts()[0]
	second, err := f.app.AddAccount("second@example.com", "imap.example.com", "secret", false)
	if err != nil {
		t.Fatalf("add account: %v", err)
	}
	if err := f.app.SetActiveAccount(first.ID); err != nil {
		t.Fatalf("select first: %v", err)
	}

	entered := make(chan struct{})
	release := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if err := f.app.MutateConfig(func(cfg *config.Config) error {
			close(entered)
			<-release
			cfg.MaxEmails = 42
			return nil
		}); err != nil {
			t.Errorf("mutate: %v", err)
		}
	}()
	<-entered
	go func() {
		defer wg.Done()
		if err := f.app.SetActiveAccount(second.ID); err != nil {
			t.Errorf("select second: %v", err)
		}
	}()
	close(release)
	wg.Wait()

	cfg := f.app.Config()
	if cfg.MaxEmails != 42 {
		t.Fatalf("MaxEmails = %d, want the first mutation", cfg.MaxEmails)
	}
	if cfg.ActiveAccount != second.ID {
		t.Fatalf("ActiveAccount = %q, want %q", cfg.ActiveAccount, second.ID)
	}
	loaded, err := config.Load(f.cfgPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if loaded.MaxEmails != 42 || loaded.ActiveAccount != second.ID {
		t.Fatalf("stored config lost a change: %+v", loaded)
	}
}

// TestSaveConfigStoresDetachedCopy proves that editing the caller's config
// after SaveConfig cannot change the running snapshot.
func TestSaveConfigStoresDetachedCopy(t *testing.T) {
	f := newFixture(t)
	cfg := f.app.Config()
	if err := f.app.SaveConfig(cfg); err != nil {
		t.Fatalf("save: %v", err)
	}
	cfg.Accounts[0].Email = "changed@example.com"
	cfg.LLM.Providers[0].Model = "changed-model"

	stored := f.app.Config()
	if stored.Accounts[0].Email == "changed@example.com" {
		t.Fatal("the account slice aliases the caller's config")
	}
	if stored.LLM.Providers[0].Model == "changed-model" {
		t.Fatal("the provider slice aliases the caller's config")
	}
}

// TestSaveSetupFailureKeepsMemory proves that a keystore failure after the
// config write restores the file and never publishes the rejected snapshot.
func TestSaveSetupFailureKeepsMemory(t *testing.T) {
	f := newFixture(t)
	before := f.app.Config()
	if err := f.app.keys.Close(); err != nil {
		t.Fatalf("close keystore: %v", err)
	}
	candidate := f.app.Config()
	candidate.MaxEmails = 42
	if err := f.app.SaveSetup(candidate, "new-password", ""); err == nil {
		t.Fatal("SaveSetup succeeded with a closed keystore")
	}
	if got := f.app.Config().MaxEmails; got != before.MaxEmails {
		t.Fatalf("memory changed after a failed save: MaxEmails = %d", got)
	}
}

// TestPromptSaveFailureKeepsMemory covers the HTTP path: a model edit is made
// on a detached copy, so a failed config write must not change the live
// snapshot.
func TestPromptSaveFailureKeepsMemory(t *testing.T) {
	f := newFixture(t)
	before := f.app.Config().LLM.Providers[0].Model
	// A directory in place of config.json makes the atomic save fail.
	if err := os.Remove(f.cfgPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(f.cfgPath, 0o755); err != nil {
		t.Fatal(err)
	}

	handler := f.app.NewServer().Handler()
	request := httptest.NewRequest(http.MethodPost, "/api/prompt",
		strings.NewReader(`{"model":"must-not-apply"}`))
	request.Host = "127.0.0.1:47821"
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("save prompt: %d %s", recorder.Code, recorder.Body.String())
	}
	if got := f.app.Config().LLM.Providers[0].Model; got != before {
		t.Fatalf("model changed after a failed save: %q", got)
	}
}

// TestSettingsSaveFailureKeepsMemory proves that a rejected settings form does
// not publish a partially applied config.
func TestSettingsSaveFailureKeepsMemory(t *testing.T) {
	f := newFixture(t)
	before := f.app.Config()
	handler := f.app.NewServer().Handler()
	request := httptest.NewRequest(http.MethodPost, "/api/settings",
		strings.NewReader(`{"max_emails":101}`))
	request.Host = "127.0.0.1:47821"
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("invalid settings: %d %s", recorder.Code, recorder.Body.String())
	}
	if got := f.app.Config().MaxEmails; got != before.MaxEmails {
		t.Fatalf("MaxEmails changed after a rejected form: %d", got)
	}

	// A write failure is a server error, not a validation error.
	if err := os.Remove(f.cfgPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(f.cfgPath, 0o755); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"max_emails": 20})
	request = httptest.NewRequest(http.MethodPost, "/api/settings", strings.NewReader(string(body)))
	request.Host = "127.0.0.1:47821"
	request.Header.Set("Content-Type", "application/json")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("storage failure: %d %s", recorder.Code, recorder.Body.String())
	}
	if got := f.app.Config().MaxEmails; got != before.MaxEmails {
		t.Fatalf("MaxEmails changed after a failed save: %d", got)
	}
}
