package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/domain"
)

// writeAccountDigest stores one card in the given mailbox digest file.
func writeAccountDigest(t *testing.T, app *App, accountID, uid string) {
	t.Helper()
	runtime := app.runtimeFor(accountID)
	if runtime == nil {
		t.Fatalf("runtime %q is missing", accountID)
	}
	payload, err := json.Marshal(domain.Digest{
		Generated: "2026-12-05T20:00:00Z",
		Revision:  1,
		Total:     1,
		Items: []domain.Item{{
			Index: 1, UID: uid, MessageID: "<" + uid + "@x>", Subject: "Письмо " + uid,
			Importance: domain.ImportanceHigh, Category: domain.CategoryQuestion,
			Date: "Fri, 05 Dec 2026 10:00:00 +0500",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(runtime.paths.DigestJSON), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(runtime.paths.DigestJSON, payload, 0o600); err != nil {
		t.Fatal(err)
	}
}

// accountDigest reads one mailbox digest file.
func accountDigest(t *testing.T, app *App, accountID string) domain.Digest {
	t.Helper()
	runtime := app.runtimeFor(accountID)
	if runtime == nil {
		t.Fatalf("runtime %q is missing", accountID)
	}
	payload, err := os.ReadFile(runtime.paths.DigestJSON)
	if err != nil {
		t.Fatalf("read digest %s: %v", accountID, err)
	}
	var digest domain.Digest
	if err := json.Unmarshal(payload, &digest); err != nil {
		t.Fatalf("decode digest %s: %v", accountID, err)
	}
	return digest
}

func TestMarkReadUsesRequestedAccount(t *testing.T) {
	f := newFixture(t)
	first := f.app.Accounts()[0]
	second, err := f.app.AddAccount("second@example.com", "imap.example.com", "secret", true)
	if err != nil {
		t.Fatalf("add account: %v", err)
	}
	if err := f.app.SetActiveAccount(first.ID); err != nil {
		t.Fatalf("select first: %v", err)
	}
	writeAccountDigest(t, f.app, first.ID, "a1")
	writeAccountDigest(t, f.app, second.ID, "b1")

	result, err := f.app.MarkRead(context.Background(), second.ID, "b1")
	if err != nil {
		t.Fatalf("mark second: %v", err)
	}
	if result.Item.UID != "b1" {
		t.Fatalf("marked item=%+v", result.Item)
	}
	if digest := accountDigest(t, f.app, first.ID); len(digest.Items) != 1 || digest.Items[0].UID != "a1" {
		t.Fatalf("active mailbox changed: %+v", digest.Items)
	}
	if digest := accountDigest(t, f.app, second.ID); len(digest.Items) != 0 {
		t.Fatalf("requested mailbox was not marked: %+v", digest.Items)
	}
	if count, _ := f.app.runtimeFor(first.ID).journal.Count(context.Background()); count != 0 {
		t.Fatalf("active journal=%d, want 0", count)
	}
	if count, _ := f.app.runtimeFor(second.ID).journal.Count(context.Background()); count != 1 {
		t.Fatalf("requested journal=%d, want 1", count)
	}

	// An empty id keeps using the active mailbox.
	if _, err := f.app.MarkRead(context.Background(), "", "a1"); err != nil {
		t.Fatalf("mark active: %v", err)
	}
	if digest := accountDigest(t, f.app, first.ID); len(digest.Items) != 0 {
		t.Fatalf("empty account id did not use the active mailbox: %+v", digest.Items)
	}

	if _, err := f.app.MarkRead(context.Background(), "missing", "b1"); !errors.Is(err, domain.ErrAccountNotFound) {
		t.Fatalf("unknown account error = %v", err)
	}
}

func TestMarkReadReportsBusyWhileAccountLocked(t *testing.T) {
	f := newFixture(t)
	first := f.app.Accounts()[0]
	writeAccountDigest(t, f.app, first.ID, "a1")
	runtime := f.app.runtimeFor(first.ID)
	if runtime == nil {
		t.Fatal("active runtime is missing")
	}
	unlock, ok := runtime.tryLock()
	if !ok {
		t.Fatal("setup lock failed")
	}
	if _, err := f.app.MarkRead(context.Background(), first.ID, "a1"); !errors.Is(err, domain.ErrBusy) {
		unlock()
		t.Fatalf("mark while locked: err=%v, want busy", err)
	}
	unlock()
	if _, err := f.app.MarkRead(context.Background(), first.ID, "a1"); err != nil {
		t.Fatalf("mark after unlock: %v", err)
	}
}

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

	second, err := f.app.AddAccount("second@example.com", "imap.example.com", "secret", true)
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

func TestSelfcheckCoversEveryAccount(t *testing.T) {
	f := newFixture(t)
	if _, err := f.app.AddAccount("second@example.com", "imap.example.com", "secret", true); err != nil {
		t.Fatalf("add account: %v", err)
	}
	passwordRows, imapRows, privateRows := 0, 0, 0
	for _, check := range f.app.Selfcheck(context.Background(), false) {
		switch check.Name {
		case "Пароль":
			passwordRows++
			if !check.OK {
				t.Fatalf("password: %s", check.Detail)
			}
			if strings.Contains(check.Detail, "приватный режим") {
				privateRows++
			}
		case "IMAP":
			imapRows++
			if !check.OK {
				t.Fatalf("imap: %s", check.Detail)
			}
		}
	}
	if passwordRows != 2 || imapRows != 2 {
		t.Fatalf("password=%d imap=%d, want two rows each", passwordRows, imapRows)
	}
	if privateRows != 1 {
		t.Fatalf("private mode rows = %d, want one", privateRows)
	}
}

func TestAccountAPIThroughServer(t *testing.T) {
	f := newFixture(t)
	handler := f.app.NewServer().Handler()
	call := func(method, path, body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		request.Host = "127.0.0.1:47821"
		if body != "" {
			request.Header.Set("Content-Type", "application/json")
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}

	if response := call(http.MethodGet, "/api/accounts", ""); response.Code != http.StatusOK ||
		!strings.Contains(response.Body.String(), "user@example.com") {
		t.Fatalf("accounts: %d %s", response.Code, response.Body.String())
	}
	add := call(http.MethodPost, "/api/account/add",
		`{"email":"second@example.com","imap_host":"imap.example.com","password":"secret"}`)
	if add.Code != http.StatusOK {
		t.Fatalf("add: %d %s", add.Code, add.Body.String())
	}
	var added struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(add.Body.Bytes(), &added); err != nil || added.ID == "" {
		t.Fatalf("add body: %s", add.Body.String())
	}
	first := f.app.Accounts()[0].ID
	if response := call(http.MethodPost, "/api/account/select", `{"id":"`+first+`"}`); response.Code != http.StatusOK {
		t.Fatalf("select: %d %s", response.Code, response.Body.String())
	}
	if response := call(http.MethodPost, "/api/account/remove", `{"id":"`+added.ID+`"}`); response.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", response.Code, response.Body.String())
	}
	if len(f.app.Accounts()) != 1 {
		t.Fatalf("accounts after remove = %d", len(f.app.Accounts()))
	}
}

func TestRemoveAccountKeepsRuntimeWhenSaveFails(t *testing.T) {
	f := newFixture(t)
	first := f.app.Accounts()[0]
	second, err := f.app.AddAccount("second@example.com", "imap.example.com", "secret", true)
	if err != nil {
		t.Fatalf("add account: %v", err)
	}
	if err := f.app.SetActiveAccount(first.ID); err != nil {
		t.Fatalf("select first: %v", err)
	}

	// A directory in place of config.json makes the atomic save fail.
	if err := os.Remove(f.cfgPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(f.cfgPath, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := f.app.RemoveAccount(second.ID); err == nil {
		t.Fatal("expected the config save to fail")
	}
	if f.app.runtimeFor(second.ID) == nil {
		t.Fatal("runtime was removed before config.json was saved")
	}
	if _, err := f.app.runtimeFor(second.ID).journal.Count(context.Background()); err != nil {
		t.Fatalf("journal was closed after the failed save: %v", err)
	}
	if len(f.app.Accounts()) != 2 {
		t.Fatalf("accounts=%d, the failed removal changed the config", len(f.app.Accounts()))
	}

	// The operation must be retryable once the config file is writable again.
	if err := os.RemoveAll(f.cfgPath); err != nil {
		t.Fatal(err)
	}
	if err := config.Save(f.cfgPath, f.app.Config()); err != nil {
		t.Fatalf("restore config: %v", err)
	}
	if err := f.app.RemoveAccount(second.ID); err != nil {
		t.Fatalf("retry remove: %v", err)
	}
	if f.app.runtimeFor(second.ID) != nil {
		t.Fatal("runtime survived a successful removal")
	}
	if len(f.app.Accounts()) != 1 {
		t.Fatalf("accounts=%d after removal", len(f.app.Accounts()))
	}
}

func TestAddAccountRejectsDuplicatesAndLimit(t *testing.T) {
	f := newFixture(t)
	first := f.app.Accounts()[0]
	if _, err := f.app.AddAccount(first.Email, "imap.example.com", "", false); err == nil {
		t.Fatal("duplicate address accepted")
	}
	for i := 0; i < 4; i++ {
		if _, err := f.app.AddAccount(
			"user"+string(rune('a'+i))+"@example.com", "imap.example.com", "", false,
		); err != nil {
			t.Fatalf("add %d: %v", i, err)
		}
	}
	if _, err := f.app.AddAccount("overflow@example.com", "imap.example.com", "", false); err == nil {
		t.Fatal("sixth account accepted")
	}
}
