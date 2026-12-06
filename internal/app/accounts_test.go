package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
