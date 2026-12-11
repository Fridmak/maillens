package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/llmprovider"
)

func (s *Server) handleGetPrompt(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.deps.LoadConfig()
	if err != nil {
		http.Error(w, "config is not available", http.StatusInternalServerError)
		return
	}
	instructions, err := s.deps.Instructions()
	if err != nil {
		http.Error(w, "prompt is not available", http.StatusInternalServerError)
		return
	}
	model := ""
	if provider, err := llmprovider.Resolve(cfg.LLM.Active, cfg.LLM.Providers); err == nil {
		model = provider.Model
	}
	writeJSON(w, map[string]any{
		"prompt":     instructions,
		"contract":   s.deps.Contract,
		"model":      model,
		"cutoff":     cfg.CutoffDate,
		"max_emails": cfg.EffectiveMaxEmails(),
	}, http.StatusOK)
}

type promptPayload struct {
	Prompt    *string `json:"prompt"`
	Model     *string `json:"model"`
	Cutoff    *string `json:"cutoff"`
	MaxEmails *int    `json:"max_emails"`
}

func (s *Server) handleSavePrompt(w http.ResponseWriter, r *http.Request) {
	if !s.localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	payload, err := decodeJSON[promptPayload](w, r)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	if _, err := s.deps.LoadConfig(); err != nil {
		writeJSON(w, map[string]string{"status": "config is not available"}, http.StatusInternalServerError)
		return
	}
	instructions := ""
	hasPrompt := false
	if payload.Prompt != nil {
		instructions = strings.TrimSpace(*payload.Prompt)
		if instructions == "" {
			writeJSON(w, map[string]string{"status": "empty prompt"}, http.StatusBadRequest)
			return
		}
		hasPrompt = true
	}
	cutoff := ""
	if payload.Cutoff != nil {
		cutoff = strings.TrimSpace(*payload.Cutoff)
		if cutoff != "" {
			if _, err := time.Parse("2006-01-02", cutoff); err != nil {
				writeJSON(w, map[string]string{"status": "bad cutoff"}, http.StatusBadRequest)
				return
			}
		}
	}
	if payload.MaxEmails != nil {
		if *payload.MaxEmails < 1 || *payload.MaxEmails > 100 {
			writeJSON(w, map[string]string{"status": "bad max_emails"}, http.StatusBadRequest)
			return
		}
	}
	if hasPrompt {
		if err := s.deps.SaveInstructions(instructions); err != nil {
			writeJSON(w, map[string]string{"status": "prompt save failed", "detail": err.Error()}, http.StatusInternalServerError)
			return
		}
	}
	// The prompt form sends only the textarea. Skipping the config mutation
	// keeps it usable before the account is filled in, when Validate would
	// reject the config. Legacy clients that send model, cutoff or max_emails
	// still update the latest snapshot under the mutation lock.
	if payload.Model != nil || payload.Cutoff != nil || payload.MaxEmails != nil {
		if s.deps.MutateConfig == nil {
			writeJSON(w, map[string]string{"status": "save failed", "detail": "Сохранение не настроено."}, http.StatusInternalServerError)
			return
		}
		err := s.deps.MutateConfig(func(cfg *config.Config) error {
			if payload.Model != nil && strings.TrimSpace(*payload.Model) != "" {
				model := strings.TrimSpace(*payload.Model)
				for i := range cfg.LLM.Providers {
					if cfg.LLM.Providers[i].ID == cfg.LLM.Active {
						cfg.LLM.Providers[i].Model = model
						break
					}
				}
			}
			if payload.Cutoff != nil {
				cfg.CutoffDate = cutoff
			}
			if payload.MaxEmails != nil {
				cfg.MaxEmails = *payload.MaxEmails
			}
			return nil
		})
		if err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, ErrInvalidInput) {
				status = http.StatusBadRequest
			}
			writeJSON(w, map[string]string{"status": "save failed", "detail": err.Error()}, status)
			return
		}
	}
	cfg, err := s.deps.LoadConfig()
	if err != nil {
		writeJSON(w, map[string]string{"status": "config is not available"}, http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"status": "saved", "cutoff": cfg.CutoffDate, "max_emails": cfg.MaxEmails}, http.StatusOK)
}
