package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Fridmak/maillens/internal/llm"
	"github.com/Fridmak/maillens/internal/llmprovider"
)

// providerPayload is the add or update body of a provider profile.
type providerPayload struct {
	ID                 string `json:"id"`
	Preset             string `json:"preset"`
	Name               string `json:"name"`
	BaseURL            string `json:"base_url"`
	Model              string `json:"model"`
	MaxTokens          int    `json:"max_tokens"`
	Keyless            bool   `json:"keyless"`
	BatchSize          int    `json:"batch_size"`
	MinIntervalSeconds int    `json:"min_interval_seconds"`
	APIKey             string `json:"api_key"`
}

// writeProviderMutationError maps a provider mutation failure to a status.
//
// Invalid input stays 400; a failed config, keystore or data-file write is a
// server failure and must not be reported as a bad form value.
func writeProviderMutationError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	if errors.Is(err, ErrStorage) {
		status = http.StatusInternalServerError
	}
	writeJSON(w, map[string]string{"status": "error", "detail": err.Error()}, status)
}

// profile converts the payload into a profile, filling missing fields from a
// chosen template.
func (p providerPayload) profile() (llmprovider.Profile, error) {
	profile := llmprovider.Profile{
		ID:                 strings.TrimSpace(p.ID),
		Name:               strings.TrimSpace(p.Name),
		BaseURL:            strings.TrimSpace(p.BaseURL),
		Model:              strings.TrimSpace(p.Model),
		MaxTokens:          p.MaxTokens,
		Keyless:            p.Keyless,
		BatchSize:          p.BatchSize,
		MinIntervalSeconds: p.MinIntervalSeconds,
	}
	if strings.TrimSpace(p.Preset) == "" {
		return profile, nil
	}
	template, ok := llmprovider.FromPreset(strings.TrimSpace(p.Preset))
	if !ok {
		return llmprovider.Profile{}, fmt.Errorf("неизвестный шаблон %q", p.Preset)
	}
	if profile.ID == "" {
		profile.ID = template.ID
	}
	if profile.Name == "" {
		profile.Name = template.Name
	}
	if profile.BaseURL == "" {
		profile.BaseURL = template.BaseURL
	}
	if profile.Model == "" {
		profile.Model = template.Model
	}
	if profile.MaxTokens <= 0 {
		profile.MaxTokens = template.MaxTokens
	}
	if profile.BatchSize <= 0 {
		profile.BatchSize = template.BatchSize
	}
	if profile.MinIntervalSeconds <= 0 {
		profile.MinIntervalSeconds = template.MinIntervalSeconds
	}
	profile.Keyless = profile.Keyless || template.Keyless
	return profile, nil
}

// handleProviderSelect switches the active provider.
func (s *Server) handleProviderSelect(w http.ResponseWriter, r *http.Request) {
	if !s.localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	if s.deps.SetActiveProvider == nil {
		writeJSON(w, map[string]string{"status": "providers are not configured"}, http.StatusNotImplemented)
		return
	}
	payload, err := decodeJSON[struct {
		ID string `json:"id"`
	}](w, r)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	if err := s.deps.SetActiveProvider(strings.TrimSpace(payload.ID)); err != nil {
		writeProviderMutationError(w, err)
		return
	}
	writeJSON(w, map[string]string{"status": "ok"}, http.StatusOK)
}

// handleProviderAdd creates one provider profile and stores its key.
func (s *Server) handleProviderAdd(w http.ResponseWriter, r *http.Request) {
	if !s.localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	if s.deps.AddProvider == nil {
		writeJSON(w, map[string]string{"status": "providers are not configured"}, http.StatusNotImplemented)
		return
	}
	payload, err := decodeJSON[providerPayload](w, r)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	profile, err := payload.profile()
	if err != nil {
		writeJSON(w, map[string]string{"status": "error", "detail": err.Error()}, http.StatusBadRequest)
		return
	}
	created, err := s.deps.AddProvider(profile, payload.APIKey)
	if err != nil {
		writeProviderMutationError(w, err)
		return
	}
	writeJSON(w, map[string]any{"status": "ok", "id": created.ID, "name": created.Name}, http.StatusOK)
}

// handleProviderUpdate changes one provider profile.
func (s *Server) handleProviderUpdate(w http.ResponseWriter, r *http.Request) {
	if !s.localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	if s.deps.UpdateProvider == nil {
		writeJSON(w, map[string]string{"status": "providers are not configured"}, http.StatusNotImplemented)
		return
	}
	payload, err := decodeJSON[providerPayload](w, r)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	profile, err := payload.profile()
	if err != nil {
		writeJSON(w, map[string]string{"status": "error", "detail": err.Error()}, http.StatusBadRequest)
		return
	}
	if profile.ID == "" {
		writeJSON(w, map[string]string{"status": "error", "detail": "не указан поставщик"}, http.StatusBadRequest)
		return
	}
	if err := s.deps.UpdateProvider(profile, payload.APIKey); err != nil {
		writeProviderMutationError(w, err)
		return
	}
	keySet, masked := false, ""
	if s.deps.ProviderKey != nil {
		keySet, masked = s.deps.ProviderKey(profile.ID)
	}
	writeJSON(w, map[string]any{"status": "ok", "key_set": keySet, "key_masked": masked}, http.StatusOK)
}

// handleProviderRemove deletes one provider profile.
func (s *Server) handleProviderRemove(w http.ResponseWriter, r *http.Request) {
	if !s.localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	if s.deps.RemoveProvider == nil {
		writeJSON(w, map[string]string{"status": "providers are not configured"}, http.StatusNotImplemented)
		return
	}
	payload, err := decodeJSON[struct {
		ID string `json:"id"`
	}](w, r)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	if err := s.deps.RemoveProvider(strings.TrimSpace(payload.ID)); err != nil {
		writeProviderMutationError(w, err)
		return
	}
	writeJSON(w, map[string]string{"status": "ok"}, http.StatusOK)
}

// handleProviderTest sends one completion through one provider.
func (s *Server) handleProviderTest(w http.ResponseWriter, r *http.Request) {
	if !s.localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	if s.deps.TestProvider == nil {
		writeJSON(w, map[string]string{"status": "providers are not configured"}, http.StatusNotImplemented)
		return
	}
	payload, err := decodeJSON[struct {
		ID string `json:"id"`
	}](w, r)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	result, err := s.deps.TestProvider(r.Context(), strings.TrimSpace(payload.ID))
	if err != nil {
		writeJSON(w, map[string]string{"status": "error", "detail": err.Error()}, http.StatusBadGateway)
		return
	}
	writeJSON(w, map[string]any{
		"status":     "ok",
		"provider":   result.Provider,
		"model":      result.Model,
		"reply":      result.Reply,
		"elapsed_ms": result.ElapsedMS,
	}, http.StatusOK)
}

// handleModels lists the models the configured provider advertises.
//
// A missing key is a user error with an actionable message; a provider
// failure is a gateway error that carries the provider text. Neither answer
// contains the key.
func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	if s.deps.Models == nil {
		writeJSON(w, map[string]string{"detail": "Список моделей не настроен."}, http.StatusInternalServerError)
		return
	}
	models, err := s.deps.Models(r.Context())
	if err != nil {
		if errors.Is(err, llm.ErrModelsUnsupported) {
			writeJSON(w, map[string]any{
				"models":    []string{},
				"supported": false,
				"detail":    "Провайдер не отдаёт список моделей. Впишите идентификатор вручную или выберите подсказку.",
			}, http.StatusOK)
			return
		}
		if errors.Is(err, llm.ErrMissingAPIKey) {
			writeJSON(w, map[string]string{"detail": "Ключ API не задан. Впишите его в настройках."}, http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]string{"detail": err.Error()}, http.StatusBadGateway)
		return
	}
	if models == nil {
		models = []string{}
	}
	writeJSON(w, map[string]any{"models": models, "supported": true}, http.StatusOK)
}

// handleProviderModels lists models for a provider draft without saving it.
//
// It lets the add-provider form load models before the profile exists. The
// request is local-only and the key is used only for this call.
func (s *Server) handleProviderModels(w http.ResponseWriter, r *http.Request) {
	if !s.localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	payload, err := decodeJSON[struct {
		BaseURL string `json:"base_url"`
		APIKey  string `json:"api_key"`
		Keyless bool   `json:"keyless"`
	}](w, r)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	baseURL := strings.TrimSpace(payload.BaseURL)
	if baseURL == "" {
		writeJSON(w, map[string]string{"detail": "Укажите адрес API."}, http.StatusBadRequest)
		return
	}
	client := llm.New(llm.Options{
		BaseURL: baseURL,
		APIKey:  strings.TrimSpace(payload.APIKey),
		Keyless: payload.Keyless,
	})
	models, err := client.Models(r.Context())
	if err != nil {
		if errors.Is(err, llm.ErrModelsUnsupported) {
			writeJSON(w, map[string]any{
				"models":    []string{},
				"supported": false,
				"detail":    "Провайдер не отдаёт список моделей. Впишите идентификатор вручную.",
			}, http.StatusOK)
			return
		}
		if errors.Is(err, llm.ErrMissingAPIKey) {
			writeJSON(w, map[string]string{"detail": "Ключ API не задан. Впишите его или включите режим без ключа."}, http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]string{"detail": err.Error()}, http.StatusBadGateway)
		return
	}
	if models == nil {
		models = []string{}
	}
	writeJSON(w, map[string]any{"models": models, "supported": true}, http.StatusOK)
}
