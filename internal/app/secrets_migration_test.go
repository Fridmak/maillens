package app

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/keystore"
	"github.com/Fridmak/maillens/internal/llmprovider"
	"github.com/Fridmak/maillens/internal/secretbox"
	"github.com/Fridmak/maillens/internal/secrets"
)

// encryptedTestBox returns a fixed AES box for the migration tests.
func encryptedTestBox(t *testing.T, fill byte) secretbox.Box {
	t.Helper()
	box, err := secretbox.NewAESGCM(bytes.Repeat([]byte{fill}, 32))
	if err != nil {
		t.Fatalf("test box: %v", err)
	}
	return box
}

// legacyConfig writes a config with one account password file and one legacy
// provider key file.
func legacyConfig(t *testing.T, dir, passwordPath, keyPath string) config.Config {
	t.Helper()
	accountID := config.AccountID("user@example.com")
	cfg := config.Default()
	cfg.Accounts = []config.Account{{
		ID:           accountID,
		Email:        "user@example.com",
		IMAPHost:     config.DefaultIMAPHost,
		PasswordFile: passwordPath,
		Enabled:      true,
	}}
	cfg.ActiveAccount = accountID
	cfg.LLM.Active = "work"
	cfg.LLM.Providers = []llmprovider.Profile{{
		ID:         "work",
		Name:       "Work",
		BaseURL:    "https://api.example.com/v1",
		Model:      "model",
		APIKeyFile: keyPath,
	}}
	if err := config.Save(filepath.Join(dir, "config.json"), cfg); err != nil {
		t.Fatalf("save config: %v", err)
	}
	return cfg
}

func TestMigrationMovesLegacySecretsIntoEncryptedStore(t *testing.T) {
	dir := t.TempDir()
	accountID := config.AccountID("user@example.com")
	passwordPath := filepath.Join(dir, "credentials", "gmail-"+accountID+".password")
	if err := os.MkdirAll(filepath.Dir(passwordPath), 0o700); err != nil {
		t.Fatal(err)
	}
	const password = "gmail-legacy-password"
	if err := os.WriteFile(passwordPath, []byte(password), 0o600); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(dir, "legacy.key")
	const apiKey = "sk-legacy-api-key"
	if err := os.WriteFile(keyPath, []byte(apiKey), 0o600); err != nil {
		t.Fatal(err)
	}

	// The old keystore kept provider keys as plaintext in llm_keys.
	const oldKey = "sk-old-keystore-key"
	raw, err := sql.Open("sqlite", "file:"+filepath.ToSlash(filepath.Join(dir, "secrets.db")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`CREATE TABLE llm_keys (provider_id TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO llm_keys VALUES ('default', ?, '2026-01-01T00:00:00Z')`, oldKey); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	cfg := legacyConfig(t, dir, passwordPath, keyPath)
	application, err := Build(filepath.Join(dir, "config.json"),
		WithSecretBox(encryptedTestBox(t, 11)),
		WithModel(fakeModel{}),
	)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer application.Close()

	loaded, err := config.Load(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if len(loaded.Accounts) != 1 || loaded.Accounts[0].PasswordFile != "" {
		t.Fatalf("password file reference survived: %+v", loaded.Accounts)
	}
	if len(loaded.LLM.Providers) != 1 || loaded.LLM.Providers[0].APIKeyFile != "" {
		t.Fatalf("api key file reference survived: %+v", loaded.LLM.Providers)
	}
	if loaded.LLM.Active != cfg.LLM.Active {
		t.Fatalf("active provider = %q", loaded.LLM.Active)
	}
	for _, path := range []string{passwordPath, keyPath} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("legacy file %s still exists: %v", path, err)
		}
	}
	if value, err := application.keys.GetPassword(accountID); err != nil || value != password {
		t.Fatalf("stored password = %q, %v", value, err)
	}
	if value, err := application.keys.Get("work"); err != nil || value != apiKey {
		t.Fatalf("stored provider key = %q, %v", value, err)
	}
	if value, err := application.keys.Get("default"); err != nil || value != oldKey {
		t.Fatalf("migrated old key = %q, %v", value, err)
	}
	if passwordSet, apiKeySet := application.SecretStatus(); !passwordSet || !apiKeySet {
		t.Fatalf("status after migration: password=%v api_key=%v", passwordSet, apiKeySet)
	}
	if problem := application.SecretProblem(); problem != "" {
		t.Fatalf("unexpected secret problem: %s", problem)
	}

	for _, name := range []string{"secrets.db", "secrets.db-wal", "secrets.db-shm"} {
		payload, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for _, plaintext := range []string{password, apiKey, oldKey} {
			if bytes.Contains(payload, []byte(plaintext)) {
				t.Fatalf("%s contains plaintext %q", name, plaintext)
			}
		}
	}
}

func TestMissingLegacyPasswordFileIsNotFatal(t *testing.T) {
	dir := t.TempDir()
	accountID := config.AccountID("user@example.com")
	cfg := config.Default()
	cfg.Accounts = []config.Account{{
		ID:           accountID,
		Email:        "user@example.com",
		IMAPHost:     config.DefaultIMAPHost,
		PasswordFile: filepath.Join(dir, "credentials", "missing.password"),
		Enabled:      true,
	}}
	cfg.ActiveAccount = accountID
	cfgPath := filepath.Join(dir, "config.json")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	application, err := Build(cfgPath, WithSecretBox(encryptedTestBox(t, 21)))
	if err != nil {
		t.Fatalf("build with a missing legacy password must succeed: %v", err)
	}
	defer application.Close()

	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if loaded.Accounts[0].PasswordFile != "" {
		t.Fatalf("missing password reference was not cleared: %q", loaded.Accounts[0].PasswordFile)
	}
	if _, err := application.keys.GetPassword(accountID); !errors.Is(err, keystore.ErrNotFound) {
		t.Fatalf("keystore row for a missing file = %v, want ErrNotFound", err)
	}
	if passwordSet, _ := application.SecretStatus(); passwordSet {
		t.Fatal("a missing file was reported as a configured password")
	}
	if err := application.Config().Validate(); err != nil {
		t.Fatalf("the application is not usable after the migration: %v", err)
	}
}

func TestEmptyLegacyPasswordFileIsNotFatal(t *testing.T) {
	dir := t.TempDir()
	accountID := config.AccountID("user@example.com")
	passwordPath := filepath.Join(dir, "credentials", "empty.password")
	if err := os.MkdirAll(filepath.Dir(passwordPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(passwordPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Accounts = []config.Account{{
		ID:           accountID,
		Email:        "user@example.com",
		IMAPHost:     config.DefaultIMAPHost,
		PasswordFile: passwordPath,
		Enabled:      true,
	}}
	cfg.ActiveAccount = accountID
	cfgPath := filepath.Join(dir, "config.json")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	application, err := Build(cfgPath, WithSecretBox(encryptedTestBox(t, 22)))
	if err != nil {
		t.Fatalf("build with an empty legacy password must succeed: %v", err)
	}
	defer application.Close()

	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if loaded.Accounts[0].PasswordFile != "" {
		t.Fatalf("empty password reference was not cleared: %q", loaded.Accounts[0].PasswordFile)
	}
	if _, err := application.keys.GetPassword(accountID); !errors.Is(err, keystore.ErrNotFound) {
		t.Fatalf("keystore row for an empty file = %v, want ErrNotFound", err)
	}
	if _, err := os.Stat(passwordPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the empty file inside the data dir was not removed: %v", err)
	}
}

func TestMissingLegacyAPIKeyFileKeepsEnv(t *testing.T) {
	t.Setenv("MAILLENS_MIGRATION_API_KEY", "env-key")
	dir := t.TempDir()
	accountID := config.AccountID("user@example.com")
	cfg := config.Default()
	cfg.Accounts = []config.Account{{
		ID:       accountID,
		Email:    "user@example.com",
		IMAPHost: config.DefaultIMAPHost,
		Enabled:  true,
	}}
	cfg.ActiveAccount = accountID
	cfg.LLM.Active = "work"
	cfg.LLM.Providers = []llmprovider.Profile{{
		ID:         "work",
		Name:       "Work",
		BaseURL:    "https://api.example.com/v1",
		Model:      "model",
		APIKeyFile: filepath.Join(dir, "missing.key"),
		APIKeyEnv:  "MAILLENS_MIGRATION_API_KEY",
	}}
	cfgPath := filepath.Join(dir, "config.json")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	application, err := Build(cfgPath, WithSecretBox(encryptedTestBox(t, 23)))
	if err != nil {
		t.Fatalf("build with a missing legacy key must succeed: %v", err)
	}
	defer application.Close()

	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	profile := loaded.LLM.Providers[0]
	if profile.APIKeyFile != "" {
		t.Fatalf("missing key reference was not cleared: %q", profile.APIKeyFile)
	}
	if profile.APIKeyEnv != "MAILLENS_MIGRATION_API_KEY" {
		t.Fatalf("environment reference was changed: %q", profile.APIKeyEnv)
	}
	if _, err := application.keys.Get("work"); !errors.Is(err, keystore.ErrNotFound) {
		t.Fatalf("keystore row for a missing file = %v, want ErrNotFound", err)
	}
	if _, apiKeySet := application.SecretStatus(); !apiKeySet {
		t.Fatal("the environment key is not reported as configured")
	}
	key, err := secrets.APIKeyFor(application.keys, llmprovider.Resolved{
		ID:        "work",
		APIKeyEnv: profile.APIKeyEnv,
	})
	if err != nil || key != "env-key" {
		t.Fatalf("runtime key = %q, %v; want the environment value", key, err)
	}
}

func TestEmptyLegacyAPIKeyFileKeepsEnv(t *testing.T) {
	t.Setenv("MAILLENS_MIGRATION_EMPTY_KEY", "env-empty-key")
	dir := t.TempDir()
	accountID := config.AccountID("user@example.com")
	keyPath := filepath.Join(dir, "empty.key")
	if err := os.WriteFile(keyPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Accounts = []config.Account{{
		ID:       accountID,
		Email:    "user@example.com",
		IMAPHost: config.DefaultIMAPHost,
		Enabled:  true,
	}}
	cfg.ActiveAccount = accountID
	cfg.LLM.Active = "work"
	cfg.LLM.Providers = []llmprovider.Profile{{
		ID:         "work",
		Name:       "Work",
		BaseURL:    "https://api.example.com/v1",
		Model:      "model",
		APIKeyFile: keyPath,
		APIKeyEnv:  "MAILLENS_MIGRATION_EMPTY_KEY",
	}}
	cfgPath := filepath.Join(dir, "config.json")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	application, err := Build(cfgPath, WithSecretBox(encryptedTestBox(t, 24)))
	if err != nil {
		t.Fatalf("build with an empty legacy key must succeed: %v", err)
	}
	defer application.Close()

	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	profile := loaded.LLM.Providers[0]
	if profile.APIKeyFile != "" || profile.APIKeyEnv != "MAILLENS_MIGRATION_EMPTY_KEY" {
		t.Fatalf("legacy references after migration: %q %q", profile.APIKeyFile, profile.APIKeyEnv)
	}
	if _, err := application.keys.Get("work"); !errors.Is(err, keystore.ErrNotFound) {
		t.Fatalf("keystore row for an empty file = %v, want ErrNotFound", err)
	}
	if _, err := os.Stat(keyPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the empty key file inside the data dir was not removed: %v", err)
	}
}

func TestAPIKeyEnvWinsOverExistingLegacyFile(t *testing.T) {
	t.Setenv("MAILLENS_MIGRATION_ENV_WINS", "env-key")
	dataDir := t.TempDir()
	outside := t.TempDir()
	keyPath := filepath.Join(outside, "legacy.key")
	if err := os.WriteFile(keyPath, []byte("file-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	accountID := config.AccountID("user@example.com")
	cfg := config.Default()
	cfg.Accounts = []config.Account{{
		ID:       accountID,
		Email:    "user@example.com",
		IMAPHost: config.DefaultIMAPHost,
		Enabled:  true,
	}}
	cfg.ActiveAccount = accountID
	cfg.LLM.Active = "work"
	cfg.LLM.Providers = []llmprovider.Profile{{
		ID:         "work",
		Name:       "Work",
		BaseURL:    "https://api.example.com/v1",
		Model:      "model",
		APIKeyFile: keyPath,
		APIKeyEnv:  "MAILLENS_MIGRATION_ENV_WINS",
	}}
	cfgPath := filepath.Join(dataDir, "config.json")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	application, err := Build(cfgPath, WithSecretBox(encryptedTestBox(t, 25)))
	if err != nil {
		t.Fatalf("build with env and a legacy file must succeed: %v", err)
	}
	defer application.Close()

	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	profile := loaded.LLM.Providers[0]
	if profile.APIKeyFile != "" || profile.APIKeyEnv != "MAILLENS_MIGRATION_ENV_WINS" {
		t.Fatalf("legacy references after migration: %q %q", profile.APIKeyFile, profile.APIKeyEnv)
	}
	if _, err := application.keys.Get("work"); !errors.Is(err, keystore.ErrNotFound) {
		t.Fatalf("the legacy file was imported despite the environment: %v", err)
	}
	if _, err := os.Stat(keyPath); err != nil {
		t.Fatalf("an external legacy file was deleted: %v", err)
	}
	key, err := secrets.APIKeyFor(application.keys, llmprovider.Resolved{
		ID:        "work",
		APIKeyEnv: profile.APIKeyEnv,
	})
	if err != nil || key != "env-key" {
		t.Fatalf("runtime key = %q, %v; want the environment value", key, err)
	}
}

func TestAPIKeyEnvNameWithoutValueImportsLegacyFile(t *testing.T) {
	t.Setenv("MAILLENS_MIGRATION_EMPTY_ENV", "")
	dataDir := t.TempDir()
	outside := t.TempDir()
	keyPath := filepath.Join(outside, "legacy.key")
	if err := os.WriteFile(keyPath, []byte("file-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	accountID := config.AccountID("user@example.com")
	cfg := config.Default()
	cfg.Accounts = []config.Account{{
		ID:       accountID,
		Email:    "user@example.com",
		IMAPHost: config.DefaultIMAPHost,
		Enabled:  true,
	}}
	cfg.ActiveAccount = accountID
	cfg.LLM.Active = "work"
	cfg.LLM.Providers = []llmprovider.Profile{{
		ID:         "work",
		Name:       "Work",
		BaseURL:    "https://api.example.com/v1",
		Model:      "model",
		APIKeyFile: keyPath,
		APIKeyEnv:  "MAILLENS_MIGRATION_EMPTY_ENV",
	}}
	cfgPath := filepath.Join(dataDir, "config.json")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	application, err := Build(cfgPath, WithSecretBox(encryptedTestBox(t, 31)))
	if err != nil {
		t.Fatalf("build with an env name but no value must succeed: %v", err)
	}
	defer application.Close()

	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	profile := loaded.LLM.Providers[0]
	if profile.APIKeyFile != "" || profile.APIKeyEnv != "MAILLENS_MIGRATION_EMPTY_ENV" {
		t.Fatalf("legacy references after migration: %q %q", profile.APIKeyFile, profile.APIKeyEnv)
	}
	if value, err := application.keys.Get("work"); err != nil || value != "file-key" {
		t.Fatalf("file key was not imported: %q, %v", value, err)
	}
	key, err := secrets.APIKeyFor(application.keys, llmprovider.Resolved{
		ID:        "work",
		APIKeyEnv: profile.APIKeyEnv,
	})
	if err != nil || key != "file-key" {
		t.Fatalf("runtime key = %q, %v; want the file value", key, err)
	}
	if _, err := os.Stat(keyPath); err != nil {
		t.Fatalf("an external legacy file was deleted: %v", err)
	}
}

func TestLostKeyFailsClosedAndIsVisible(t *testing.T) {
	dir := t.TempDir()
	accountID := config.AccountID("user@example.com")
	cfg := config.Default()
	cfg.Accounts = []config.Account{{
		ID:       accountID,
		Email:    "user@example.com",
		IMAPHost: config.DefaultIMAPHost,
		Enabled:  true,
	}}
	cfg.ActiveAccount = accountID
	cfg.LLM.Active = "work"
	cfg.LLM.Providers = []llmprovider.Profile{{
		ID:      "work",
		Name:    "Work",
		BaseURL: "https://api.example.com/v1",
		Model:   "model",
	}}
	cfgPath := filepath.Join(dir, "config.json")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	first, err := Build(cfgPath, WithSecretBox(encryptedTestBox(t, 12)))
	if err != nil {
		t.Fatalf("first build: %v", err)
	}
	const password = "lost-password-value"
	const apiKey = "sk-lost-api-key-value"
	if err := first.SaveSetup(first.Config(), password, apiKey); err != nil {
		t.Fatalf("save setup: %v", err)
	}
	_ = first.Close()

	second, err := Build(cfgPath, WithSecretBox(encryptedTestBox(t, 13)))
	if err != nil {
		t.Fatalf("second build must start and report the problem: %v", err)
	}
	defer second.Close()
	if passwordSet, apiKeySet := second.SecretStatus(); passwordSet || apiKeySet {
		t.Fatalf("a lost key reported secrets: password=%v api_key=%v", passwordSet, apiKeySet)
	}
	if _, err := second.keys.GetPassword(accountID); !errors.Is(err, keystore.ErrDecrypt) {
		t.Fatalf("password read error = %v", err)
	}
	problem := second.SecretProblem()
	if !strings.Contains(problem, "расшифровать") {
		t.Fatalf("secret problem = %q", problem)
	}
	for _, secret := range []string{password, apiKey} {
		if strings.Contains(problem, secret) {
			t.Fatalf("secret problem leaks %q: %s", secret, problem)
		}
	}
	checks := second.Selfcheck(context.Background(), false)
	found := false
	for _, check := range checks {
		if strings.Contains(check.Detail, "расшифровать") {
			found = true
			if check.OK {
				t.Fatalf("decrypt failure reported as OK: %+v", check)
			}
		}
	}
	if !found {
		t.Fatalf("selfcheck hides the decrypt failure: %+v", checks)
	}

	handler := second.NewServer().Handler()
	for _, path := range []string{"/api/settings", "/settings"} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Host = "127.0.0.1:47821"
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s status = %d", path, recorder.Code)
		}
		body := recorder.Body.String()
		if !strings.Contains(body, "расшифровать") {
			t.Fatalf("%s hides the decrypt failure: %s", path, body)
		}
		for _, secret := range []string{password, apiKey} {
			if strings.Contains(body, secret) {
				t.Fatalf("%s leaks %q", path, secret)
			}
		}
	}
}
