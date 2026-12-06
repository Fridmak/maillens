package secrets

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/llmprovider"
)

func TestValueFromEnvironment(t *testing.T) {
	t.Setenv("MAILDIGEST_TEST_KEY", "  env-secret  ")
	value, err := Value("MAILDIGEST_TEST_KEY", filepath.Join(t.TempDir(), "missing"))
	if err != nil {
		t.Fatalf("value: %v", err)
	}
	if value != "env-secret" {
		t.Fatalf("value=%q", value)
	}
}

func TestValueFromFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, []byte("file-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	value, err := Value("MAILDIGEST_MISSING_ENV", path)
	if err != nil {
		t.Fatalf("value: %v", err)
	}
	if value != "file-secret" {
		t.Fatalf("value=%q", value)
	}
}

func TestValueEmpty(t *testing.T) {
	if _, err := Value("", ""); !errors.Is(err, ErrEmpty) {
		t.Fatalf("expected ErrEmpty, got %v", err)
	}
	if _, err := Value("MAILDIGEST_MISSING_ENV", ""); !errors.Is(err, ErrEmpty) {
		t.Fatalf("expected ErrEmpty, got %v", err)
	}
}

func TestValueMissingFile(t *testing.T) {
	_, err := Value("MAILDIGEST_MISSING_ENV", filepath.Join(t.TempDir(), "nope"))
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestPasswordAndAPIKeyReadConfig(t *testing.T) {
	dir := t.TempDir()
	passwordPath := filepath.Join(dir, "password")
	keyPath := filepath.Join(dir, "key")
	if err := os.WriteFile(passwordPath, []byte("pw"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Accounts = []config.Account{{
		ID: "acc-test", Email: "user@example.com", IMAPHost: "imap.example.com",
		PasswordFile: passwordPath, Enabled: true,
	}}
	cfg.ActiveAccount = "acc-test"
	cfg.LLM.Providers[0].APIKeyFile = keyPath
	cfg.LLM.Providers[0].APIKeyEnv = "MAILDIGEST_MISSING_ENV"

	password, err := Password(cfg)
	if err != nil || password != "pw" {
		t.Fatalf("password=%q err=%v", password, err)
	}
	key, err := APIKey(cfg)
	if err != nil || key != "key" {
		t.Fatalf("key=%q err=%v", key, err)
	}
}

// fakeStore is a KeyStore with one stored value.
type fakeStore struct {
	values map[string]string
	err    error
}

// Get implements KeyStore. A missing value reports os.ErrNotExist, like the
// real keystore.
func (f fakeStore) Get(providerID string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	value, ok := f.values[providerID]
	if !ok {
		return "", os.ErrNotExist
	}
	return value, nil
}

// GetPassword implements PasswordStore.
func (f fakeStore) GetPassword(accountID string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	value, ok := f.values[accountID]
	if !ok {
		return "", os.ErrNotExist
	}
	return value, nil
}

func TestAPIKeyForPrefersTheStore(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "legacy.key")
	if err := os.WriteFile(filePath, []byte("file-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MAILDIGEST_TEST_KEY", "env-key")
	provider := llmprovider.Resolved{
		ID: "p1", APIKeyEnv: "MAILDIGEST_TEST_KEY", APIKeyFile: filePath,
	}

	key, err := APIKeyFor(fakeStore{values: map[string]string{"p1": "store-key"}}, provider)
	if err != nil || key != "store-key" {
		t.Fatalf("store key = %q, %v", key, err)
	}
	// A missing row falls back to the environment.
	key, err = APIKeyFor(fakeStore{values: map[string]string{}}, provider)
	if err != nil || key != "env-key" {
		t.Fatalf("env fallback = %q, %v", key, err)
	}
	// A decrypt or database error must not fall back to plaintext.
	if key, err := APIKeyFor(fakeStore{err: errors.New("boom")}, provider); err == nil || key != "" {
		t.Fatalf("broken store fell back to %q, %v", key, err)
	}
	t.Setenv("MAILDIGEST_TEST_KEY", "")
	key, err = APIKeyFor(nil, provider)
	if err != nil || key != "file-key" {
		t.Fatalf("file fallback = %q, %v", key, err)
	}
	if _, err := APIKeyFor(nil, llmprovider.Resolved{ID: "p1", APIKeyEnv: "MAILDIGEST_MISSING"}); !errors.Is(err, ErrEmpty) {
		t.Fatalf("empty error = %v", err)
	}
}

func TestPasswordForStorePrefersTheStore(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "password")
	if err := os.WriteFile(filePath, []byte("file-password"), 0o600); err != nil {
		t.Fatal(err)
	}
	account := config.Account{ID: "acc", PasswordFile: filePath}

	password, err := PasswordForStore(fakeStore{values: map[string]string{"acc": "stored"}}, account)
	if err != nil || password != "stored" {
		t.Fatalf("stored password = %q, %v", password, err)
	}
	password, err = PasswordForStore(fakeStore{values: map[string]string{}}, account)
	if err != nil || password != "file-password" {
		t.Fatalf("legacy fallback = %q, %v", password, err)
	}
	if password, err := PasswordForStore(fakeStore{err: errors.New("boom")}, account); err == nil || password != "" {
		t.Fatalf("broken store fell back to %q, %v", password, err)
	}
}

func TestMask(t *testing.T) {
	cases := []struct {
		name  string
		value string
		want  string
	}{
		{name: "empty", value: "", want: ""},
		{name: "short", value: "short", want: "*****"},
		{name: "medium", value: "abcdefghijkl", want: "ab...kl"},
		{name: "long", value: "sk-1234567890abcdefghij", want: "sk-1...ghij"},
		{name: "spaces", value: "  sk-1234567890abcdefghij  ", want: "sk-1...ghij"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := Mask(testCase.value); got != testCase.want {
				t.Fatalf("Mask(%q)=%q, want %q", testCase.value, got, testCase.want)
			}
		})
	}
	if masked := Mask("sk-1234567890abcdefghij"); strings.Contains(masked, "1234567890") {
		t.Fatalf("mask reveals the secret body: %q", masked)
	}
}
