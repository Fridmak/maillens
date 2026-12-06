package secrets

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Fridmak/maillens/internal/config"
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
	cfg.LLM.APIKeyFile = keyPath
	cfg.LLM.APIKeyEnv = "MAILDIGEST_MISSING_ENV"

	password, err := Password(cfg)
	if err != nil || password != "pw" {
		t.Fatalf("password=%q err=%v", password, err)
	}
	key, err := APIKey(cfg)
	if err != nil || key != "key" {
		t.Fatalf("key=%q err=%v", key, err)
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
