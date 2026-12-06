package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestAccountsAreIsolated(t *testing.T) {
	f := newFixture(t)
	accounts := f.app.Accounts()
	if len(accounts) != 1 {
		t.Fatalf("accounts = %d, want one", len(accounts))
	}
	first := accounts[0]
	if !strings.HasPrefix(f.app.Paths().DigestJSON, filepath.Join(f.app.dataDir, "accounts", first.ID)) {
		t.Fatalf("digest path = %q", f.app.Paths().DigestJSON)
	}

	second, err := f.app.AddAccount("second@example.com", "imap.example.com", "secret")
	if err != nil {
		t.Fatalf("add account: %v", err)
	}
	if len(f.app.Accounts()) != 2 {
		t.Fatalf("accounts = %d, want two", len(f.app.Accounts()))
	}
	if f.app.Config().ActiveAccount != second.ID {
		t.Fatalf("active = %q, want %q", f.app.Config().ActiveAccount, second.ID)
	}
	if got := f.app.Paths(); !strings.Contains(got.DigestJSON, second.ID) {
		t.Fatalf("active digest path = %q, want the second account", got.DigestJSON)
	}
	seen, err := f.app.activeRuntime().journal.SeenUIDs(context.Background())
	if err != nil || len(seen) != 0 {
		t.Fatalf("second journal: entries=%d err=%v", len(seen), err)
	}

	if err := f.app.SetActiveAccount(first.ID); err != nil {
		t.Fatalf("select first: %v", err)
	}
	if f.app.Config().ActiveAccount != first.ID {
		t.Fatalf("active = %q, want %q", f.app.Config().ActiveAccount, first.ID)
	}

	if err := f.app.RemoveAccount(second.ID); err != nil {
		t.Fatalf("remove second: %v", err)
	}
	if len(f.app.Accounts()) != 1 {
		t.Fatalf("accounts = %d after removal", len(f.app.Accounts()))
	}
	if err := f.app.RemoveAccount(first.ID); err == nil {
		t.Fatal("removing the last account must fail")
	}
}

func TestAddAccountRejectsDuplicatesAndLimit(t *testing.T) {
	f := newFixture(t)
	first := f.app.Accounts()[0]
	if _, err := f.app.AddAccount(first.Email, "imap.example.com", ""); err == nil {
		t.Fatal("duplicate address accepted")
	}
	for i := 0; i < 4; i++ {
		if _, err := f.app.AddAccount(
			"user"+string(rune('a'+i))+"@example.com", "imap.example.com", "",
		); err != nil {
			t.Fatalf("add %d: %v", i, err)
		}
	}
	if _, err := f.app.AddAccount("overflow@example.com", "imap.example.com", ""); err == nil {
		t.Fatal("sixth account accepted")
	}
}
