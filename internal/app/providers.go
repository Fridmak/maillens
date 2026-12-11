package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/digest"
	"github.com/Fridmak/maillens/internal/httpapi"
	"github.com/Fridmak/maillens/internal/keystore"
	"github.com/Fridmak/maillens/internal/llm"
	"github.com/Fridmak/maillens/internal/llmprovider"
	"github.com/Fridmak/maillens/internal/llmquota"
	"github.com/Fridmak/maillens/internal/secrets"
)

type llmAdapter struct {
	client        *llm.Client
	onRateLimited func()
}

// Complete sends one prompt and keeps the usage of failed attempts.
//
// The client reports the tokens and cost of every attempt that reached the
// provider, even when the answer is unusable. The run must count them, so the
// daily token limit and the usage log are not understated; the format of both
// stays unchanged.
func (a llmAdapter) Complete(ctx context.Context, promptText string) (digest.Completion, error) {
	result, err := a.client.Complete(ctx, promptText)
	completion := digest.Completion{Content: result.Content, Tokens: result.Usage.TotalTokens, Cost: result.Cost}
	if err != nil {
		if a.onRateLimited != nil && errors.Is(err, llm.ErrRateLimited) {
			a.onRateLimited()
		}
		return completion, err
	}
	return completion, nil
}

// modelFor builds a model client from the current configuration. Changing the
// provider on the settings page takes effect on the next run without a restart.
func (a *App) modelFor(cfg config.Config) digest.Model {
	if a.customModel != nil {
		return a.customModel
	}
	provider, err := a.resolvedProvider(cfg)
	if err != nil {
		a.Log(fmt.Sprintf("model: resolve provider: %v", err))
		return nil
	}
	return a.modelForProvider(provider)
}

// resolvedProvider returns the effective settings of the active provider.
func (a *App) resolvedProvider(cfg config.Config) (llmprovider.Resolved, error) {
	cfg = cfg.Normalized()
	return llmprovider.Resolve(cfg.LLM.Active, cfg.LLM.Providers)
}

// modelForProvider builds a model client for one resolved provider.
//
// A non-keyless provider without a key yields nil, so the digest falls back to
// the local classifier. The client counts and caps requests through the quota
// hook and reports provider rate limits so the run stops calling the model.
func (a *App) modelForProvider(provider llmprovider.Resolved) digest.Model {
	key, err := secrets.APIKeyFor(a.keys, provider)
	if err != nil && !errors.Is(err, secrets.ErrEmpty) && !provider.Keyless {
		// An empty key is a normal unconfigured state; anything else (for
		// example a decrypt failure) must be visible instead of silently
		// degrading every run to the local classifier.
		a.Log(fmt.Sprintf("model: api key for %s: %v", provider.Name, err))
	}
	if (err != nil || strings.TrimSpace(key) == "") && !provider.Keyless {
		return nil
	}
	client := llm.New(llm.Options{
		BaseURL:           provider.BaseURL,
		APIKey:            key,
		Model:             provider.Model,
		MaxTokens:         provider.MaxTokens,
		MaxTokensCap:      provider.MaxTokens,
		Timeout:           180 * time.Second,
		Keyless:           provider.Keyless,
		MinInterval:       provider.MinInterval,
		ModelsUnsupported: !provider.ModelListSupported,
		BeforeRequest:     a.providerGuard(provider),
	})
	return llmAdapter{client: client, onRateLimited: a.rateLimitHandler(provider)}
}

// quotaSafetyPercent is the share of the vendor daily cap the app allows
// itself to use. The reserve covers manual connection checks and retries.
const quotaSafetyPercent = 95

// rateLimitPause is the short pause after a provider 429/402 answer.
//
// It replaces the previous "burn the whole day" behavior: a rate limit is
// usually temporary, and the local request counter remains the daily ceiling.
const rateLimitPause = 60 * time.Second

// providerGuard returns the request hook that counts and caps calls to a
// public provider. It returns nil when the provider has no local cap.
func (a *App) providerGuard(provider llmprovider.Resolved) func(context.Context) error {
	if a.quota == nil || provider.DailyRequestLimit <= 0 {
		return nil
	}
	limit := a.quotaLimit(provider)
	return func(context.Context) error {
		if a.quota.Blocked() {
			// A recent 429/402 asked for a pause: refuse without an HTTP
			// request and without spending a daily slot.
			return llm.ErrRateLimited
		}
		state, allowed := a.quota.Take(limit)
		if !allowed {
			a.warnFreeLimit(state, limit, "Достигнут дневной лимит бесплатного поставщика.")
			return llm.ErrQuotaExceeded
		}
		if state.Requests >= limit {
			a.warnFreeLimit(state, limit, "Достигнут дневной лимит бесплатного поставщика.")
		}
		return nil
	}
}

// rateLimitHandler starts a short pause after a provider 429/402 answer.
//
// The pause end is stored in llm-quota.json, so it survives a restart and is
// honoured by the next batch. The warning is still sent at most once per day;
// the daily counter is not changed.
func (a *App) rateLimitHandler(provider llmprovider.Resolved) func() {
	if a.quota == nil || provider.DailyRequestLimit <= 0 {
		return nil
	}
	return func() {
		if a.quota.Blocked() {
			// The local guard already refused without a provider answer.
			return
		}
		a.quota.Block(rateLimitPause)
		a.warnRateLimit(a.quota.BlockedUntilTime())
	}
}

// warnRateLimit reports a temporary provider pause once per local day.
func (a *App) warnRateLimit(until time.Time) {
	if a.quota == nil || !a.quota.ClaimNotification() {
		return
	}
	message := "Поставщик временно ограничил запросы. Текущий пакет разобран локально"
	if !until.IsZero() {
		message += ", следующая попытка после " + until.In(a.location).Format("15:04")
	}
	message += "."
	_ = a.notifier.Notify("MailLens: лимит бесплатной модели", message, a.DigestURL())
	a.Log("free provider quota: " + message)
}

// warnFreeLimit sends at most one notification per local day.
func (a *App) warnFreeLimit(state llmquota.State, limit int, reason string) {
	if a.quota == nil || !a.quota.ClaimNotification() {
		return
	}
	message := fmt.Sprintf("%s Сегодня %d из %d запросов. Письма разбирает локальный классификатор до следующего дня.",
		reason, state.Requests, limit)
	_ = a.notifier.Notify("MailLens: лимит бесплатной модели", message, a.DigestURL())
	a.Log("free provider quota: " + message)
}

// quotaLimit returns the safe request cap derived from the vendor limit.
func (a *App) quotaLimit(provider llmprovider.Resolved) int {
	limit := provider.DailyRequestLimit * quotaSafetyPercent / 100
	if limit < 1 {
		return 1
	}
	return limit
}

// QuotaStatus reports the local free-provider usage for the settings page.
func (a *App) QuotaStatus() httpapi.QuotaStatus {
	provider, err := a.resolvedProvider(a.configSnapshot())
	if err != nil || a.quota == nil || provider.DailyRequestLimit <= 0 {
		return httpapi.QuotaStatus{}
	}
	state := a.quota.Snapshot()
	limit := a.quotaLimit(provider)
	status := httpapi.QuotaStatus{
		Date:      state.Date,
		Requests:  state.Requests,
		Limit:     limit,
		Notified:  state.Notified,
		Exhausted: state.Requests >= limit,
	}
	if a.quota.Blocked() {
		until := a.quota.BlockedUntilTime()
		status.Blocked = true
		status.BlockedUntil = until.UTC().Format(time.RFC3339)
	}
	return status
}

// PrivateDefault reports whether a new mailbox should start in private mode.
//
// A public provider sends the prompt to a third-party service: the free preset
// or a keyless profile outside loopback. A local keyless server (Ollama) does
// not trigger private mode. Existing accounts keep their stored setting.
func (a *App) PrivateDefault() bool {
	provider, err := a.resolvedProvider(a.configSnapshot())
	if err != nil {
		return false
	}
	return provider.Public
}

// Providers returns the stored provider profiles and the active identifier.
func (a *App) Providers() (string, []llmprovider.Profile) {
	cfg := a.configSnapshot().Normalized()
	return cfg.LLM.Active, append([]llmprovider.Profile(nil), cfg.LLM.Providers...)
}

// AddProvider stores a new profile and makes it active.
//
// The candidate configuration is validated before config.json or the key is
// written, so a rejected profile leaves the old state untouched. The mutation
// holds cfgMut from the snapshot to the write, so it cannot overwrite a
// concurrent account or settings change. A key failure restores the previous
// config instead of leaving a profile that points at a value the keystore
// never stored.
func (a *App) AddProvider(profile llmprovider.Profile, apiKey string) (llmprovider.Profile, error) {
	profile = llmprovider.ApplyDefaults(profile)
	err := a.applyConfig(func(cfg *config.Config) error {
		if len(cfg.LLM.Providers) >= llmprovider.MaxLLMProviders {
			return invalidInput(fmt.Errorf("app: не больше %d поставщиков", llmprovider.MaxLLMProviders))
		}
		baseID := profile.ID
		if baseID == "" || baseID == llmprovider.CustomPresetID {
			baseID = llmprovider.SlugID(profile.Name)
		}
		profile.ID = llmprovider.UniqueID(baseID, profile.Name, cfg.LLM.Providers)
		if strings.TrimSpace(apiKey) != "" {
			profile.APIKeyEnv = ""
			profile.APIKeyFile = ""
		}
		cfg.LLM.Providers = append(append([]llmprovider.Profile(nil), cfg.LLM.Providers...), profile)
		cfg.LLM.Active = profile.ID
		return nil
	}, func(cfg config.Config) error {
		if value := strings.TrimSpace(apiKey); value != "" {
			if err := a.saveProviderKey(profile.ID, value); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return llmprovider.Profile{}, err
	}
	return profile, nil
}

// restoreConfig writes a previous config snapshot back to disk and logs a
// failed rollback.
//
// It must be called while cfgMut is held, so no other mutation can interleave
// between the failed save and the restore. The in-memory snapshot is not
// changed: callers update it only after every write succeeded.
func (a *App) restoreConfig(previous config.Config) {
	if err := config.Save(a.cfgPath, previous); err != nil {
		a.Log("config rollback: " + err.Error())
	}
}

// UpdateProvider changes one existing profile.
//
// The identifier cannot change; an empty apiKey keeps the stored key, and the
// legacy key references survive unless a new key is written. The config is
// persisted before the key; a key failure restores both the file and the old
// key value. The change is applied to a fresh snapshot under cfgMut.
func (a *App) UpdateProvider(profile llmprovider.Profile, apiKey string) error {
	var updated llmprovider.Profile
	err := a.applyConfig(func(cfg *config.Config) error {
		index := -1
		for i, existing := range cfg.LLM.Providers {
			if existing.ID == profile.ID {
				index = i
				break
			}
		}
		if index < 0 {
			return invalidInput(fmt.Errorf("app: поставщик %q не настроен", profile.ID))
		}
		existing := cfg.LLM.Providers[index]
		updated = profile
		updated.ID = existing.ID
		updated.APIKeyEnv = existing.APIKeyEnv
		updated.APIKeyFile = existing.APIKeyFile
		if strings.TrimSpace(updated.Name) == "" {
			updated.Name = existing.Name
		}
		updated = llmprovider.ApplyDefaults(updated)
		if strings.TrimSpace(apiKey) != "" {
			updated.APIKeyEnv = ""
			updated.APIKeyFile = ""
		}
		cfg.LLM.Providers[index] = updated
		return nil
	}, func(cfg config.Config) error {
		value := strings.TrimSpace(apiKey)
		if value == "" {
			return nil
		}
		var oldKey string
		var oldErr error
		if a.keys != nil {
			oldKey, oldErr = a.keys.Get(updated.ID)
		}
		if err := a.saveProviderKey(updated.ID, value); err != nil {
			if a.keys != nil {
				if oldErr == nil {
					_ = a.keys.Set(updated.ID, oldKey)
				} else {
					_ = a.keys.Delete(updated.ID)
				}
			}
			return err
		}
		return nil
	})
	return err
}

// RemoveProvider deletes one profile and its stored key, keeping the last one.
//
// The config is written before the key is deleted, so a failed config save
// never drops a key that is still referenced by the file. The profile list is
// read from a fresh snapshot under cfgMut.
func (a *App) RemoveProvider(id string) error {
	return a.applyConfig(func(cfg *config.Config) error {
		if len(cfg.LLM.Providers) <= 1 {
			return invalidInput(errors.New("app: нельзя удалить единственного поставщика"))
		}
		index := -1
		for i, existing := range cfg.LLM.Providers {
			if existing.ID == id {
				index = i
				break
			}
		}
		if index < 0 {
			return invalidInput(fmt.Errorf("app: поставщик %q не настроен", id))
		}
		providers := make([]llmprovider.Profile, 0, len(cfg.LLM.Providers)-1)
		providers = append(providers, cfg.LLM.Providers[:index]...)
		providers = append(providers, cfg.LLM.Providers[index+1:]...)
		cfg.LLM.Providers = providers
		if cfg.LLM.Active == id {
			cfg.LLM.Active = providers[0].ID
		}
		return nil
	}, func(cfg config.Config) error {
		if a.keys != nil {
			if err := a.keys.Delete(id); err != nil {
				a.Log("key store: " + err.Error())
			}
		}
		return nil
	})
}

// SetActiveProvider selects the provider used for requests.
func (a *App) SetActiveProvider(id string) error {
	return a.applyConfig(func(cfg *config.Config) error {
		found := false
		for _, profile := range cfg.LLM.Providers {
			if profile.ID == id {
				found = true
				break
			}
		}
		if !found {
			return invalidInput(fmt.Errorf("app: поставщик %q не настроен", id))
		}
		if cfg.LLM.Active == id {
			return nil
		}
		cfg.LLM.Active = id
		return nil
	}, nil)
}

// TestProvider sends one completion through one stored provider.
//
// It is the "Проверить подключение" action: the answer and the elapsed time
// are returned, never the key. The provider's pause is skipped because the
// user triggered the call explicitly, but the request still counts towards
// the local free-provider quota.
func (a *App) TestProvider(ctx context.Context, id string) (httpapi.ProviderTest, error) {
	cfg := a.configSnapshot()
	var provider llmprovider.Resolved
	var err error
	if strings.TrimSpace(id) == "" {
		provider, err = a.resolvedProvider(cfg)
	} else {
		normalized := cfg.Normalized()
		provider, err = llmprovider.Resolve(id, normalized.LLM.Providers)
	}
	if err != nil {
		return httpapi.ProviderTest{}, err
	}
	key, keyErr := secrets.APIKeyFor(a.keys, provider)
	if (keyErr != nil || strings.TrimSpace(key) == "") && !provider.Keyless {
		return httpapi.ProviderTest{}, errors.New("ключ API не задан")
	}
	client := llm.New(llm.Options{
		BaseURL:       provider.BaseURL,
		APIKey:        key,
		Model:         provider.Model,
		MaxTokens:     provider.MaxTokens,
		MaxTokensCap:  provider.MaxTokens,
		Timeout:       60 * time.Second,
		Keyless:       provider.Keyless,
		BeforeRequest: a.providerGuard(provider),
	})
	started := a.now()
	result, callErr := client.Complete(ctx, "Ответь одним словом: работает")
	elapsed := a.now().Sub(started).Milliseconds()
	if callErr != nil {
		if errors.Is(callErr, llm.ErrRateLimited) {
			if handler := a.rateLimitHandler(provider); handler != nil {
				handler()
			}
		}
		return httpapi.ProviderTest{}, callErr
	}
	return httpapi.ProviderTest{
		Provider:  provider.Name,
		Model:     provider.Model,
		Reply:     strings.TrimSpace(result.Content),
		ElapsedMS: elapsed,
	}, nil
}

// SecretStatus reports whether the Gmail password and the active provider key
// are available. It never returns the values.
//
// The key flag is true when a value exists in the SQLite keystore, an
// environment variable or the legacy file, even for a keyless profile; the
// settings page uses the provider's keyless flag to show "не требуется".
func (a *App) SecretStatus() (passwordSet, apiKeySet bool) {
	cfg := a.configSnapshot()
	password, passwordErr := "", secrets.ErrEmpty
	if account, ok := cfg.Active(); ok {
		password, passwordErr = a.mailboxPassword(account)
	}
	provider, providerErr := a.resolvedProvider(cfg)
	if providerErr != nil {
		return passwordErr == nil && password != "", false
	}
	key, keyErr := secrets.APIKeyFor(a.keys, provider)
	return passwordErr == nil && password != "", keyErr == nil && key != ""
}

// SecretProblem returns a user-facing reason when a stored secret cannot be
// decrypted, and an empty string otherwise.
//
// The message never contains a value, a path or a ciphertext. It is rendered
// on the settings page and returned by GET /api/settings so a lost key has a
// visible recovery action instead of a silent "not set".
func (a *App) SecretProblem() string {
	cfg := a.configSnapshot()
	if account, ok := cfg.Active(); ok {
		if _, err := a.mailboxPassword(account); err != nil && errors.Is(err, keystore.ErrDecrypt) {
			return "Пароль почты: " + decryptFailureMessage + "."
		}
	}
	provider, err := a.resolvedProvider(cfg)
	if err != nil {
		return ""
	}
	if _, keyErr := secrets.APIKeyFor(a.keys, provider); keyErr != nil && errors.Is(keyErr, keystore.ErrDecrypt) {
		return "Ключ модели: " + decryptFailureMessage + "."
	}
	return ""
}

// MaskedAPIKey returns the active provider key with its middle hidden.
//
// The settings page shows this value so the user can recognize the active key
// without exposing it. A missing key returns an empty string; the full value
// never leaves the process.
func (a *App) MaskedAPIKey() string {
	provider, err := a.resolvedProvider(a.configSnapshot())
	if err != nil {
		return ""
	}
	key, err := secrets.APIKeyFor(a.keys, provider)
	if err != nil {
		return ""
	}
	return secrets.Mask(key)
}

// ProviderKey returns the display-safe key status of one provider.
func (a *App) ProviderKey(id string) (bool, string) {
	cfg := a.configSnapshot().Normalized()
	provider, err := llmprovider.Resolve(id, cfg.LLM.Providers)
	if err != nil {
		return false, ""
	}
	key, err := secrets.APIKeyFor(a.keys, provider)
	if err != nil || strings.TrimSpace(key) == "" {
		return false, ""
	}
	return true, secrets.Mask(key)
}

// Models returns the model identifiers the active provider advertises.
//
// The current configuration snapshot is read on every call, so a provider
// saved on the settings page applies without a restart. A missing key returns
// an error that wraps llm.ErrMissingAPIKey; a provider without a JSON model
// list returns llm.ErrModelsUnsupported. A provider failure is returned as is
// and never contains the key.
func (a *App) Models(ctx context.Context) ([]string, error) {
	cfg := a.configSnapshot()
	if a.listModels != nil {
		return a.listModels(ctx, cfg)
	}
	provider, err := a.resolvedProvider(cfg)
	if err != nil {
		return nil, err
	}
	if !provider.ModelListSupported {
		return nil, llm.ErrModelsUnsupported
	}
	key, keyErr := secrets.APIKeyFor(a.keys, provider)
	if keyErr != nil || strings.TrimSpace(key) == "" {
		if !provider.Keyless {
			return nil, fmt.Errorf("app: API key is not configured: %w", llm.ErrMissingAPIKey)
		}
		key = ""
	}
	client := llm.New(llm.Options{
		BaseURL:           provider.BaseURL,
		APIKey:            key,
		Model:             provider.Model,
		MaxTokens:         provider.MaxTokens,
		MaxTokensCap:      provider.MaxTokens,
		Keyless:           provider.Keyless,
		ModelsUnsupported: !provider.ModelListSupported,
	})
	return client.Models(ctx)
}

// saveProviderKey writes one provider key into the local SQLite keystore.
func (a *App) saveProviderKey(providerID, value string) error {
	if a.keys == nil {
		return storageError(errors.New("app: key store is not open"))
	}
	if err := a.keys.Set(providerID, value); err != nil {
		return storageError(fmt.Errorf("app: save api key: %w", err))
	}
	return nil
}
