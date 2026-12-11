package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/digest"
	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/journal/sqlite"
	"github.com/Fridmak/maillens/internal/llm"
	"github.com/Fridmak/maillens/internal/llmprovider"
	"github.com/Fridmak/maillens/internal/update"
)

type depsFixture struct {
	savedPrompt      string
	savedConfig      config.Config
	savedPassword    string
	savedAPIKey      string
	setupCalls       int
	setupErr         error
	configSaves      int
	passwordSet      bool
	apiKeySet        bool
	apiKeyMasked     string
	loadConfigErr    error
	instructionsErr  error
	models           []string
	modelsErr        error
	modelsCalls      int
	markUID          string
	markAccountID    string
	runCalls         int
	runForce         bool
	runBusy          bool
	runBusyAccounts  map[string]bool
	runErr           error
	selfcheckLLM     bool
	digestValue      domain.Digest
	digestErr        error
	markErr          error
	markResult       digest.MarkResult
	markManyCalls    int
	markManyErr      error
	markManyResult   digest.MarkResult
	markManyUIDs     []string
	markManyRevision int
	markManyAccount  string
	accountErr       error
	accountCalls     int
	accountPrivate   bool
	selectedAccount  string
	providerCalls    int
	providerID       string
	providerKey      string
	providerErr      error
	providerTest     ProviderTest
	providerKeys     map[string]string
	providerKeySet   map[string]bool
	privateDefault   bool
	quota            QuotaStatus
	usage            UsageStatus
	updateResult     update.Result
	updateErr        error
}

func (f *depsFixture) currentConfig() (config.Config, error) {
	if f.loadConfigErr != nil {
		return config.Config{}, f.loadConfigErr
	}
	if f.savedConfig.Email != "" {
		return f.savedConfig.Normalized(), nil
	}
	cfg := config.Default()
	cfg.Email = "user@example.com"
	cfg.LLM.Providers[0].Model = "test-model"
	return cfg.Normalized(), nil
}

func newServer(t *testing.T) (*Server, *depsFixture) {
	t.Helper()
	fixture := &depsFixture{
		digestValue: domain.Digest{
			Generated: "2026-12-05T20:00:00Z",
			Revision:  4,
			Total:     1,
			Items: []domain.Item{{
				Index: 1, UID: "42", Subject: "Письмо", Importance: domain.ImportanceHigh,
				Category: domain.CategoryQuestion, Date: "Fri, 05 Dec 2026 10:00:00 +0500",
			}},
		},
		markResult: digest.MarkResult{Left: 0},
	}
	deps := Deps{
		Version: "test",
		UpdateCheck: func(context.Context) (update.Result, error) {
			return fixture.updateResult, fixture.updateErr
		},
		LoadConfig: fixture.currentConfig,
		MutateConfig: func(mutate func(*config.Config) error) error {
			fixture.configSaves++
			cfg, err := fixture.currentConfig()
			if err != nil {
				return err
			}
			if err := mutate(&cfg); err != nil {
				return err
			}
			cfg = cfg.Normalized()
			if err := cfg.Validate(); err != nil {
				return fmt.Errorf("%w: %v", ErrInvalidInput, err)
			}
			fixture.savedConfig = cfg
			return nil
		},
		SaveConfig: func(cfg config.Config) error {
			fixture.configSaves++
			fixture.savedConfig = cfg.Normalized()
			return nil
		},
		SaveSetup: func(cfg config.Config, password, apiKey string) error {
			fixture.setupCalls++
			if fixture.setupErr != nil {
				return fixture.setupErr
			}
			fixture.savedConfig = cfg.Normalized()
			fixture.savedPassword = password
			fixture.savedAPIKey = apiKey
			return nil
		},
		SaveSettings: func(mutate func(*config.Config) error, password, apiKey string) error {
			cfg, err := fixture.currentConfig()
			if err != nil {
				return err
			}
			if err := mutate(&cfg); err != nil {
				return err
			}
			cfg = cfg.Normalized()
			if err := cfg.Validate(); err != nil {
				return fmt.Errorf("%w: %v", ErrInvalidInput, err)
			}
			fixture.setupCalls++
			if fixture.setupErr != nil {
				return fixture.setupErr
			}
			fixture.savedConfig = cfg
			fixture.savedPassword = password
			fixture.savedAPIKey = apiKey
			return nil
		},
		SecretStatus: func() (passwordSet, apiKeySet bool) {
			return fixture.passwordSet, fixture.apiKeySet
		},
		MaskedAPIKey: func() string {
			return fixture.apiKeyMasked
		},
		ProviderKey: func(id string) (bool, string) {
			return fixture.providerKeySet[id], fixture.providerKeys[id]
		},
		AddProvider: func(profile llmprovider.Profile, apiKey string) (llmprovider.Profile, error) {
			fixture.providerCalls++
			fixture.providerID = profile.ID
			fixture.providerKey = apiKey
			if fixture.providerErr != nil {
				return llmprovider.Profile{}, fixture.providerErr
			}
			if profile.ID == "" {
				profile.ID = "new-provider"
			}
			return profile, nil
		},
		UpdateProvider: func(profile llmprovider.Profile, apiKey string) error {
			fixture.providerCalls++
			fixture.providerID = profile.ID
			fixture.providerKey = apiKey
			return fixture.providerErr
		},
		RemoveProvider: func(id string) error {
			fixture.providerCalls++
			fixture.providerID = id
			return fixture.providerErr
		},
		SetActiveProvider: func(id string) error {
			fixture.providerCalls++
			fixture.providerID = id
			return fixture.providerErr
		},
		TestProvider: func(_ context.Context, id string) (ProviderTest, error) {
			fixture.providerID = id
			return fixture.providerTest, fixture.providerErr
		},
		PrivateDefault: func() bool { return fixture.privateDefault },
		Quota:          func() QuotaStatus { return fixture.quota },
		Usage:          func() UsageStatus { return fixture.usage },
		Models: func(context.Context) ([]string, error) {
			fixture.modelsCalls++
			return fixture.models, fixture.modelsErr
		},
		Instructions: func() (string, error) { return "инструкция", fixture.instructionsErr },
		SaveInstructions: func(text string) error {
			fixture.savedPrompt = text
			return nil
		},
		Contract: "ФОРМАТ ОТВЕТА",
		Digest: func() (domain.Digest, error) {
			return fixture.digestValue, fixture.digestErr
		},
		DigestWithAccount: func() (domain.Digest, string, error) {
			return fixture.digestValue, fixture.selectedAccount, fixture.digestErr
		},
		AddAccount: func(email, host, password string, privateMode bool) (config.Account, error) {
			fixture.accountCalls++
			fixture.accountPrivate = privateMode
			return config.Account{ID: "acc-test"}, fixture.accountErr
		},
		UpdateAccount: func(id, email, host, password string) error {
			fixture.accountCalls++
			return fixture.accountErr
		},
		RemoveAccount: func(id string) error {
			fixture.accountCalls++
			return fixture.accountErr
		},
		SetActiveAccount: func(id string) error {
			fixture.accountCalls++
			if fixture.accountErr == nil {
				fixture.selectedAccount = id
			}
			return fixture.accountErr
		},
		MarkManyRead: func(_ context.Context, accountID string, request MarkRequest) (MarkResult, error) {
			fixture.markManyCalls++
			fixture.markManyAccount = accountID
			fixture.markManyUIDs = request.UIDs
			fixture.markManyRevision = request.Revision
			return MarkResult{
				Left:     fixture.markManyResult.Left,
				Marked:   fixture.markManyResult.Marked,
				Already:  fixture.markManyResult.Already,
				Skipped:  fixture.markManyResult.Skipped,
				Revision: fixture.markManyResult.Revision,
			}, fixture.markManyErr
		},
		RunAsync: func(force bool) error {
			fixture.runCalls++
			fixture.runForce = force
			return fixture.runErr
		},
		RunActiveAccount: func(id string) bool {
			if fixture.runBusyAccounts != nil {
				if busy, ok := fixture.runBusyAccounts[id]; ok {
					return busy
				}
			}
			return fixture.runBusy
		},
		Selfcheck: func(_ context.Context, includeLLM bool) []Check {
			fixture.selfcheckLLM = includeLLM
			return []Check{{Name: "config", OK: true, Detail: "ok"}}
		},
		Favicon: func() []byte { return []byte("<svg/>") },
		CSS:     func() string { return "body{}" },
		Now:     func() time.Time { return time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC) },
	}
	return New(deps), fixture
}

func do(t *testing.T, server *Server, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Host = "127.0.0.1:47821"
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	return recorder
}

func TestOpenAccountActivatesNotificationMailbox(t *testing.T) {
	server, fixture := newServer(t)
	response := do(t, server, http.MethodGet, "/open/acc-test", "", nil)
	if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/" {
		t.Fatalf("open account: status=%d location=%q", response.Code, response.Header().Get("Location"))
	}
	if fixture.accountCalls != 1 || fixture.selectedAccount != "acc-test" {
		t.Fatalf("account calls=%d selected=%q", fixture.accountCalls, fixture.selectedAccount)
	}
	page := do(t, server, http.MethodGet, "/", "", nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `data-account="acc-test"`) {
		t.Fatalf("digest page does not carry the opened mailbox: %d", page.Code)
	}

	navigation := do(t, server, http.MethodGet, "/open/acc-test", "",
		map[string]string{"Sec-Fetch-Mode": "navigate", "Sec-Fetch-Site": "none"})
	if navigation.Code != http.StatusSeeOther {
		t.Fatalf("top-level navigation: status=%d", navigation.Code)
	}
	crossSite := do(t, server, http.MethodGet, "/open/other", "",
		map[string]string{"Sec-Fetch-Mode": "no-cors", "Sec-Fetch-Site": "cross-site"})
	if crossSite.Code != http.StatusForbidden {
		t.Fatalf("cross-site image: status=%d", crossSite.Code)
	}
	if fixture.selectedAccount != "acc-test" {
		t.Fatalf("cross-site request changed the account to %q", fixture.selectedAccount)
	}

	fixture.accountErr = errors.New("account problem")
	stale := do(t, server, http.MethodGet, "/open/missing", "", nil)
	if stale.Code != http.StatusSeeOther || stale.Header().Get("Location") != "/" {
		t.Fatalf("stale account: status=%d location=%q", stale.Code, stale.Header().Get("Location"))
	}
}

func TestUpdateEndpoint(t *testing.T) {
	server, fixture := newServer(t)
	fixture.updateResult = update.Result{
		Current: "v1.2.1",
		Latest:  "v1.2.2",
		URL:     "https://github.com/Fridmak/maillens/releases/tag/v1.2.2",
		Update:  true,
	}
	response := do(t, server, http.MethodGet, "/api/update", "", nil)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"latest":"v1.2.2"`) {
		t.Fatalf("update: status=%d body=%s", response.Code, response.Body.String())
	}
	fixture.updateErr = errors.New("github unavailable")
	failed := do(t, server, http.MethodGet, "/api/update", "", nil)
	if failed.Code != http.StatusBadGateway {
		t.Fatalf("failed update: status=%d", failed.Code)
	}
}

func TestHelpPasswordPageServed(t *testing.T) {
	server, _ := newServer(t)
	response := do(t, server, http.MethodGet, "/help/mail-password", "", nil)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "apppasswords") {
		t.Fatalf("help page: status=%d", response.Code)
	}
}

func TestIndexAndDigest(t *testing.T) {
	server, fixture := newServer(t)
	fixture.digestValue.AccountID = "acc-test"
	page := do(t, server, http.MethodGet, "/", "", nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "Дайджест") {
		t.Fatalf("index: %d", page.Code)
	}
	payload := do(t, server, http.MethodGet, "/api/digest", "", nil)
	if payload.Code != http.StatusOK {
		t.Fatalf("digest status: %d", payload.Code)
	}
	var digestValue domain.Digest
	if err := json.Unmarshal(payload.Body.Bytes(), &digestValue); err != nil {
		t.Fatalf("digest json: %v", err)
	}
	if digestValue.Total != 1 || digestValue.Revision != 4 {
		t.Fatalf("digest=%+v", digestValue)
	}
	if digestValue.AccountID != "acc-test" || !strings.Contains(payload.Body.String(), `"account_id":"acc-test"`) {
		t.Fatalf("digest does not name its mailbox: %s", payload.Body.String())
	}
}

func TestDigestRunningFlag(t *testing.T) {
	server, fixture := newServer(t)
	fixture.digestValue.Pending = 2
	payload := do(t, server, http.MethodGet, "/api/digest", "", nil)
	if payload.Code != http.StatusOK {
		t.Fatalf("digest status: %d", payload.Code)
	}
	var idle struct {
		domain.Digest
		Running bool `json:"running"`
	}
	if err := json.Unmarshal(payload.Body.Bytes(), &idle); err != nil {
		t.Fatalf("digest json: %v", err)
	}
	if idle.Running {
		t.Fatalf("idle digest reports running: %s", payload.Body.String())
	}
	if idle.Total != 1 || idle.Pending != 2 || !strings.Contains(payload.Body.String(), `"running":false`) {
		t.Fatalf("digest payload=%s", payload.Body.String())
	}

	fixture.runBusy = true
	payload = do(t, server, http.MethodGet, "/api/digest", "", nil)
	if payload.Code != http.StatusOK {
		t.Fatalf("running digest status: %d", payload.Code)
	}
	if !strings.Contains(payload.Body.String(), `"running":true`) {
		t.Fatalf("running digest payload=%s", payload.Body.String())
	}
}

func TestSaveSettingsNotifyImportance(t *testing.T) {
	server, fixture := newServer(t)
	initial := do(t, server, http.MethodGet, "/api/settings", "", nil)
	if !strings.Contains(initial.Body.String(), `"notify_importance":"low"`) {
		t.Fatalf("default level: %s", initial.Body.String())
	}
	for _, level := range []string{"off", "high", "medium", "low"} {
		body := `{"notify_importance":"` + level + `"}`
		if response := do(t, server, http.MethodPost, "/api/settings", body, nil); response.Code != http.StatusOK {
			t.Fatalf("save %s: %d %s", level, response.Code, response.Body.String())
		}
		if got := string(fixture.savedConfig.NotifyImportance); got != level {
			t.Fatalf("stored %q, want %q", got, level)
		}
	}
	if fixture.runCalls != 0 {
		t.Fatalf("saving only the notification level started %d digest runs", fixture.runCalls)
	}
	saved := do(t, server, http.MethodGet, "/api/settings", "", nil)
	if !strings.Contains(saved.Body.String(), `"notify_importance":"low"`) {
		t.Fatalf("response after save: %s", saved.Body.String())
	}
}

func TestSettingsAndPrompt(t *testing.T) {
	server, fixture := newServer(t)
	page := do(t, server, http.MethodGet, "/settings", "", nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "Настройки") {
		t.Fatalf("settings: %d", page.Code)
	}
	prompt := do(t, server, http.MethodGet, "/api/prompt", "", nil)
	if prompt.Code != http.StatusOK || !strings.Contains(prompt.Body.String(), "инструкция") {
		t.Fatalf("prompt: %d", prompt.Code)
	}

	body := `{"prompt":"новая инструкция","cutoff":"2026-12-05","max_emails":20,"model":"m2"}`
	if response := do(t, server, http.MethodPost, "/api/prompt", body, nil); response.Code != http.StatusOK {
		t.Fatalf("save: %d %s", response.Code, response.Body.String())
	}
	if fixture.savedPrompt != "новая инструкция" || fixture.savedConfig.CutoffDate != "2026-12-05" {
		t.Fatalf("not saved: %+v", fixture)
	}
	if fixture.savedConfig.MaxEmails != 20 || fixture.savedConfig.LLM.Providers[0].Model != "m2" {
		t.Fatalf("config not saved: %+v", fixture.savedConfig)
	}

	if response := do(t, server, http.MethodPost, "/api/prompt", `{"cutoff":"05.12.2026"}`, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("bad cutoff: %d", response.Code)
	}
	if response := do(t, server, http.MethodPost, "/api/prompt", `{"prompt":"  "}`, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("empty prompt: %d", response.Code)
	}
	if response := do(t, server, http.MethodPost, "/api/prompt", `{"max_emails":101}`, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("bad max: %d", response.Code)
	}
	foreign := do(t, server, http.MethodPost, "/api/prompt", `{"cutoff":""}`, map[string]string{"Origin": "http://evil.example"})
	if foreign.Code != http.StatusForbidden {
		t.Fatalf("foreign origin: %d", foreign.Code)
	}
}

func TestSavePromptWithoutConfig(t *testing.T) {
	server, fixture := newServer(t)
	// The prompt form sends only the textarea: it must work before the
	// account is filled in, so SaveConfig is not called at all.
	if response := do(t, server, http.MethodPost, "/api/prompt", `{"prompt":"только промпт"}`, nil); response.Code != http.StatusOK {
		t.Fatalf("prompt only: %d %s", response.Code, response.Body.String())
	}
	if fixture.savedPrompt != "только промпт" {
		t.Fatalf("prompt=%q", fixture.savedPrompt)
	}
	if fixture.configSaves != 0 {
		t.Fatalf("prompt-only save touched config %d times", fixture.configSaves)
	}
	if response := do(t, server, http.MethodPost, "/api/prompt", `{"prompt":"с моделью","model":"m3"}`, nil); response.Code != http.StatusOK {
		t.Fatalf("prompt with model: %d", response.Code)
	}
	if fixture.configSaves != 1 || fixture.savedConfig.LLM.Providers[0].Model != "m3" {
		t.Fatalf("legacy client did not save the model: calls=%d cfg=%+v", fixture.configSaves, fixture.savedConfig)
	}
}

func TestGetSettingsHidesSecrets(t *testing.T) {
	server, fixture := newServer(t)
	fixture.savedConfig = config.Default()
	fixture.savedConfig.Email = "user@example.com"
	fixture.savedConfig.IMAPHost = "imap.example.com"
	fixture.savedConfig.PasswordFile = `C:\private\gmail.password`
	fixture.savedConfig.LLM.Providers[0].APIKeyFile = `C:\private\api.key`
	fixture.savedConfig.LLM.Providers[0].APIKeyEnv = "MAILLENS_SECRET_ENV"
	fixture.savedPassword = "super-secret-app-password"
	fixture.savedAPIKey = "super-secret-api-key"
	fixture.passwordSet = true
	fixture.apiKeySet = false

	response := do(t, server, http.MethodGet, "/api/settings", "", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("settings: %d %s", response.Code, response.Body.String())
	}
	var payload settingsResponse
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("settings json: %v", err)
	}
	if payload.Email != "user@example.com" || payload.IMAPHost != "imap.example.com" {
		t.Fatalf("account fields=%+v", payload)
	}
	if payload.DaysBack != 7 || payload.MaxEmails != 10 || payload.BodyChars != 4000 {
		t.Fatalf("limits=%+v", payload)
	}
	if payload.LLM.BaseURL == "" || payload.LLM.Model == "" || payload.LLM.MaxTokens <= 0 {
		t.Fatalf("llm=%+v", payload.LLM)
	}
	if !payload.PasswordSet || payload.APIKeySet {
		t.Fatalf("statuses: password=%v api_key=%v", payload.PasswordSet, payload.APIKeySet)
	}
	body := response.Body.String()
	for _, forbidden := range []string{
		"password_file", "api_key_file", "api_key_env",
		`C:\\private`, "MAILLENS_SECRET_ENV",
		fixture.savedPassword, fixture.savedAPIKey,
	} {
		if strings.Contains(body, forbidden) {
			t.Errorf("settings response leaks %q", forbidden)
		}
	}
}

func TestSaveSettings(t *testing.T) {
	server, fixture := newServer(t)
	body := `{
		"email": "new@example.com",
		"imap_host": "imap.example.com",
		"days_back": 14,
		"cutoff_date": "2026-12-01",
		"max_emails": 25,
		"body_chars": 2000,
		"min_interval_minutes": 60,
		"daily_email_limit": 50,
		"private_mode": true,
		"llm": {"base_url": "https://api.example.com/v1", "model": "model-2", "max_tokens": 9000},
		"password": "app-password",
		"api_key": "api-key"
	}`
	response := do(t, server, http.MethodPost, "/api/settings", body, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("save: %d %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"status":"ok"`) {
		t.Fatalf("body=%s", response.Body.String())
	}
	if fixture.setupCalls != 1 {
		t.Fatalf("setup calls=%d", fixture.setupCalls)
	}
	cfg := fixture.savedConfig
	if len(cfg.Accounts) != 1 || cfg.Accounts[0].Email != "new@example.com" ||
		cfg.Accounts[0].IMAPHost != "imap.example.com" || !cfg.Accounts[0].PrivateMode {
		t.Fatalf("account=%+v", cfg)
	}
	if cfg.DaysBack != 14 || cfg.CutoffDate != "2026-12-01" || cfg.MaxEmails != 25 || cfg.BodyChars != 2000 {
		t.Fatalf("limits=%+v", cfg)
	}
	if cfg.MinIntervalMinutes != 60 || cfg.DailyEmailLimit != 50 {
		t.Fatalf("schedule=%+v", cfg)
	}
	if cfg.LLM.Providers[0].BaseURL != "https://api.example.com/v1" ||
		cfg.LLM.Providers[0].Model != "model-2" ||
		cfg.LLM.Providers[0].MaxTokens != 9000 {
		t.Fatalf("llm=%+v", cfg.LLM.Providers[0])
	}
	if fixture.savedPassword != "app-password" || fixture.savedAPIKey != "api-key" {
		t.Fatalf("secrets: %q %q", fixture.savedPassword, fixture.savedAPIKey)
	}
	if fixture.runCalls != 1 {
		t.Fatalf("run calls=%d", fixture.runCalls)
	}
	if !fixture.runForce {
		t.Fatal("changing the cutoff and days back must force a rebuild")
	}
}

func TestSaveSettingsKeepsOmittedSecrets(t *testing.T) {
	server, fixture := newServer(t)
	if response := do(t, server, http.MethodPost, "/api/settings", `{"email":"user@example.com"}`, nil); response.Code != http.StatusOK {
		t.Fatalf("save: %d %s", response.Code, response.Body.String())
	}
	if fixture.savedPassword != "" || fixture.savedAPIKey != "" {
		t.Fatalf("omitted secrets were replaced: %q %q", fixture.savedPassword, fixture.savedAPIKey)
	}
	if fixture.savedConfig.PasswordFile != "" || fixture.savedConfig.LLM.Providers[0].APIKeyFile != "" {
		t.Fatalf("handler changed secret paths: %+v", fixture.savedConfig)
	}
	if fixture.runForce {
		t.Fatal("unchanged window must not force a rebuild")
	}

	server2, fixture2 := newServer(t)
	empty := `{"email":"user@example.com","password":"","api_key":""}`
	if response := do(t, server2, http.MethodPost, "/api/settings", empty, nil); response.Code != http.StatusOK {
		t.Fatalf("empty secrets: %d %s", response.Code, response.Body.String())
	}
	if fixture2.savedPassword != "" || fixture2.savedAPIKey != "" {
		t.Fatalf("empty secrets were replaced: %q %q", fixture2.savedPassword, fixture2.savedAPIKey)
	}
}

func TestSaveSettingsRejectsInvalidPayload(t *testing.T) {
	server, fixture := newServer(t)
	cases := []struct {
		body   string
		marker string
	}{
		{`{"email":""}`, "email"},
		{`{"email":"not-an-address"}`, "не похож на адрес почты"},
		{`{"max_emails":101}`, "max_emails"},
		{`{"days_back":0}`, "days_back"},
		{`{"body_chars":10}`, "body_chars"},
		{`{"daily_email_limit":0}`, "daily_email_limit"},
		{`{"cutoff_date":"05.12.2026"}`, "cutoff_date"},
		{`{"imap_host":"imap.gmail.com:993"}`, "imap_host"},
		{`{"llm":{"base_url":"ftp://example.com"}}`, "https"},
		{`{"notify_importance":"sometimes"}`, "notify_importance"},
	}
	for _, testCase := range cases {
		response := do(t, server, http.MethodPost, "/api/settings", testCase.body, nil)
		if response.Code != http.StatusBadRequest {
			t.Errorf("body=%s status=%d", testCase.body, response.Code)
			continue
		}
		if !strings.Contains(response.Body.String(), testCase.marker) {
			t.Errorf("body=%s answer=%s", testCase.body, response.Body.String())
		}
	}
	if fixture.setupCalls != 0 {
		t.Fatalf("invalid payload reached the save callback %d times", fixture.setupCalls)
	}

	foreign := do(t, server, http.MethodPost, "/api/settings", `{"email":"user@example.com"}`, map[string]string{"Origin": "http://evil.example"})
	if foreign.Code != http.StatusForbidden {
		t.Fatalf("foreign origin: %d", foreign.Code)
	}
	if fixture.setupCalls != 0 {
		t.Fatalf("foreign origin reached the save callback")
	}
	if broken := do(t, server, http.MethodPost, "/api/settings", `{`, nil); broken.Code != http.StatusBadRequest {
		t.Fatalf("bad json: %d", broken.Code)
	}
}

func TestSaveSettingsIgnoresRunErrors(t *testing.T) {
	server, fixture := newServer(t)
	fixture.runErr = ErrBusy
	if response := do(t, server, http.MethodPost, "/api/settings", `{"email":"user@example.com"}`, nil); response.Code != http.StatusOK {
		t.Fatalf("busy run: %d %s", response.Code, response.Body.String())
	}
	fixture.runErr = errors.New("boom")
	if response := do(t, server, http.MethodPost, "/api/settings", `{"email":"user@example.com"}`, nil); response.Code != http.StatusOK {
		t.Fatalf("failed run: %d %s", response.Code, response.Body.String())
	}
	if fixture.setupCalls != 2 {
		t.Fatalf("setup calls=%d", fixture.setupCalls)
	}
}

func TestProviderEndpoints(t *testing.T) {
	server, fixture := newServer(t)
	fixture.providerKeySet = map[string]bool{"free": true}
	fixture.providerKeys = map[string]string{"free": "sk-1...ghij"}
	fixture.providerTest = ProviderTest{Provider: "Работа", Model: "m", Reply: "работает", ElapsedMS: 12}
	fixture.quota = QuotaStatus{Date: "2026-12-06", Requests: 4, Limit: 95}

	if response := do(t, server, http.MethodPost, "/api/provider/select", `{"id":"work"}`, nil); response.Code != http.StatusOK {
		t.Fatalf("select: %d %s", response.Code, response.Body.String())
	}
	if fixture.providerID != "work" {
		t.Fatalf("selected = %q", fixture.providerID)
	}

	add := do(t, server, http.MethodPost, "/api/provider/add", `{
		"preset": "custom",
		"name": "Работа",
		"base_url": "https://api.example.com/v1",
		"model": "m",
		"api_key": "sk-test"
	}`, nil)
	if add.Code != http.StatusOK {
		t.Fatalf("add: %d %s", add.Code, add.Body.String())
	}
	if fixture.providerKey != "sk-test" {
		t.Fatalf("add key = %q", fixture.providerKey)
	}

	if response := do(t, server, http.MethodPost, "/api/provider/update", `{
		"id": "work", "name": "Работа", "base_url": "https://api.example.com/v1",
		"model": "m2", "max_tokens": 4000, "batch_size": 6, "min_interval_seconds": 0
	}`, nil); response.Code != http.StatusOK {
		t.Fatalf("update: %d %s", response.Code, response.Body.String())
	}

	test := do(t, server, http.MethodPost, "/api/provider/test", `{"id":"work"}`, nil)
	if test.Code != http.StatusOK || !strings.Contains(test.Body.String(), "работает") {
		t.Fatalf("test: %d %s", test.Code, test.Body.String())
	}

	if response := do(t, server, http.MethodPost, "/api/provider/remove", `{"id":"work"}`, nil); response.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", response.Code, response.Body.String())
	}

	settings := do(t, server, http.MethodGet, "/api/settings", "", nil)
	body := settings.Body.String()
	for _, marker := range []string{`"providers":[`, `"presets":[`, `"quota":{`, `"limit":95`, `"key_masked":"sk-1...ghij"`} {
		if !strings.Contains(body, marker) {
			t.Errorf("settings response misses %s: %s", marker, body)
		}
	}

	unknown := do(t, server, http.MethodPost, "/api/provider/add", `{"preset":"nope"}`, nil)
	if unknown.Code != http.StatusBadRequest {
		t.Fatalf("unknown preset: %d %s", unknown.Code, unknown.Body.String())
	}
}

func TestProviderEndpointErrors(t *testing.T) {
	server, fixture := newServer(t)
	fixture.providerErr = errors.New("поставщик занят")
	if response := do(t, server, http.MethodPost, "/api/provider/select", `{"id":"work"}`, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("select error: %d", response.Code)
	}
	if response := do(t, server, http.MethodPost, "/api/provider/test", `{"id":"work"}`, nil); response.Code != http.StatusBadGateway {
		t.Fatalf("test error: %d", response.Code)
	}
	foreign := do(t, server, http.MethodPost, "/api/provider/add", `{"preset":"free"}`, map[string]string{"Origin": "http://evil.example"})
	if foreign.Code != http.StatusForbidden {
		t.Fatalf("foreign origin: %d", foreign.Code)
	}
}

func TestProviderStorageErrorsAreServerErrors(t *testing.T) {
	server, fixture := newServer(t)
	fixture.providerErr = fmt.Errorf("save provider: %w", ErrStorage)
	cases := []string{
		`{"preset":"custom","name":"Работа","base_url":"https://api.example.com/v1","model":"m"}`,
	}
	for _, body := range cases {
		if response := do(t, server, http.MethodPost, "/api/provider/add", body, nil); response.Code != http.StatusInternalServerError {
			t.Fatalf("add storage failure: %d %s", response.Code, response.Body.String())
		}
	}
	if response := do(t, server, http.MethodPost, "/api/provider/update", `{"id":"work","base_url":"https://api.example.com/v1","model":"m"}`, nil); response.Code != http.StatusInternalServerError {
		t.Fatalf("update storage failure: %d %s", response.Code, response.Body.String())
	}

	fixture.providerErr = errors.New("неизвестный адрес")
	if response := do(t, server, http.MethodPost, "/api/provider/update", `{"id":"work","base_url":"ftp://example.com","model":"m"}`, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("validation failure: %d %s", response.Code, response.Body.String())
	}
}

func TestModelsUnsupportedIsNotAnError(t *testing.T) {
	server, fixture := newServer(t)
	fixture.modelsErr = llm.ErrModelsUnsupported
	response := do(t, server, http.MethodGet, "/api/models", "", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("models: %d %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"supported":false`) {
		t.Fatalf("body = %s", response.Body.String())
	}
}

func TestAccountAddUsesPrivateDefault(t *testing.T) {
	server, fixture := newServer(t)
	fixture.privateDefault = true
	if response := do(t, server, http.MethodPost, "/api/account/add", `{"email":"new@example.com"}`, nil); response.Code != http.StatusOK {
		t.Fatalf("add: %d %s", response.Code, response.Body.String())
	}
	if !fixture.accountPrivate {
		t.Fatal("a public provider must default a new mailbox to private mode")
	}
	if response := do(t, server, http.MethodPost, "/api/account/add", `{"email":"new2@example.com","private_mode":false}`, nil); response.Code != http.StatusOK {
		t.Fatalf("add explicit: %d", response.Code)
	}
	if fixture.accountPrivate {
		t.Fatal("an explicit false must be honoured")
	}
}

func TestAccountsListReportsPrivateMode(t *testing.T) {
	server, fixture := newServer(t)
	fixture.savedConfig = config.Default()
	fixture.savedConfig.Email = "user@example.com"
	fixture.savedConfig.Accounts = []config.Account{
		{ID: "acc-private", Email: "private@example.com", IMAPHost: "imap.gmail.com", PrivateMode: true, Enabled: true},
		{ID: "acc-public", Email: "public@example.com", IMAPHost: "imap.gmail.com", Enabled: true},
	}
	fixture.savedConfig.ActiveAccount = "acc-public"

	response := do(t, server, http.MethodGet, "/api/accounts", "", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("accounts: %d %s", response.Code, response.Body.String())
	}
	var payload struct {
		Accounts []struct {
			ID          string `json:"id"`
			PrivateMode bool   `json:"private_mode"`
			Active      bool   `json:"active"`
		} `json:"accounts"`
		Active string `json:"active"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("accounts json: %v", err)
	}
	if len(payload.Accounts) != 2 {
		t.Fatalf("accounts=%+v", payload.Accounts)
	}
	if !payload.Accounts[0].PrivateMode || payload.Accounts[1].PrivateMode {
		t.Fatalf("private flags=%+v", payload.Accounts)
	}
	if !payload.Accounts[1].Active || payload.Active != "acc-public" {
		t.Fatalf("active account=%q accounts=%+v", payload.Active, payload.Accounts)
	}
	// A public mailbox must report false explicitly, so the redrawn sidebar
	// never has to guess the state from a missing field.
	if !strings.Contains(response.Body.String(), `"private_mode":false`) {
		t.Fatalf("public mailbox omits private_mode: %s", response.Body.String())
	}
}

func TestSettingsUnavailable(t *testing.T) {
	server, fixture := newServer(t)
	fixture.loadConfigErr = errors.New("boom")
	if response := do(t, server, http.MethodGet, "/api/settings", "", nil); response.Code != http.StatusInternalServerError {
		t.Fatalf("get settings without config: %d", response.Code)
	}
	if response := do(t, server, http.MethodGet, "/settings", "", nil); response.Code != http.StatusInternalServerError {
		t.Fatalf("settings page without config: %d", response.Code)
	}
	if response := do(t, server, http.MethodPost, "/api/settings", `{"email":"user@example.com"}`, nil); response.Code != http.StatusInternalServerError {
		t.Fatalf("save without config: %d", response.Code)
	}
	fixture.loadConfigErr = nil
	fixture.instructionsErr = errors.New("boom")
	if response := do(t, server, http.MethodGet, "/settings", "", nil); response.Code != http.StatusInternalServerError {
		t.Fatalf("settings page without prompt: %d", response.Code)
	}
}

func TestSaveSettingsSaveError(t *testing.T) {
	server, fixture := newServer(t)
	fixture.setupErr = errors.New("disk full")
	response := do(t, server, http.MethodPost, "/api/settings", `{"email":"user@example.com"}`, nil)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("save error status: %d", response.Code)
	}
	if !strings.Contains(response.Body.String(), "Не удалось сохранить настройки") {
		t.Fatalf("save error body=%s", response.Body.String())
	}
	if fixture.runCalls != 0 {
		t.Fatalf("failed save started a run")
	}
}

func TestSettingsPageDoesNotEchoSecrets(t *testing.T) {
	server, fixture := newServer(t)
	fixture.savedConfig = config.Default()
	fixture.savedConfig.Email = "user@example.com"
	fixture.savedConfig.PasswordFile = `C:\private\gmail.password`
	fixture.savedConfig.LLM.Providers[0].APIKeyFile = `C:\private\api.key`
	fixture.savedConfig.LLM.Providers[0].APIKeyEnv = "MAILLENS_SECRET_ENV"
	fixture.savedPassword = "super-secret-app-password"
	fixture.savedAPIKey = "super-secret-api-key"
	fixture.passwordSet = true
	fixture.apiKeySet = false

	page := do(t, server, http.MethodGet, "/settings", "", nil)
	if page.Code != http.StatusOK {
		t.Fatalf("settings page: %d", page.Code)
	}
	body := page.Body.String()
	for _, secret := range []string{
		"password_file", "api_key_file", "api_key_env",
		`C:\\private`, "MAILLENS_SECRET_ENV",
		fixture.savedPassword, fixture.savedAPIKey,
	} {
		if strings.Contains(body, secret) {
			t.Errorf("settings page leaks %q", secret)
		}
	}
	if !strings.Contains(body, `id="password-state">задан</span>`) {
		t.Error("password status is not shown as set")
	}
	if !strings.Contains(body, `id="api-key-state">не требуется</span>`) {
		t.Error("api key status is not shown as not required")
	}
}

func TestModelsEndpoint(t *testing.T) {
	server, fixture := newServer(t)
	fixture.models = []string{"model-b", "model-a"}
	response := do(t, server, http.MethodGet, "/api/models", "", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("models: %d %s", response.Code, response.Body.String())
	}
	var payload struct {
		Models []string `json:"models"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("models json: %v", err)
	}
	if len(payload.Models) != 2 || payload.Models[0] != "model-b" || payload.Models[1] != "model-a" {
		t.Fatalf("models=%v", payload.Models)
	}
	if fixture.modelsCalls != 1 {
		t.Fatalf("models calls=%d", fixture.modelsCalls)
	}
}

func TestModelsEmptyList(t *testing.T) {
	server, _ := newServer(t)
	response := do(t, server, http.MethodGet, "/api/models", "", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("models: %d", response.Code)
	}
	if !strings.Contains(response.Body.String(), `"models":[]`) {
		t.Fatalf("empty list must be an array: %s", response.Body.String())
	}
}

func TestModelsMissingKey(t *testing.T) {
	server, fixture := newServer(t)
	fixture.modelsErr = llm.ErrMissingAPIKey
	response := do(t, server, http.MethodGet, "/api/models", "", nil)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("missing key: %d %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "Ключ API не задан") {
		t.Fatalf("body=%s", response.Body.String())
	}
}

func TestModelsProviderError(t *testing.T) {
	server, fixture := newServer(t)
	fixture.modelsErr = errors.New("llm: models http 503 Service Unavailable")
	response := do(t, server, http.MethodGet, "/api/models", "", nil)
	if response.Code != http.StatusBadGateway {
		t.Fatalf("provider error: %d %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"detail"`) || !strings.Contains(response.Body.String(), "503") {
		t.Fatalf("body=%s", response.Body.String())
	}
}

func TestModelsNotConfigured(t *testing.T) {
	server, _ := newServer(t)
	server.deps.Models = nil
	response := do(t, server, http.MethodGet, "/api/models", "", nil)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("models without callback: %d", response.Code)
	}
}

func TestAPIKeyNeverInResponses(t *testing.T) {
	server, fixture := newServer(t)
	const apiKey = "super-secret-api-key"
	fixture.savedConfig = config.Default()
	fixture.savedConfig.Email = "user@example.com"
	fixture.savedConfig.LLM.Providers[0].APIKeyFile = `C:\private\api.key`
	fixture.savedAPIKey = apiKey
	fixture.apiKeySet = true
	fixture.models = []string{"model-a"}
	fixture.modelsErr = errors.New("llm: models http 500 Internal Server Error")

	requests := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/settings", ""},
		{http.MethodGet, "/api/settings", ""},
		{http.MethodGet, "/api/models", ""},
		{http.MethodGet, "/api/prompt", ""},
		{http.MethodGet, "/api/digest", ""},
		{http.MethodGet, "/health", ""},
		{http.MethodPost, "/api/settings", `{"email":"user@example.com","api_key":"super-secret-api-key"}`},
		{http.MethodPost, "/api/prompt", `{"prompt":"инструкция"}`},
	}
	for _, request := range requests {
		response := do(t, server, request.method, request.path, request.body, nil)
		if request.path == "/api/models" && response.Code != http.StatusBadGateway {
			t.Fatalf("%s %s: %d", request.method, request.path, response.Code)
		}
		if strings.Contains(response.Body.String(), apiKey) || strings.Contains(response.Body.String(), `C:\private`) {
			t.Errorf("%s %s leaks the key or its path: %s", request.method, request.path, response.Body.String())
		}
	}
}

func TestMarkRead(t *testing.T) {
	server, fixture := newServer(t)
	if response := do(t, server, http.MethodPost, "/api/mark", `{"uid":"42","account_id":"acc-two","revision":9}`, nil); response.Code != http.StatusOK {
		t.Fatalf("mark: %d %s", response.Code, response.Body.String())
	}
	if fixture.markManyCalls != 1 || len(fixture.markManyUIDs) != 1 || fixture.markManyUIDs[0] != "42" ||
		fixture.markManyAccount != "acc-two" || fixture.markManyRevision != 9 {
		t.Fatalf("request = calls=%d uids=%v account=%q revision=%d",
			fixture.markManyCalls, fixture.markManyUIDs, fixture.markManyAccount, fixture.markManyRevision)
	}
	if fixture.markUID != "" {
		t.Fatalf("the single mark must use the revision-aware callback, got MarkRead(%q)", fixture.markUID)
	}
	if response := do(t, server, http.MethodPost, "/api/mark", `{"uid":"42"}`, nil); response.Code != http.StatusOK {
		t.Fatalf("mark without account: %d %s", response.Code, response.Body.String())
	}
	if fixture.markManyAccount != "" || fixture.markManyRevision != 0 {
		t.Fatalf("empty account and revision must stay empty, got account=%q revision=%d",
			fixture.markManyAccount, fixture.markManyRevision)
	}
	if response := do(t, server, http.MethodPost, "/api/mark", `{}`, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("no uid: %d", response.Code)
	}
	fixture.markManyErr = os.ErrNotExist
	if response := do(t, server, http.MethodPost, "/api/mark", `{"uid":"404"}`, nil); response.Code != http.StatusNotFound {
		t.Fatalf("not found: %d", response.Code)
	}
	fixture.markManyErr = fmt.Errorf("unknown: %w", ErrAccountNotFound)
	if response := do(t, server, http.MethodPost, "/api/mark", `{"uid":"42","account_id":"gone"}`, nil); response.Code != http.StatusNotFound {
		t.Fatalf("unknown account: %d", response.Code)
	}
	fixture.markManyErr = nil
	fixture.runBusy = true
	if response := do(t, server, http.MethodPost, "/api/mark", `{"uid":"42"}`, nil); response.Code != http.StatusConflict {
		t.Fatalf("busy: %d", response.Code)
	}
}

func TestMarkChecksRequestedAccountBusy(t *testing.T) {
	server, fixture := newServer(t)
	fixture.runBusyAccounts = map[string]bool{"acc-two": true}

	if response := do(t, server, http.MethodPost, "/api/mark", `{"uid":"42","account_id":"acc-two"}`, nil); response.Code != http.StatusConflict {
		t.Fatalf("busy requested mailbox: %d %s", response.Code, response.Body.String())
	}
	if response := do(t, server, http.MethodPost, "/api/mark", `{"uid":"42"}`, nil); response.Code != http.StatusOK {
		t.Fatalf("idle active mailbox was blocked: %d %s", response.Code, response.Body.String())
	}
	if response := do(t, server, http.MethodPost, "/api/mark-all", `{"uids":["1"],"account_id":"acc-two"}`, nil); response.Code != http.StatusConflict {
		t.Fatalf("busy requested mailbox (all): %d %s", response.Code, response.Body.String())
	}
	if response := do(t, server, http.MethodPost, "/api/mark-all", `{"uids":["1"]}`, nil); response.Code != http.StatusOK {
		t.Fatalf("idle active mailbox was blocked (all): %d %s", response.Code, response.Body.String())
	}
}

func TestMarkReadRequiresMarkMany(t *testing.T) {
	server, _ := newServer(t)
	server.deps.MarkManyRead = nil
	if response := do(t, server, http.MethodPost, "/api/mark", `{"uid":"42","account_id":"acc-two"}`, nil); response.Code != http.StatusNotImplemented {
		t.Fatalf("unconfigured mark: %d %s", response.Code, response.Body.String())
	}
}

func TestMarkReadStaleRevisionDoesNotMarkCard(t *testing.T) {
	dir := t.TempDir()
	paths := digest.Paths{DigestJSON: filepath.Join(dir, "digest.json")}
	current := domain.Digest{
		Generated: "2026-12-05T20:00:00Z",
		Revision:  4,
		Total:     1,
		Items: []domain.Item{{
			Index: 1, UID: "42", MessageID: "<m42@x>", Subject: "Письмо",
			Importance: domain.ImportanceHigh, Category: domain.CategoryQuestion,
		}},
	}
	payload, err := json.Marshal(current)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.DigestJSON, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := sqlite.Open(filepath.Join(dir, "maillens.db"))
	if err != nil {
		t.Fatalf("open journal: %v", err)
	}
	defer func() { _ = store.Close() }()
	service := digest.New(digest.Deps{Journal: store})

	server, _ := newServer(t)
	server.deps.MarkManyRead = func(ctx context.Context, _ string, request MarkRequest) (MarkResult, error) {
		result, err := service.MarkManyRead(ctx, paths, digest.MarkRequest{UIDs: request.UIDs, Revision: request.Revision}, 15)
		return MarkResult{
			Left:     result.Left,
			Marked:   result.Marked,
			Already:  result.Already,
			Skipped:  result.Skipped,
			Revision: result.Revision,
		}, err
	}

	stale := do(t, server, http.MethodPost, "/api/mark", `{"uid":"42","revision":3}`, nil)
	if stale.Code != http.StatusConflict {
		t.Fatalf("stale revision: %d %s", stale.Code, stale.Body.String())
	}
	if body := stale.Body.String(); !strings.Contains(body, `"stale"`) {
		t.Fatalf("body=%s", body)
	}
	if count, err := store.Count(context.Background()); err != nil || count != 0 {
		t.Fatalf("journal rows=%d err=%v, a stale mark must not reach the journal", count, err)
	}
	afterPayload, err := os.ReadFile(paths.DigestJSON)
	if err != nil {
		t.Fatal(err)
	}
	var after domain.Digest
	if err := json.Unmarshal(afterPayload, &after); err != nil {
		t.Fatal(err)
	}
	if after.Revision != 4 || len(after.Items) != 1 || after.Items[0].UID != "42" {
		t.Fatalf("digest changed: revision=%d items=%+v", after.Revision, after.Items)
	}

	fresh := do(t, server, http.MethodPost, "/api/mark", `{"uid":"42","revision":4}`, nil)
	if fresh.Code != http.StatusOK {
		t.Fatalf("fresh revision: %d %s", fresh.Code, fresh.Body.String())
	}
	if count, err := store.Count(context.Background()); err != nil || count != 1 {
		t.Fatalf("journal rows=%d err=%v, the fresh mark must be stored", count, err)
	}
}

func TestMarkReadStaleUIDValidity(t *testing.T) {
	server, fixture := newServer(t)
	fixture.markManyErr = digest.ErrStaleUIDValidity
	response := do(t, server, http.MethodPost, "/api/mark", `{"uid":"42"}`, nil)
	if response.Code != http.StatusConflict {
		t.Fatalf("stale validity: %d", response.Code)
	}
	if body := response.Body.String(); !strings.Contains(body, `"stale-validity"`) {
		t.Fatalf("body=%s", body)
	}
}

func TestMarkAllRead(t *testing.T) {
	server, fixture := newServer(t)
	fixture.markManyResult = digest.MarkResult{Left: 0, Marked: 3}
	body := `{"uids":["1","2","2","3"],"revision":7,"account_id":"acc-two"}`
	response := do(t, server, http.MethodPost, "/api/mark-all", body, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("mark all: %d %s", response.Code, response.Body.String())
	}
	if fixture.markManyCalls != 1 {
		t.Fatalf("calls=%d", fixture.markManyCalls)
	}
	if len(fixture.markManyUIDs) != 3 {
		t.Fatalf("uids=%v, want deduplicated selection", fixture.markManyUIDs)
	}
	if fixture.markManyRevision != 7 || fixture.markManyAccount != "acc-two" {
		t.Fatalf("revision=%d account=%q", fixture.markManyRevision, fixture.markManyAccount)
	}
	if body := response.Body.String(); !strings.Contains(body, `"marked":3`) {
		t.Fatalf("body=%s", body)
	}

	fixture.markManyErr = fmt.Errorf("unknown: %w", ErrAccountNotFound)
	if response := do(t, server, http.MethodPost, "/api/mark-all", `{"uids":["1"],"account_id":"gone"}`, nil); response.Code != http.StatusNotFound {
		t.Fatalf("unknown account: %d", response.Code)
	}
	fixture.markManyErr = errors.New("boom")
	if response := do(t, server, http.MethodPost, "/api/mark-all", `{"uids":["1"]}`, nil); response.Code != http.StatusInternalServerError {
		t.Fatalf("failed mark all: %d", response.Code)
	}
	fixture.markManyErr = nil
	fixture.runBusy = true
	if response := do(t, server, http.MethodPost, "/api/mark-all", `{"uids":["1"]}`, nil); response.Code != http.StatusConflict {
		t.Fatalf("busy: %d", response.Code)
	}
}

func TestMarkAllRequiresUIDs(t *testing.T) {
	server, _ := newServer(t)
	for _, body := range []string{"", `{}`, `{"uids":[]}`, `{"uids":["  "]}`, `not json`} {
		if response := do(t, server, http.MethodPost, "/api/mark-all", body, nil); response.Code != http.StatusBadRequest {
			t.Fatalf("body %q: %d, want 400", body, response.Code)
		}
	}
}

func TestMarkAllStaleRevision(t *testing.T) {
	server, fixture := newServer(t)
	fixture.markManyErr = digest.ErrStaleRevision
	response := do(t, server, http.MethodPost, "/api/mark-all", `{"uids":["1"],"revision":2}`, nil)
	if response.Code != http.StatusConflict {
		t.Fatalf("stale: %d", response.Code)
	}
	if body := response.Body.String(); !strings.Contains(body, `"stale"`) {
		t.Fatalf("body=%s", body)
	}
}

func TestMarkAllStaleUIDValidity(t *testing.T) {
	server, fixture := newServer(t)
	fixture.markManyErr = digest.ErrStaleUIDValidity
	response := do(t, server, http.MethodPost, "/api/mark-all", `{"uids":["1"],"revision":2}`, nil)
	if response.Code != http.StatusConflict {
		t.Fatalf("stale validity: %d", response.Code)
	}
	if body := response.Body.String(); !strings.Contains(body, `"stale-validity"`) {
		t.Fatalf("body=%s", body)
	}
}

func TestRefreshCooldownAndBusy(t *testing.T) {
	server, fixture := newServer(t)
	if response := do(t, server, http.MethodPost, "/api/refresh", "", nil); response.Code != http.StatusAccepted {
		t.Fatalf("first refresh: %d", response.Code)
	}
	if response := do(t, server, http.MethodPost, "/api/refresh", "", nil); response.Code != http.StatusTooManyRequests {
		t.Fatalf("cooldown: %d", response.Code)
	}

	server2, fixture2 := newServer(t)
	fixture2.runBusy = true
	if response := do(t, server2, http.MethodPost, "/api/refresh", "", nil); response.Code != http.StatusConflict {
		t.Fatalf("busy: %d", response.Code)
	}

	server3, fixture3 := newServer(t)
	fixture3.runErr = ErrBusy
	if response := do(t, server3, http.MethodPost, "/api/refresh", "", nil); response.Code != http.StatusConflict {
		t.Fatalf("run busy: %d", response.Code)
	}

	server4, fixture4 := newServer(t)
	fixture4.runErr = errors.New("boom")
	if response := do(t, server4, http.MethodPost, "/api/refresh", "", nil); response.Code != http.StatusInternalServerError {
		t.Fatalf("run error: %d", response.Code)
	}
	if fixture.runCalls != 1 {
		t.Fatalf("run calls=%d", fixture.runCalls)
	}
}

func TestRefreshCooldownRetryAfter(t *testing.T) {
	server, _ := newServer(t)
	if response := do(t, server, http.MethodPost, "/api/refresh", "", nil); response.Code != http.StatusAccepted {
		t.Fatalf("first refresh: %d", response.Code)
	}
	response := do(t, server, http.MethodPost, "/api/refresh", "", nil)
	if response.Code != http.StatusTooManyRequests {
		t.Fatalf("cooldown: %d", response.Code)
	}
	if got := response.Header().Get("Retry-After"); got != "60" {
		t.Fatalf("Retry-After=%q, want 60", got)
	}
	var payload struct {
		Status     string `json:"status"`
		RetryAfter int    `json:"retry_after"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("cooldown json: %v", err)
	}
	if payload.Status != "cooldown" || payload.RetryAfter != 60 {
		t.Fatalf("cooldown payload=%+v", payload)
	}

	// A cooldown that has almost elapsed still asks for at least one second.
	server.mu.Lock()
	server.lastRefresh = server.deps.Now().Add(-59*time.Second - 500*time.Millisecond)
	server.mu.Unlock()
	response = do(t, server, http.MethodPost, "/api/refresh", "", nil)
	if response.Code != http.StatusTooManyRequests {
		t.Fatalf("almost elapsed cooldown: %d", response.Code)
	}
	if got := response.Header().Get("Retry-After"); got != "1" {
		t.Fatalf("Retry-After=%q, want 1", got)
	}
	if !strings.Contains(response.Body.String(), `"retry_after":1`) {
		t.Fatalf("cooldown body=%s", response.Body.String())
	}
}

func TestRefreshCooldownOnlyAfterSuccess(t *testing.T) {
	server, fixture := newServer(t)
	fixture.runErr = errors.New("boom")
	if response := do(t, server, http.MethodPost, "/api/refresh", "", nil); response.Code != http.StatusInternalServerError {
		t.Fatalf("failed start: %d", response.Code)
	}
	fixture.runErr = nil
	if response := do(t, server, http.MethodPost, "/api/refresh", "", nil); response.Code != http.StatusAccepted {
		t.Fatalf("retry after failure must start: %d", response.Code)
	}
	if response := do(t, server, http.MethodPost, "/api/refresh", "", nil); response.Code != http.StatusTooManyRequests {
		t.Fatalf("cooldown after success: %d", response.Code)
	}
}

func TestForeignHostRejected(t *testing.T) {
	server, _ := newServer(t)
	request := httptest.NewRequest(http.MethodGet, "/api/digest", nil)
	request.Host = "evil.example:47821"
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("foreign host GET: %d", recorder.Code)
	}
}

func TestSecurityHeaders(t *testing.T) {
	server, _ := newServer(t)
	response := do(t, server, http.MethodGet, "/", "", nil)
	if response.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatal("missing X-Frame-Options")
	}
	if !strings.Contains(response.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatal("missing frame-ancestors")
	}
	if response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff")
	}
}

func TestSelfcheck(t *testing.T) {
	server, fixture := newServer(t)
	response := do(t, server, http.MethodPost, "/api/selfcheck", `{"llm":true}`, nil)
	if response.Code != http.StatusOK || !fixture.selfcheckLLM {
		t.Fatalf("selfcheck: %d", response.Code)
	}
	if !strings.Contains(response.Body.String(), "\"ok\":true") {
		t.Fatalf("body=%s", response.Body.String())
	}
	if response := do(t, server, http.MethodPost, "/api/selfcheck", `{`, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("bad json: %d", response.Code)
	}
}

func TestAssetsAndHealth(t *testing.T) {
	server, _ := newServer(t)
	css := do(t, server, http.MethodGet, "/assets/digest.css", "", nil)
	if css.Code != http.StatusOK || !strings.Contains(css.Header().Get("Content-Type"), "text/css") {
		t.Fatalf("css: %d", css.Code)
	}
	icon := do(t, server, http.MethodGet, "/favicon.svg", "", nil)
	if icon.Code != http.StatusOK || !strings.HasPrefix(icon.Body.String(), "<svg") {
		t.Fatalf("favicon: %d", icon.Code)
	}
	health := do(t, server, http.MethodGet, "/health", "", nil)
	if health.Code != http.StatusOK || !strings.Contains(health.Body.String(), "MailLens") {
		t.Fatalf("health: %d", health.Code)
	}
	manifest := do(t, server, http.MethodGet, "/manifest.webmanifest", "", nil)
	if manifest.Code != http.StatusOK ||
		!strings.Contains(manifest.Header().Get("Content-Type"), "manifest") ||
		!strings.Contains(manifest.Body.String(), `"display": "standalone"`) {
		t.Fatalf("manifest: %d %s", manifest.Code, manifest.Body.String())
	}
	worker := do(t, server, http.MethodGet, "/sw.js", "", nil)
	if worker.Code != http.StatusOK ||
		!strings.Contains(worker.Header().Get("Content-Type"), "javascript") ||
		!strings.Contains(worker.Body.String(), "addEventListener('fetch'") {
		t.Fatalf("service worker: %d", worker.Code)
	}
	for _, path := range []string{"/assets/icon-192.png", "/assets/icon-512.png", "/assets/icon-1024.png", "/assets/icon-maskable-512.png"} {
		icon := do(t, server, http.MethodGet, path, "", nil)
		if icon.Code != http.StatusOK || !strings.HasPrefix(icon.Body.String(), "\x89PNG") {
			t.Fatalf("%s: %d", path, icon.Code)
		}
	}
	page := do(t, server, http.MethodGet, "/", "", nil)
	if page.Code != http.StatusOK ||
		!strings.Contains(page.Body.String(), `rel="manifest"`) ||
		!strings.Contains(page.Body.String(), "serviceWorker.register('/sw.js')") {
		t.Fatalf("page does not register the PWA: %d", page.Code)
	}
}

func TestLocalRequest(t *testing.T) {
	cases := []struct {
		host   string
		origin string
		site   string
		want   bool
	}{
		{"127.0.0.1:47821", "", "", true},
		{"127.0.0.1", "", "", true},
		{"localhost:80", "", "", true},
		{"[::1]:47821", "", "", true},
		{"evil.example", "", "", false},
		{"evil.example:47821", "", "", false},
		{"127.0.0.1:47821", "http://evil.example", "", false},
		{"127.0.0.1:47821", "http://127.0.0.1:47821", "", true},
		{"127.0.0.1:47821", "ftp://127.0.0.1", "", false},
		{"127.0.0.1:47821", "null", "same-origin", true},
		{"127.0.0.1:47821", "null", "none", true},
		{"127.0.0.1:47821", "null", "cross-site", false},
		{"127.0.0.1:47821", "null", "", false},
	}
	for _, testCase := range cases {
		request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("{}"))
		request.Host = testCase.host
		if testCase.origin != "" {
			request.Header.Set("Origin", testCase.origin)
		}
		if testCase.site != "" {
			request.Header.Set("Sec-Fetch-Site", testCase.site)
		}
		if got := localRequest(request); got != testCase.want {
			t.Fatalf("host=%q origin=%q site=%q: got %v", testCase.host, testCase.origin, testCase.site, got)
		}
	}
}

func TestDecodeJSONRejectsPlainText(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"uid":"1"}`))
	request.Header.Set("Content-Type", "text/plain")
	recorder := httptest.NewRecorder()
	if _, err := decodeJSON[markPayload](recorder, request); err == nil {
		t.Fatal("expected content type error")
	}
}

func TestDecodeJSONRejectsTooLargeBody(t *testing.T) {
	payload := `{"uid":"` + strings.Repeat("a", 300*1024) + `"}`
	request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	if _, err := decodeJSON[markPayload](recorder, request); err == nil {
		t.Fatal("expected too large error")
	} else {
		writeDecodeError(recorder, err)
		if recorder.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status=%d", recorder.Code)
		}
	}
}

func TestTokenQueryBootstrap(t *testing.T) {
	server, _ := newServer(t)
	server.SetToken("secret-token")
	if err := server.AllowHost("192.168.0.47"); err != nil {
		t.Fatalf("allow host: %v", err)
	}
	request := httptest.NewRequest(http.MethodGet, "/?token=secret-token&account=acc-test", nil)
	request.Host = "192.168.0.47:47821"
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusSeeOther {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if location := recorder.Header().Get("Location"); location != "/?account=acc-test" {
		t.Fatalf("location=%q", location)
	}
	cookie := recorder.Header().Get("Set-Cookie")
	if !strings.Contains(cookie, sessionCookie+"=secret-token") || !strings.Contains(cookie, "HttpOnly") {
		t.Fatalf("cookie=%q", cookie)
	}

	wrong := httptest.NewRequest(http.MethodGet, "/?token=wrong", nil)
	wrong.Host = "192.168.0.47:47821"
	recorder = httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, wrong)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("wrong query token: %d", recorder.Code)
	}
}

func TestTokenLoopbackTrust(t *testing.T) {
	server, _ := newServer(t)
	server.SetToken("secret-token")
	request := httptest.NewRequest(http.MethodGet, "/health", nil)
	request.Host = "127.0.0.1:47821"
	request.RemoteAddr = "127.0.0.1:5555"
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("untrusted loopback: %d", recorder.Code)
	}

	server.SetLoopbackTrust(true)
	recorder = httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("trusted loopback: %d", recorder.Code)
	}
}

func TestLANHostAllowlist(t *testing.T) {
	server, _ := newServer(t)
	if err := server.AllowHost("192.168.0.47"); err != nil {
		t.Fatalf("allow host: %v", err)
	}
	cases := []struct {
		host   string
		origin string
		want   bool
	}{
		{"192.168.0.47:47821", "", true},
		{"192.168.0.47:47821", "http://192.168.0.47:47821", true},
		{"192.168.0.47:47821", "http://evil.example", false},
		{"192.168.1.10:47821", "", false},
		{"127.0.0.1:47821", "", true},
	}
	for _, testCase := range cases {
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.Host = testCase.host
		if testCase.origin != "" {
			request.Header.Set("Origin", testCase.origin)
		}
		if got := server.localRequest(request); got != testCase.want {
			t.Fatalf("host=%q origin=%q: got %v, want %v", testCase.host, testCase.origin, got, testCase.want)
		}
	}
	if err := server.AllowHost("192.168.0.47:not-a-port"); err == nil {
		t.Fatal("invalid host accepted")
	}
}

// TestLANPostPassesHandlerGuard proves a mutating POST from a registered LAN
// host passes both the middleware and the handler-level guard. Regression
// test: handlers used the loopback-only package check and answered 403.
func TestNewPanicsOnMissingDeps(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("New with empty Deps did not panic")
		}
	}()
	_ = New(Deps{})
}

func TestLANPostPassesHandlerGuard(t *testing.T) {
	server, fixture := newServer(t)
	server.SetToken("secret-token")
	if err := server.AllowHost("192.168.0.47"); err != nil {
		t.Fatalf("allow host: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/mark", strings.NewReader(`{"uid":"42"}`))
	request.Host = "192.168.0.47:47821"
	request.RemoteAddr = "192.168.0.47:5555"
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set(tokenHeader, "secret-token")
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("LAN POST mark: status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if fixture.markUID != "42" && (len(fixture.markManyUIDs) != 1 || fixture.markManyUIDs[0] != "42") {
		t.Fatalf("marked uid=%q uids=%v, want 42", fixture.markUID, fixture.markManyUIDs)
	}
}

func TestTokenGuard(t *testing.T) {
	server, _ := newServer(t)
	server.SetToken("secret-token")

	if response := do(t, server, http.MethodGet, "/health", "", nil); response.Code != http.StatusForbidden {
		t.Fatalf("no token: %d", response.Code)
	}
	bootstrap := do(t, server, http.MethodGet, "/health", "", map[string]string{tokenHeader: "secret-token"})
	if bootstrap.Code != http.StatusOK {
		t.Fatalf("header token: %d", bootstrap.Code)
	}
	cookie := bootstrap.Header().Get("Set-Cookie")
	if !strings.Contains(cookie, sessionCookie+"=secret-token") || !strings.Contains(cookie, "HttpOnly") {
		t.Fatalf("cookie=%q", cookie)
	}
	if response := do(t, server, http.MethodGet, "/health", "", map[string]string{
		"Cookie": sessionCookie + "=secret-token",
	}); response.Code != http.StatusOK {
		t.Fatalf("cookie token: %d", response.Code)
	}
	if response := do(t, server, http.MethodGet, "/health", "", map[string]string{
		tokenHeader: "wrong",
	}); response.Code != http.StatusForbidden {
		t.Fatalf("wrong token: %d", response.Code)
	}
}

func TestSettingsShowsMaskedAPIKey(t *testing.T) {
	server, fixture := newServer(t)
	fixture.passwordSet = true
	fixture.apiKeySet = true
	fixture.apiKeyMasked = "sk-1...ghij"

	payload := do(t, server, http.MethodGet, "/api/settings", "", nil)
	if payload.Code != http.StatusOK {
		t.Fatalf("status=%d", payload.Code)
	}
	if !strings.Contains(payload.Body.String(), `"api_key_masked":"sk-1...ghij"`) {
		t.Fatalf("masked key missing: %s", payload.Body.String())
	}
	if strings.Contains(payload.Body.String(), "sk-1234567890") {
		t.Fatal("full key leaked in JSON")
	}
	page := do(t, server, http.MethodGet, "/settings", "", nil)
	if !strings.Contains(page.Body.String(), "sk-1...ghij") {
		t.Fatal("masked key missing on the page")
	}
	saved := do(t, server, http.MethodPost, "/api/settings", `{"api_key":"sk-1234567890abcdefghij"}`, nil)
	if saved.Code != http.StatusOK {
		t.Fatalf("save: %d %s", saved.Code, saved.Body.String())
	}
	if !strings.Contains(saved.Body.String(), `"api_key_masked":"sk-1...ghij"`) {
		t.Fatalf("masked key missing in save response: %s", saved.Body.String())
	}
	if strings.Contains(saved.Body.String(), "sk-1234567890") {
		t.Fatal("save response leaks the full key")
	}
}

func TestServerListenAndServe(t *testing.T) {
	server, _ := newServer(t)
	listener, err := server.Listen(0)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	if server.Port() == 0 {
		t.Fatal("port not stored")
	}
	go func() {
		_ = server.Serve(listener)
	}()
	response, err := (&http.Client{Timeout: 5 * time.Second}).Get("http://" + listener.Addr().String() + "/health")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status=%d", response.StatusCode)
	}
	_ = listener.Close()
}

func TestSettingsSwitchUsesTheSelectedAccount(t *testing.T) {
	server, fixture := newServer(t)
	form := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	response := do(t, server, http.MethodPost, "/settings", "account=acc-test", form)
	if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/settings" {
		t.Fatalf("switch: status=%d location=%q", response.Code, response.Header().Get("Location"))
	}
	if fixture.accountCalls != 1 {
		t.Fatalf("account calls = %d, want 1", fixture.accountCalls)
	}
	fixture.accountErr = errors.New("account problem")
	if failed := do(t, server, http.MethodPost, "/settings", "account=acc-test", form); failed.Code != http.StatusBadRequest {
		t.Fatalf("failed switch: status=%d", failed.Code)
	}
	if empty := do(t, server, http.MethodPost, "/settings", "", form); empty.Code != http.StatusBadRequest {
		t.Fatalf("empty switch: status=%d", empty.Code)
	}
}

func TestAccountSelectRejectsPlainText(t *testing.T) {
	server, fixture := newServer(t)
	response := do(t, server, http.MethodPost, "/api/account/select", `{"id":"acc-test"}`,
		map[string]string{"Content-Type": "text/plain"})
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status=%d, want 400", response.Code)
	}
	if fixture.accountCalls != 0 {
		t.Fatalf("plain-text request reached the callback")
	}
}

func TestAccountEndpointsRejectBadRequests(t *testing.T) {
	server, fixture := newServer(t)
	fixture.accountErr = errors.New("account problem")
	cases := []struct {
		path string
		body string
		code int
	}{
		{"/api/account/select", `{`, http.StatusBadRequest},
		{"/api/account/select", `{"id":"acc-test"}`, http.StatusBadRequest},
		{"/api/account/add", `{"email":"user@example.com"}`, http.StatusBadRequest},
		{"/api/account/remove", `{"id":"acc-test"}`, http.StatusBadRequest},
	}
	for _, test := range cases {
		response := do(t, server, http.MethodPost, test.path, test.body, nil)
		if response.Code != test.code {
			t.Errorf("%s %s: %d, want %d", test.path, test.body, response.Code, test.code)
		}
	}
	if fixture.accountCalls == 0 {
		t.Fatal("account callbacks were not called")
	}
}
