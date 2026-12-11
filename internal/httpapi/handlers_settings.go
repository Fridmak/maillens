package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/llmprovider"
	"github.com/Fridmak/maillens/internal/notify"
)

// settingsLLM is the nested model section of the settings API.
type settingsLLM struct {
	BaseURL   string `json:"base_url"`
	Model     string `json:"model"`
	MaxTokens int    `json:"max_tokens"`
}

// settingsAccount is one mailbox in the settings response.
type settingsAccount struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	IMAPHost    string `json:"imap_host"`
	PasswordSet bool   `json:"password_set"`
	PrivateMode bool   `json:"private_mode"`
	Active      bool   `json:"active"`
}

// settingsProvider is one provider profile without secrets.
type settingsProvider struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	BaseURL            string `json:"base_url"`
	Model              string `json:"model"`
	MaxTokens          int    `json:"max_tokens"`
	Keyless            bool   `json:"keyless"`
	BatchSize          int    `json:"batch_size"`
	MinIntervalSeconds int    `json:"min_interval_seconds"`
	KeySet             bool   `json:"key_set"`
	KeyMasked          string `json:"key_masked"`
}

// settingsPreset is one add-provider template shown by the settings page.
type settingsPreset struct {
	ID                 string   `json:"id"`
	Name               string   `json:"name"`
	BaseURL            string   `json:"base_url"`
	Model              string   `json:"model"`
	Models             []string `json:"models"`
	MaxTokens          int      `json:"max_tokens"`
	Keyless            bool     `json:"keyless"`
	BatchSize          int      `json:"batch_size"`
	MinIntervalSeconds int      `json:"min_interval_seconds"`
	Public             bool     `json:"public"`
	Note               string   `json:"note"`
}

// settingsResponse is the JSON view of the editable settings.
//
// It has no fields for PasswordFile, APIKeyFile, APIKeyEnv or any secret
// value: the client only learns whether a secret is available.
type settingsResponse struct {
	Accounts           []settingsAccount  `json:"accounts"`
	ActiveAccount      string             `json:"active_account"`
	Email              string             `json:"email"`
	IMAPHost           string             `json:"imap_host"`
	DaysBack           int                `json:"days_back"`
	CutoffDate         string             `json:"cutoff_date"`
	MaxEmails          int                `json:"max_emails"`
	BodyChars          int                `json:"body_chars"`
	MinIntervalMinutes int                `json:"min_interval_minutes"`
	DailyEmailLimit    int                `json:"daily_email_limit"`
	DailyTokenLimit    int                `json:"daily_token_limit"`
	PrivateMode        bool               `json:"private_mode"`
	LLM                settingsLLM        `json:"llm"`
	Providers          []settingsProvider `json:"providers"`
	ActiveProvider     string             `json:"active_provider"`
	Presets            []settingsPreset   `json:"presets"`
	Quota              QuotaStatus        `json:"quota"`
	PrivacyWarning     bool               `json:"privacy_warning"`
	PrivacyEmails      []string           `json:"privacy_emails,omitempty"`
	PrivacyActive      bool               `json:"privacy_active"`
	PasswordSet        bool               `json:"password_set"`
	APIKeySet          bool               `json:"api_key_set"`
	Keyless            bool               `json:"keyless"`
	APIKeyMasked       string             `json:"api_key_masked"`
	SecretProblem      string             `json:"secret_problem,omitempty"`
	NotifyImportance   string             `json:"notify_importance"`
}

// settingsLLMPayload is the partial model section of a save request.
type settingsLLMPayload struct {
	BaseURL   *string `json:"base_url"`
	Model     *string `json:"model"`
	MaxTokens *int    `json:"max_tokens"`
}

// settingsPayload is the partial update sent by the settings page.
//
// Missing fields keep their current values. An empty or omitted Password or
// APIKey keeps the existing secret file.
type settingsPayload struct {
	Email              *string             `json:"email"`
	IMAPHost           *string             `json:"imap_host"`
	DaysBack           *int                `json:"days_back"`
	CutoffDate         *string             `json:"cutoff_date"`
	MaxEmails          *int                `json:"max_emails"`
	BodyChars          *int                `json:"body_chars"`
	MinIntervalMinutes *int                `json:"min_interval_minutes"`
	DailyEmailLimit    *int                `json:"daily_email_limit"`
	DailyTokenLimit    *int                `json:"daily_token_limit"`
	PrivateMode        *bool               `json:"private_mode"`
	LLM                *settingsLLMPayload `json:"llm"`
	Password           *string             `json:"password"`
	APIKey             *string             `json:"api_key"`
	NotifyImportance   *string             `json:"notify_importance"`
}

// touchesDigest reports whether the payload changes something a digest run
// reads. A notification threshold alone does not need an IMAP pass, so saving
// that section must not start a run.
func (p settingsPayload) touchesDigest() bool {
	return p.Email != nil || p.IMAPHost != nil || p.Password != nil ||
		p.DaysBack != nil || p.CutoffDate != nil || p.MaxEmails != nil ||
		p.BodyChars != nil || p.MinIntervalMinutes != nil ||
		p.DailyEmailLimit != nil || p.DailyTokenLimit != nil ||
		p.PrivateMode != nil || p.LLM != nil || p.APIKey != nil
}

// secretStatus returns the configured secret flags, treating a missing
// callback as "not set" so a partial test server still renders.
func (s *Server) secretStatus() (passwordSet, apiKeySet bool) {
	if s.deps.SecretStatus == nil {
		return false, false
	}
	return s.deps.SecretStatus()
}

// secretProblem returns the user-facing decrypt failure, if any.
//
// A missing callback is treated as no problem so a partial test server still
// renders. The string never contains a secret value.
func (s *Server) secretProblem() string {
	if s.deps.SecretProblem == nil {
		return ""
	}
	return s.deps.SecretProblem()
}

// maskedAPIKey returns the display-safe key, treating a missing callback as
// "not available" so a partial test server still renders.
func (s *Server) maskedAPIKey() string {
	if s.deps.MaskedAPIKey == nil {
		return ""
	}
	return s.deps.MaskedAPIKey()
}

// handleGetSettings returns the editable fields and the secret flags.
//
// The response never carries a secret value or the path of a secret file.
func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.deps.LoadConfig()
	if err != nil {
		writeJSON(w, map[string]string{"status": "config is not available"}, http.StatusInternalServerError)
		return
	}
	passwordSet, apiKeySet := s.secretStatus()
	cfg = cfg.Normalized()
	active, _ := cfg.Active()
	accounts := make([]settingsAccount, 0, len(cfg.Accounts))
	for _, account := range cfg.Accounts {
		set := false
		if s.deps.SecretStatusFor != nil {
			set, _ = s.deps.SecretStatusFor(account.ID)
		}
		accounts = append(accounts, settingsAccount{
			ID:          account.ID,
			Email:       account.Email,
			IMAPHost:    account.IMAPHost,
			PasswordSet: set,
			PrivateMode: account.PrivateMode,
			Active:      account.ID == cfg.ActiveAccount,
		})
	}
	provider, providerErr := llmprovider.Resolve(cfg.LLM.Active, cfg.LLM.Providers)
	llmView := settingsLLM{}
	keyless := false
	if providerErr == nil {
		llmView = settingsLLM{
			BaseURL:   provider.BaseURL,
			Model:     provider.Model,
			MaxTokens: provider.MaxTokens,
		}
		keyless = provider.Keyless
	}
	providers := make([]settingsProvider, 0, len(cfg.LLM.Providers))
	for _, profile := range cfg.LLM.Providers {
		keySet, masked := false, ""
		if s.deps.ProviderKey != nil {
			keySet, masked = s.deps.ProviderKey(profile.ID)
		}
		providers = append(providers, settingsProvider{
			ID:                 profile.ID,
			Name:               profile.Name,
			BaseURL:            profile.BaseURL,
			Model:              profile.Model,
			MaxTokens:          profile.MaxTokens,
			Keyless:            profile.Keyless,
			BatchSize:          profile.BatchSize,
			MinIntervalSeconds: profile.MinIntervalSeconds,
			KeySet:             keySet,
			KeyMasked:          masked,
		})
	}
	presetList := llmprovider.Presets()
	presets := make([]settingsPreset, 0, len(presetList))
	for _, preset := range presetList {
		presets = append(presets, settingsPreset{
			ID:                 preset.ID,
			Name:               preset.Name,
			BaseURL:            preset.BaseURL,
			Model:              preset.Model,
			Models:             preset.Models,
			MaxTokens:          preset.MaxTokens,
			Keyless:            preset.Keyless,
			BatchSize:          preset.BatchSize,
			MinIntervalSeconds: preset.MinIntervalSeconds,
			Public:             preset.Public,
			Note:               preset.Note,
		})
	}
	quota := QuotaStatus{}
	if s.deps.Quota != nil {
		quota = s.deps.Quota()
	}
	privacyEmails := privacyOffenders(cfg)
	privacyWarning := len(privacyEmails) > 0
	writeJSON(w, settingsResponse{
		Accounts:           accounts,
		ActiveAccount:      cfg.ActiveAccount,
		Email:              active.Email,
		IMAPHost:           active.IMAPHost,
		DaysBack:           cfg.DaysBack,
		CutoffDate:         cfg.CutoffDate,
		MaxEmails:          cfg.MaxEmails,
		BodyChars:          cfg.BodyChars,
		MinIntervalMinutes: cfg.MinIntervalMinutes,
		DailyEmailLimit:    cfg.DailyEmailLimit,
		DailyTokenLimit:    cfg.DailyTokenLimit,
		PrivateMode:        active.PrivateMode,
		LLM:                llmView,
		Providers:          providers,
		ActiveProvider:     cfg.LLM.Active,
		Presets:            presets,
		Quota:              quota,
		PrivacyWarning:     privacyWarning,
		PrivacyEmails:      privacyEmails,
		PrivacyActive:      containsString(privacyEmails, active.Email),
		PasswordSet:        passwordSet,
		APIKeySet:          apiKeySet,
		Keyless:            keyless,
		APIKeyMasked:       s.maskedAPIKey(),
		SecretProblem:      s.secretProblem(),
		NotifyImportance:   string(cfg.NotifyImportance.Normalize()),
	}, http.StatusOK)
}

// handleSaveSettings applies the connection form to the latest config and
// stores the optional secrets through SaveSettings.
//
// The callback receives the configuration under the mutation lock, so a change
// made by another request while this form was in flight is preserved. The
// config is validated before anything is written, so a rejected form leaves
// the old configuration and the old credentials intact. The request body is
// never logged.
func (s *Server) handleSaveSettings(w http.ResponseWriter, r *http.Request) {
	if !s.localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	payload, err := decodeJSON[settingsPayload](w, r)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	if s.deps.SaveSettings == nil {
		writeJSON(w, map[string]string{"status": "error", "detail": "Сохранение не настроено."}, http.StatusInternalServerError)
		return
	}
	password, apiKey := "", ""
	if payload.Password != nil {
		password = *payload.Password
	}
	if payload.APIKey != nil {
		apiKey = *payload.APIKey
	}
	if payload.NotifyImportance != nil {
		level := notify.Level(strings.ToLower(strings.TrimSpace(*payload.NotifyImportance)))
		if !level.Valid() {
			writeJSON(w, map[string]string{"status": "error",
				"detail": "notify_importance: допустимо off, high, medium или low."}, http.StatusBadRequest)
			return
		}
	}
	force := false
	err = s.deps.SaveSettings(func(cfg *config.Config) error {
		previousCutoff := strings.TrimSpace(cfg.CutoffDate)
		previousDays := cfg.DaysBack
		applySettings(cfg, payload)
		// A changed date window must rebuild the digest immediately;
		// otherwise the page keeps the previous cutoff until the interval
		// expires. A run may already be active, so a refused start must not
		// fail the save.
		force = strings.TrimSpace(cfg.CutoffDate) != previousCutoff || cfg.DaysBack != previousDays
		return nil
	}, password, apiKey)
	if err != nil {
		if s.deps.Logger != nil {
			s.deps.Logger("settings save failed: " + err.Error())
		}
		status := http.StatusInternalServerError
		detail := "Не удалось сохранить настройки: " + err.Error()
		if errors.Is(err, ErrInvalidInput) {
			status = http.StatusBadRequest
			detail = err.Error()
		}
		writeJSON(w, map[string]string{"status": "error", "detail": detail}, status)
		return
	}
	cfg, err := s.deps.LoadConfig()
	if err != nil {
		writeJSON(w, map[string]string{"status": "config is not available"}, http.StatusInternalServerError)
		return
	}
	if s.deps.RunAsync != nil && payload.touchesDigest() {
		_ = s.deps.RunAsync(force)
	}
	passwordSet, apiKeySet := s.secretStatus()
	provider, providerErr := llmprovider.Resolve(cfg.LLM.Active, cfg.LLM.Providers)
	keyless := providerErr == nil && provider.Keyless
	privacyEmails := privacyOffenders(cfg)
	activeEmail := ""
	if active, ok := cfg.Active(); ok {
		activeEmail = active.Email
	}
	writeJSON(w, map[string]any{
		"status":          "ok",
		"password_set":    passwordSet,
		"api_key_set":     apiKeySet,
		"keyless":         keyless,
		"privacy_warning": len(privacyEmails) > 0,
		"privacy_emails":  privacyEmails,
		"privacy_active":  containsString(privacyEmails, activeEmail),
		"api_key_masked":  s.maskedAPIKey(),
		"secret_problem":  s.secretProblem(),
	}, http.StatusOK)
}

// privacyOffenders lists the mailboxes whose bodies still reach a public
// provider. The ordering follows the config so the message reads the same on
// every request.
func privacyOffenders(cfg config.Config) []string {
	provider, err := llmprovider.Resolve(cfg.LLM.Active, cfg.LLM.Providers)
	if err != nil || !provider.Public {
		return nil
	}
	emails := make([]string, 0, len(cfg.Accounts))
	for _, account := range cfg.Accounts {
		if !account.PrivateMode {
			emails = append(emails, account.Email)
		}
	}
	return emails
}

// containsString reports whether values contains target.
func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// applySettings copies the present payload fields onto cfg.
//
// A nil pointer keeps the current value; this keeps clients that send a
// subset of the form working. Trimming happens here so validation sees the
// same values that are stored.
func applySettings(cfg *config.Config, payload settingsPayload) {
	normalized := cfg.Normalized()
	active, hasActive := normalized.Active()
	if payload.Email != nil {
		active.Email = strings.TrimSpace(*payload.Email)
		if !hasActive {
			active.ID = config.AccountID(active.Email)
			active.IMAPHost = config.DefaultIMAPHost
			active.Enabled = true
			normalized.ActiveAccount = active.ID
			normalized.Accounts = append(normalized.Accounts, active)
			hasActive = true
		}
	}
	if payload.IMAPHost != nil {
		active.IMAPHost = strings.TrimSpace(*payload.IMAPHost)
	}
	if hasActive {
		for i := range normalized.Accounts {
			if normalized.Accounts[i].ID == active.ID {
				normalized.Accounts[i] = active
			}
		}
	}
	if payload.DaysBack != nil {
		normalized.DaysBack = *payload.DaysBack
	}
	if payload.CutoffDate != nil {
		normalized.CutoffDate = strings.TrimSpace(*payload.CutoffDate)
	}
	if payload.MaxEmails != nil {
		normalized.MaxEmails = *payload.MaxEmails
	}
	if payload.BodyChars != nil {
		normalized.BodyChars = *payload.BodyChars
	}
	if payload.MinIntervalMinutes != nil {
		normalized.MinIntervalMinutes = *payload.MinIntervalMinutes
	}
	if payload.DailyEmailLimit != nil {
		normalized.DailyEmailLimit = *payload.DailyEmailLimit
	}
	if payload.DailyTokenLimit != nil {
		normalized.DailyTokenLimit = *payload.DailyTokenLimit
	}
	if payload.NotifyImportance != nil {
		normalized.NotifyImportance = notify.ParseLevel(*payload.NotifyImportance)
	}
	if payload.PrivateMode != nil && hasActive {
		active.PrivateMode = *payload.PrivateMode
		for i := range normalized.Accounts {
			if normalized.Accounts[i].ID == active.ID {
				normalized.Accounts[i] = active
			}
		}
	}
	if payload.LLM != nil {
		index := -1
		for i, profile := range normalized.LLM.Providers {
			if profile.ID == normalized.LLM.Active {
				index = i
				break
			}
		}
		if index >= 0 {
			profile := normalized.LLM.Providers[index]
			if payload.LLM.BaseURL != nil {
				profile.BaseURL = strings.TrimSpace(*payload.LLM.BaseURL)
			}
			if payload.LLM.Model != nil {
				profile.Model = strings.TrimSpace(*payload.LLM.Model)
			}
			if payload.LLM.MaxTokens != nil {
				profile.MaxTokens = *payload.LLM.MaxTokens
			}
			normalized.LLM.Providers[index] = llmprovider.ApplyDefaults(profile)
		}
	}
	*cfg = normalized
}
