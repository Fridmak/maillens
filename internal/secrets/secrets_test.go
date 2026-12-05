package secrets

import (
	"errors"
	"os"
	"path/filepath"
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
	cfg.PasswordFile = passwordPath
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
