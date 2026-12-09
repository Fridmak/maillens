package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/llmprovider"
)

func TestDefault(t *testing.T) {
	cfg := Default()

	if len(cfg.Accounts) != 0 {
		t.Errorf("Accounts = %d, want empty", len(cfg.Accounts))
	}
	if cfg.DaysBack != 7 {
		t.Errorf("DaysBack = %d, want 7", cfg.DaysBack)
	}
	if cfg.MaxEmails != 10 {
		t.Errorf("MaxEmails = %d, want 10", cfg.MaxEmails)
	}
	if cfg.BodyChars != 4000 {
		t.Errorf("BodyChars = %d, want 4000", cfg.BodyChars)
	}
	if cfg.MinIntervalMinutes != 240 {
		t.Errorf("MinIntervalMinutes = %d, want 240", cfg.MinIntervalMinutes)
	}
	if cfg.DailyEmailLimit != 120 {
		t.Errorf("DailyEmailLimit = %d, want 120", cfg.DailyEmailLimit)
	}
	if cfg.DailyTokenLimit != DefaultDailyTokenLimit {
		t.Errorf("DailyTokenLimit = %d, want %d", cfg.DailyTokenLimit, DefaultDailyTokenLimit)
	}
	if !cfg.OpenBrowser {
		t.Error("OpenBrowser = false, want true")
	}
	if cfg.OpenOnNewMail {
		t.Error("OpenOnNewMail = true, want false")
	}
	if len(cfg.LLM.Providers) != 1 {
		t.Fatalf("LLM.Providers = %d, want one default profile", len(cfg.LLM.Providers))
	}
	free := cfg.LLM.Providers[0]
	if cfg.LLM.Active != free.ID || free.ID != llmprovider.FreePresetID {
		t.Errorf("active provider = %q, free id = %q", cfg.LLM.Active, free.ID)
	}
	if free.Model != "openai-fast" {
		t.Errorf("LLM model = %q, want openai-fast", free.Model)
	}
	if free.MaxTokens != 1500 {
		t.Errorf("LLM.MaxTokens = %d, want 1500", free.MaxTokens)
	}
	if free.BaseURL == "" {
		t.Error("LLM.BaseURL is empty")
	}
	if !free.Keyless || free.MinIntervalSeconds != 45 || free.BatchSize != 5 {
		t.Errorf("free profile limits = %+v", free)
	}
	if free.APIKeyFile != "" {
		t.Error("default config must not embed personal file paths")
	}
	if cfg.LLM.BaseURL != "" || cfg.LLM.Model != "" {
		t.Error("default config must not use the legacy LLM fields")
	}
	if err := cfg.Validate(); err == nil {
		t.Error("Default().Validate() = nil, want an error because email is empty")
	}
}

func TestLoadMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")

	cfg, err := Load(path)
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Load() error = %v, want os.ErrNotExist", err)
	}
	if !reflect.DeepEqual(cfg, Default()) {
		t.Fatalf("Load() = %+v, want Default()", cfg)
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("Load created %q; stat error = %v", path, statErr)
	}
}

func TestLoadFillsDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	writeFile(t, path, `{"email": "user@example.com", "days_back": 3}`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(cfg.Accounts) != 1 || cfg.Accounts[0].Email != "user@example.com" {
		t.Fatalf("accounts = %+v", cfg.Accounts)
	}
	if cfg.Accounts[0].IMAPHost != DefaultIMAPHost {
		t.Errorf("IMAPHost = %q", cfg.Accounts[0].IMAPHost)
	}
	if cfg.ActiveAccount != cfg.Accounts[0].ID {
		t.Errorf("ActiveAccount = %q", cfg.ActiveAccount)
	}
	if cfg.DaysBack != 3 {
		t.Errorf("DaysBack = %d, want 3", cfg.DaysBack)
	}
	if cfg.MaxEmails != 10 {
		t.Errorf("MaxEmails = %d, want default 10", cfg.MaxEmails)
	}
	if len(cfg.LLM.Providers) != 1 || cfg.LLM.Providers[0].Model != "openai-fast" {
		t.Errorf("LLM = %+v, want the free default profile", cfg.LLM)
	}
}

func TestLoadPythonConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	writeFile(t, path, `{
  "email": "user@example.com",
  "imap_host": "imap.example.com",
  "password_file": "C:\\keys\\password",
  "days_back": 14,
  "cutoff_date": "2026-01-02",
  "max_emails": 25,
  "body_chars": 900,
  "min_interval_minutes": 60,
  "daily_email_limit": 50,
  "open_browser": false,
  "open_on_new_mail": true,
  "llm": {
    "base_url": "https://api.example.com/v1",
    "api_key_env": "TEST_API_KEY",
    "api_key_file": "C:\\keys\\api",
    "model": "test-model",
    "max_tokens": 4096
  },
  "telegram": {
    "bot_token_env": "TEST_BOT_TOKEN",
    "chat_id": "42"
  }
}`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(cfg.Accounts) != 1 {
		t.Fatalf("accounts = %+v", cfg.Accounts)
	}
	if cfg.Accounts[0].Email != "user@example.com" {
		t.Errorf("Email = %q", cfg.Accounts[0].Email)
	}
	if cfg.Accounts[0].IMAPHost != "imap.example.com" {
		t.Errorf("IMAPHost = %q", cfg.Accounts[0].IMAPHost)
	}
	if cfg.Accounts[0].PasswordFile != `C:\keys\password` {
		t.Errorf("PasswordFile = %q", cfg.Accounts[0].PasswordFile)
	}
	if cfg.DaysBack != 14 || cfg.MaxEmails != 25 || cfg.BodyChars != 900 {
		t.Errorf("numeric fields = %d/%d/%d", cfg.DaysBack, cfg.MaxEmails, cfg.BodyChars)
	}
	if cfg.CutoffDate != "2026-01-02" {
		t.Errorf("CutoffDate = %q", cfg.CutoffDate)
	}
	if cfg.MinIntervalMinutes != 60 || cfg.DailyEmailLimit != 50 {
		t.Errorf("intervals = %d/%d", cfg.MinIntervalMinutes, cfg.DailyEmailLimit)
	}
	if cfg.OpenBrowser || !cfg.OpenOnNewMail {
		t.Errorf("browser flags = %t/%t", cfg.OpenBrowser, cfg.OpenOnNewMail)
	}
	if len(cfg.LLM.Providers) != 1 {
		t.Fatalf("LLM = %+v, want one migrated profile", cfg.LLM)
	}
	legacy := cfg.LLM.Providers[0]
	if cfg.LLM.Active != "default" || legacy.ID != "default" || legacy.Name != "Основной" {
		t.Errorf("migrated profile = %+v", legacy)
	}
	if legacy.BaseURL != "https://api.example.com/v1" ||
		legacy.APIKeyEnv != "TEST_API_KEY" ||
		legacy.APIKeyFile != `C:\keys\api` ||
		legacy.Model != "test-model" ||
		legacy.MaxTokens != 4096 {
		t.Errorf("LLM profile = %+v", legacy)
	}
	if cfg.LLM.BaseURL != "" || cfg.LLM.APIKeyFile != "" || cfg.LLM.Model != "" {
		t.Errorf("legacy fields survived normalization: %+v", cfg.LLM)
	}
	if cfg.Telegram.BotTokenEnv != "TEST_BOT_TOKEN" || cfg.Telegram.ChatID != "42" {
		t.Errorf("Telegram = %+v", cfg.Telegram)
	}
}

func TestLoadMigratesLegacyFreeEndpoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	writeFile(t, path, `{
  "email": "user@example.com",
  "llm": {
    "base_url": "https://text.pollinations.ai/v1",
    "model": "openai-fast",
    "max_tokens": 1500
  }
}`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	profile := cfg.LLM.Providers[0]
	if profile.Keyless != true || profile.MinIntervalSeconds != 45 || profile.BatchSize != 5 {
		t.Fatalf("free preset defaults were not applied: %+v", profile)
	}
	if profile.ID != "default" || cfg.LLM.Active != "default" {
		t.Fatalf("migrated id = %q active = %q", profile.ID, cfg.LLM.Active)
	}
}

func TestLoadKeepsProviderList(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	writeFile(t, path, `{
  "email": "user@example.com",
  "llm": {
    "active": "work",
    "providers": [
      {"id": "free", "name": "Бесплатный", "base_url": "https://text.pollinations.ai/v1", "model": "openai-fast", "max_tokens": 1500, "keyless": true, "batch_size": 5, "min_interval_seconds": 45},
      {"id": "work", "name": "Работа", "base_url": "https://api.example.com/v1", "model": "model-x", "max_tokens": 8000, "batch_size": 8, "min_interval_seconds": 0}
    ]
  }
}`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(cfg.LLM.Providers) != 2 || cfg.LLM.Active != "work" {
		t.Fatalf("providers = %+v active = %q", cfg.LLM.Providers, cfg.LLM.Active)
	}
	if cfg.LLM.Providers[0].Keyless != true || cfg.LLM.Providers[1].Model != "model-x" {
		t.Fatalf("profiles = %+v", cfg.LLM.Providers)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
}

func TestLoadProviderListWithoutActive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	writeFile(t, path, `{
  "email": "user@example.com",
  "llm": {"providers": [{"id": "work", "base_url": "https://api.example.com/v1", "model": "m"}]}
}`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.LLM.Active != "work" {
		t.Fatalf("active = %q, want the first profile", cfg.LLM.Active)
	}
}

func TestLoadBrokenJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	writeFile(t, path, `{"email": `)

	cfg, err := Load(path)
	if err == nil {
		t.Fatal("Load() error = nil, want a parse error")
	}
	if !reflect.DeepEqual(cfg, Default()) {
		t.Fatalf("Load() = %+v, want Default() on parse error", cfg)
	}
}

func TestLoadErrors(t *testing.T) {
	if _, err := Load("   "); err == nil {
		t.Error("Load(empty path) error = nil")
	}

	dir := t.TempDir()
	if _, err := Load(dir); err == nil {
		t.Error("Load(directory) error = nil")
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "config.json")

	cfg := Default()
	cfg.Email = "user@example.com"
	cfg.DaysBack = 30
	cfg.CutoffDate = "2026-03-04"
	cfg.MaxEmails = 7
	cfg.BodyChars = 800
	cfg.OpenBrowser = false
	cfg.OpenOnNewMail = true
	cfg.LLM.Providers[0].APIKeyFile = "C:\\keys\\api"
	cfg.LLM.Providers[0].Model = "custom-model"
	cfg.Telegram.ChatID = "100"

	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := cfg.Normalized()
	if !reflect.DeepEqual(loaded, want) {
		t.Errorf("round trip mismatch:\n got %+v\nwant %+v", loaded, want)
	}

	leftovers, err := filepath.Glob(filepath.Join(filepath.Dir(path), "*.tmp-*"))
	if err != nil {
		t.Fatalf("Glob() error = %v", err)
	}
	if len(leftovers) != 0 {
		t.Errorf("Save left temporary files: %v", leftovers)
	}
}

func TestSaveOverwrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")

	first := Default()
	first.Email = "first@example.com"
	second := Default()
	second.Email = "second@example.com"

	if err := Save(path, first); err != nil {
		t.Fatalf("first Save() error = %v", err)
	}
	if err := Save(path, second); err != nil {
		t.Fatalf("second Save() error = %v", err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(loaded.Accounts) != 1 || loaded.Accounts[0].Email != "second@example.com" {
		t.Errorf("Accounts = %+v, want the second address", loaded.Accounts)
	}
}

func TestSaveErrors(t *testing.T) {
	cfg := Default()
	cfg.Email = "user@example.com"

	if err := Save(" ", cfg); err == nil {
		t.Error("Save(empty path) error = nil")
	}

	dir := t.TempDir()
	if err := Save(dir, cfg); err == nil {
		t.Error("Save(existing directory) error = nil")
	}

	blocker := filepath.Join(t.TempDir(), "blocker")
	writeFile(t, blocker, "not a directory")
	if err := Save(filepath.Join(blocker, "config.json"), cfg); err == nil {
		t.Error("Save(path under a file) error = nil")
	}
}

func TestValidate(t *testing.T) {
	valid := func() Config {
		cfg := Default()
		cfg.Email = "user@example.com"
		return cfg
	}

	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr string
	}{
		{name: "valid", mutate: func(*Config) {}},
		{
			name:    "email required",
			mutate:  func(c *Config) { c.Email = "  " },
			wantErr: "email",
		},
		{
			name:    "email has no at sign",
			mutate:  func(c *Config) { c.Email = "user.example.com" },
			wantErr: "не похож",
		},
		{
			name:    "max emails low",
			mutate:  func(c *Config) { c.MaxEmails = 0 },
			wantErr: "max_emails",
		},
		{
			name:    "max emails high",
			mutate:  func(c *Config) { c.MaxEmails = 101 },
			wantErr: "max_emails",
		},
		{
			name:    "days back zero",
			mutate:  func(c *Config) { c.DaysBack = 0 },
			wantErr: "days_back",
		},
		{
			name:    "body chars too small",
			mutate:  func(c *Config) { c.BodyChars = 199 },
			wantErr: "body_chars",
		},
		{
			name:    "daily limit zero",
			mutate:  func(c *Config) { c.DailyEmailLimit = 0 },
			wantErr: "daily_email_limit",
		},
		{
			name:    "background interval negative",
			mutate:  func(c *Config) { c.MinIntervalMinutes = -1 },
			wantErr: "min_interval_minutes",
		},
		{
			name:    "background interval too large",
			mutate:  func(c *Config) { c.MinIntervalMinutes = 10081 },
			wantErr: "min_interval_minutes",
		},
		{
			name:    "background interval disabled",
			mutate:  func(c *Config) { c.MinIntervalMinutes = 0 },
			wantErr: "",
		},
		{
			name:    "notification level unknown",
			mutate:  func(c *Config) { c.NotifyImportance = "sometimes" },
			wantErr: "notify_importance",
		},
		{
			name:    "notification level off",
			mutate:  func(c *Config) { c.NotifyImportance = "off" },
			wantErr: "",
		},
		{
			name:    "notification level empty",
			mutate:  func(c *Config) { c.NotifyImportance = "" },
			wantErr: "",
		},
		{
			name:    "cutoff wrong format",
			mutate:  func(c *Config) { c.CutoffDate = "05.12.2026" },
			wantErr: "cutoff_date",
		},
		{
			name:    "cutoff impossible date",
			mutate:  func(c *Config) { c.CutoffDate = "2026-02-30" },
			wantErr: "cutoff_date",
		},
		{
			name:    "cutoff valid leap day",
			mutate:  func(c *Config) { c.CutoffDate = "2024-02-29" },
			wantErr: "",
		},
		{
			name:    "base url required",
			mutate:  func(c *Config) { c.LLM.Providers[0].BaseURL = " " },
			wantErr: "адрес",
		},
		{
			name:    "model required",
			mutate:  func(c *Config) { c.LLM.Providers[0].Model = "" },
			wantErr: "модель",
		},
		{
			name:    "base url plain http",
			mutate:  func(c *Config) { c.LLM.Providers[0].BaseURL = "http://api.example.com/v1" },
			wantErr: "https",
		},
		{
			name:    "base url loopback http allowed",
			mutate:  func(c *Config) { c.LLM.Providers[0].BaseURL = "http://127.0.0.1:8080/v1" },
			wantErr: "",
		},
		{
			name:    "base url userinfo",
			mutate:  func(c *Config) { c.LLM.Providers[0].BaseURL = "https://user:pass@api.example.com/v1" },
			wantErr: "логин",
		},
		{
			name:    "base url fragment",
			mutate:  func(c *Config) { c.LLM.Providers[0].BaseURL = "https://api.example.com/v1#frag" },
			wantErr: "fragment",
		},
		{
			name:    "active provider unknown",
			mutate:  func(c *Config) { c.LLM.Active = "missing" },
			wantErr: "active",
		},
		{
			name:    "profile budget out of range",
			mutate:  func(c *Config) { c.LLM.Providers[0].MaxTokens = 1 },
			wantErr: "max_tokens",
		},
		{
			name:    "profile batch out of range",
			mutate:  func(c *Config) { c.LLM.Providers[0].BatchSize = 21 },
			wantErr: "batch_size",
		},
		{
			name:    "imap host with scheme",
			mutate:  func(c *Config) { c.IMAPHost = "imaps://imap.gmail.com" },
			wantErr: "imap_host",
		},
		{
			name:    "imap host with port",
			mutate:  func(c *Config) { c.IMAPHost = "imap.gmail.com:993" },
			wantErr: "imap_host",
		},
		{
			name:    "imap host valid",
			mutate:  func(c *Config) { c.IMAPHost = "imap.gmail.com" },
			wantErr: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := valid()
			tt.mutate(&cfg)
			err := cfg.Validate()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() error = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Validate() = nil, want an error containing %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("Validate() = %q, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestEffectiveMaxEmails(t *testing.T) {
	tests := []struct {
		value int
		want  int
	}{
		{value: -100, want: 1},
		{value: 0, want: 1},
		{value: 1, want: 1},
		{value: 10, want: 10},
		{value: 100, want: 100},
		{value: 101, want: 100},
		{value: 10000, want: 100},
	}
	for _, tt := range tests {
		cfg := Config{MaxEmails: tt.value}
		if got := cfg.EffectiveMaxEmails(); got != tt.want {
			t.Errorf("MaxEmails %d: EffectiveMaxEmails() = %d, want %d", tt.value, got, tt.want)
		}
	}
}

func TestCutoffTime(t *testing.T) {
	empty := Default()
	moment, ok, err := empty.CutoffTime()
	if err != nil {
		t.Fatalf("CutoffTime() error = %v", err)
	}
	if ok {
		t.Error("CutoffTime() ok = true for an empty cutoff")
	}
	if !moment.IsZero() {
		t.Errorf("CutoffTime() = %v, want zero time", moment)
	}

	cfg := Config{CutoffDate: " 2026-12-05 "}
	moment, ok, err = cfg.CutoffTime()
	if err != nil {
		t.Fatalf("CutoffTime() error = %v", err)
	}
	if !ok {
		t.Fatal("CutoffTime() ok = false, want true")
	}
	if want := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC); !moment.Equal(want) {
		t.Errorf("CutoffTime() = %v, want %v", moment, want)
	}
	if moment.Location() != time.UTC {
		t.Errorf("CutoffTime() location = %v, want UTC", moment.Location())
	}

	bad := Config{CutoffDate: "2026-13-01"}
	if _, ok, err := bad.CutoffTime(); err == nil || ok {
		t.Errorf("CutoffTime(invalid) = (ok %t, err %v), want an error", ok, err)
	}
}

func TestNormalizedCopiesSlices(t *testing.T) {
	cfg := Default()
	cfg.Accounts = []Account{{
		ID: "acc-test", Email: "user@example.com", IMAPHost: "imap.gmail.com", Enabled: true,
	}}
	cfg.ActiveAccount = "acc-test"

	copied := cfg.Normalized()
	copied.Accounts[0].Email = "changed@example.com"
	copied.LLM.Providers[0].Model = "changed-model"
	if cfg.Accounts[0].Email != "user@example.com" {
		t.Fatalf("Normalized aliases the account slice: %q", cfg.Accounts[0].Email)
	}
	if cfg.LLM.Providers[0].Model != "openai-fast" {
		t.Fatalf("Normalized aliases the provider slice: %q", cfg.LLM.Providers[0].Model)
	}
}

func TestExampleConfigLoads(t *testing.T) {
	cfg, err := Load(filepath.Join("..", "..", "config.example.json"))
	if err != nil {
		t.Fatalf("load example: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("example validation: %v", err)
	}
	if len(cfg.LLM.Providers) != 2 || cfg.LLM.Active != "free" {
		t.Fatalf("example providers = %+v active=%q", cfg.LLM.Providers, cfg.LLM.Active)
	}
	if cfg.LLM.Providers[0].Keyless != true || cfg.LLM.Providers[1].APIKeyEnv != "OPENCODE_API_KEY" {
		t.Fatalf("example profiles = %+v", cfg.LLM.Providers)
	}
}

func TestSaveWritesJSONKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg := Default()
	cfg.Email = "user@example.com"
	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	for _, key := range []string{
		`"accounts"`, `"active_account"`, `"daily_token_limit"`, `"days_back"`,
		`"cutoff_date"`, `"max_emails"`, `"body_chars"`,
		`"min_interval_minutes"`, `"daily_email_limit"`, `"open_browser"`,
		`"open_on_new_mail"`, `"llm"`, `"active"`, `"providers"`, `"id"`,
		`"name"`, `"base_url"`, `"model"`, `"max_tokens"`, `"keyless"`,
		`"batch_size"`, `"min_interval_seconds"`, `"telegram"`,
		`"bot_token_env"`, `"chat_id"`,
	} {
		if !strings.Contains(string(data), key) {
			t.Errorf("config.json does not contain key %s", key)
		}
	}
	if strings.Contains(string(data), `"api_key_file"`) || strings.Contains(string(data), `"api_key_env"`) {
		t.Error("config.json still carries the legacy LLM key fields")
	}
}

// writeFile creates a file with the given content and fails the test on error.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
}
