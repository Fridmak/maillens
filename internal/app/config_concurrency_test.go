package app

import (
	"sync"
	"testing"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/llmprovider"
)

// TestConcurrentProviderSavesKeepBothChanges proves that two load-modify-save
// operations are serialised: neither may build its candidate from a snapshot
// that predates the other change.
func TestConcurrentProviderSavesKeepBothChanges(t *testing.T) {
	f := newFixture(t)
	profiles := []llmprovider.Profile{
		{Name: "Первый", BaseURL: "https://one.example/v1", Model: "one"},
		{Name: "Второй", BaseURL: "https://two.example/v1", Model: "two"},
	}
	var wg sync.WaitGroup
	errs := make(chan error, len(profiles))
	for _, profile := range profiles {
		wg.Add(1)
		go func(value llmprovider.Profile) {
			defer wg.Done()
			_, err := f.app.AddProvider(value, "")
			errs <- err
		}(profile)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("AddProvider: %v", err)
		}
	}

	loaded, err := config.Load(f.cfgPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if got := len(loaded.LLM.Providers); got != 3 {
		t.Fatalf("providers = %d, want the default profile and both new ones", got)
	}
	names := map[string]bool{}
	for _, profile := range loaded.LLM.Providers {
		names[profile.Name] = true
	}
	for _, want := range []string{"Первый", "Второй"} {
		if !names[want] {
			t.Fatalf("provider %q was lost: %+v", want, loaded.LLM.Providers)
		}
	}
}

// TestConcurrentAccountAndProviderSavesKeepBothChanges covers two different
// mutation paths that share one snapshot, not just two calls of one method.
func TestConcurrentAccountAndProviderSavesKeepBothChanges(t *testing.T) {
	f := newFixture(t)
	var wg sync.WaitGroup
	var accountErr, providerErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, accountErr = f.app.AddAccount("second@example.com", "imap.example.com", "secret", false)
	}()
	go func() {
		defer wg.Done()
		_, providerErr = f.app.AddProvider(llmprovider.Profile{
			Name: "Второй", BaseURL: "https://two.example/v1", Model: "two",
		}, "")
	}()
	wg.Wait()
	if accountErr != nil {
		t.Fatalf("AddAccount: %v", accountErr)
	}
	if providerErr != nil {
		t.Fatalf("AddProvider: %v", providerErr)
	}

	loaded, err := config.Load(f.cfgPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if got := len(loaded.Accounts); got != 2 {
		t.Fatalf("accounts = %d, want 2", got)
	}
	if got := len(loaded.LLM.Providers); got != 2 {
		t.Fatalf("providers = %d, want the default and the new one", got)
	}
	if loaded.LLM.Providers[0].Name == "Второй" && loaded.LLM.Providers[1].Name == "Второй" {
		t.Fatalf("duplicate provider: %+v", loaded.LLM.Providers)
	}
}

// TestSaveSetupRollsBackConfigWhenSecretWriteFails proves that a keystore
// failure does not leave config.json describing a value that was not stored.
func TestSaveSetupRollsBackConfigWhenSecretWriteFails(t *testing.T) {
	f := newFixture(t)
	before, err := config.Load(f.cfgPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	candidate := f.app.Config()
	candidate.MaxEmails = 42
	// A closed keystore makes the password write fail after the config save.
	if err := f.app.keys.Close(); err != nil {
		t.Fatalf("close keystore: %v", err)
	}
	if err := f.app.SaveSetup(candidate, "new-password", ""); err == nil {
		t.Fatal("SaveSetup succeeded with a closed keystore")
	}

	loaded, err := config.Load(f.cfgPath)
	if err != nil {
		t.Fatalf("load config after rollback: %v", err)
	}
	if loaded.MaxEmails != before.MaxEmails {
		t.Fatalf("MaxEmails = %d, want the previous %d", loaded.MaxEmails, before.MaxEmails)
	}
	if len(loaded.Accounts) != len(before.Accounts) {
		t.Fatalf("accounts = %d, want %d", len(loaded.Accounts), len(before.Accounts))
	}
}
