package llmprovider

import (
	"fmt"
	"strings"
	"time"
)

// Resolve returns the effective settings of the active profile.
//
// It is the single place that selects the active profile, applies preset
// defaults and clamps the reply budget, batch size and pause. A missing,
// malformed or unreachable-by-contract profile is an error: callers must not
// silently fall back to another provider.
func Resolve(active string, profiles []Profile) (Resolved, error) {
	if len(profiles) == 0 {
		return Resolved{}, ErrNoProfiles
	}
	profile, ok := findProfile(active, profiles)
	if !ok {
		return Resolved{}, fmt.Errorf("llm: поставщик %q не найден", strings.TrimSpace(active))
	}
	return resolveProfile(profile)
}

// resolveProfile applies defaults and limits to one profile.
func resolveProfile(profile Profile) (Resolved, error) {
	profile = ApplyDefaults(profile)
	if err := validateBaseURL(profile.BaseURL); err != nil {
		return Resolved{}, fmt.Errorf("llm: %s: %w", profile.displayName(), err)
	}
	if profile.Model == "" {
		return Resolved{}, fmt.Errorf("llm: %s: укажите модель", profile.displayName())
	}
	preset, matched := MatchPreset(profile)

	interval := profile.MinIntervalSeconds
	if interval < 0 {
		interval = 0
	}
	if matched && interval < preset.MinIntervalSeconds {
		// The pause is a vendor limit, not a suggestion: a hand-edited
		// config must not hammer the free endpoint.
		interval = preset.MinIntervalSeconds
	}
	if interval > MaxMinIntervalSeconds {
		interval = MaxMinIntervalSeconds
	}

	resolved := Resolved{
		ID:                 profile.ID,
		Name:               profile.displayName(),
		BaseURL:            profile.BaseURL,
		Model:              profile.Model,
		MaxTokens:          clamp(profile.MaxTokens, MinMaxTokens, MaxMaxTokens),
		BatchSize:          clamp(profile.BatchSize, MinBatchSize, MaxBatchSize),
		Keyless:            profile.Keyless,
		MinInterval:        time.Duration(interval) * time.Second,
		APIKeyEnv:          profile.APIKeyEnv,
		APIKeyFile:         profile.APIKeyFile,
		ModelListSupported: !matched || preset.ModelList,
	}
	if matched {
		resolved.Keyless = resolved.Keyless || preset.Keyless
		resolved.DailyRequestLimit = preset.DailyRequestLimit
	}
	// A keyless endpoint on a remote host sees the prompt; a local server
	// (Ollama and friends) does not. A keyed provider is the user's explicit
	// choice, so it does not trigger the public warning.
	resolved.Public = (matched && preset.Public) || (resolved.Keyless && !isLoopbackBaseURL(profile.BaseURL))
	return resolved, nil
}

// Validate reports the first problem in the profile list.
//
// It fails fast before anything is written: identifiers must be unique and
// well-formed, limits must stay inside the allowed ranges, and every address
// must satisfy the https/loopback rule. active must name an existing profile.
func Validate(profiles []Profile, active string) error {
	if len(profiles) == 0 {
		return fmt.Errorf("llm.providers: добавьте хотя бы одного поставщика")
	}
	if len(profiles) > MaxLLMProviders {
		return fmt.Errorf("llm.providers: допустимо не больше %d поставщиков, получено %d",
			MaxLLMProviders, len(profiles))
	}
	ids := make(map[string]bool, len(profiles))
	for index, profile := range profiles {
		id := strings.TrimSpace(profile.ID)
		if id == "" {
			return fmt.Errorf("llm.providers[%d].id: пустой идентификатор", index)
		}
		if !profileIDPattern.MatchString(id) {
			return fmt.Errorf("llm.providers[%d].id: допустимы строчные латинские буквы, цифры, «-» и «_», получено %q", index, id)
		}
		if ids[id] {
			return fmt.Errorf("llm.providers[%d].id: повторяется %q", index, id)
		}
		ids[id] = true
		if profile.MaxTokens < 0 ||
			(profile.MaxTokens > 0 && (profile.MaxTokens < MinMaxTokens || profile.MaxTokens > MaxMaxTokens)) {
			return fmt.Errorf("llm.providers[%d].max_tokens: допустимо от %d до %d или 0 для значения по умолчанию, получено %d",
				index, MinMaxTokens, MaxMaxTokens, profile.MaxTokens)
		}
		if profile.BatchSize < 0 ||
			(profile.BatchSize > 0 && (profile.BatchSize < MinBatchSize || profile.BatchSize > MaxBatchSize)) {
			return fmt.Errorf("llm.providers[%d].batch_size: допустимо от %d до %d или 0 для значения по умолчанию, получено %d",
				index, MinBatchSize, MaxBatchSize, profile.BatchSize)
		}
		if profile.MinIntervalSeconds < 0 || profile.MinIntervalSeconds > MaxMinIntervalSeconds {
			return fmt.Errorf("llm.providers[%d].min_interval_seconds: допустимо от 0 до %d, получено %d",
				index, MaxMinIntervalSeconds, profile.MinIntervalSeconds)
		}
		if _, err := resolveProfile(profile); err != nil {
			return fmt.Errorf("llm.providers[%d]: %w", index, err)
		}
	}
	active = strings.TrimSpace(active)
	if active == "" {
		return fmt.Errorf("llm.active: не выбран активный поставщик")
	}
	if !ids[active] {
		return fmt.Errorf("llm.active: %q не найден среди llm.providers", active)
	}
	return nil
}

// clamp keeps value inside [low, high].
func clamp(value, low, high int) int {
	switch {
	case value < low:
		return low
	case value > high:
		return high
	default:
		return value
	}
}
