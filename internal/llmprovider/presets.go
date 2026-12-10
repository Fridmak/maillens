package llmprovider

import (
	"net/url"
	"strings"
)

// Preset is one add-provider template.
//
// A preset is not a stored profile: it only supplies the initial values and
// the vendor capabilities used by Resolve.
type Preset struct {
	// ID is the template identifier returned by the settings page.
	ID string
	// Name is the label shown in the add-provider form.
	Name string
	// BaseURL and Model are the initial request target.
	BaseURL string
	Model   string
	// Models is a static suggestion list for providers that cannot answer
	// GET /models with JSON.
	Models []string
	// MaxTokens is the reply budget of one request.
	MaxTokens int
	// Keyless reports that the template works without a bearer token.
	Keyless bool
	// BatchSize is the initial number of letters per request.
	BatchSize int
	// MinIntervalSeconds is the initial pause before every request.
	MinIntervalSeconds int
	// DailyRequestLimit is the vendor's anonymous daily request cap. Zero
	// means unknown or unlimited.
	DailyRequestLimit int
	// ModelList reports whether GET /models returns JSON.
	ModelList bool
	// Public reports that prompts leave the machine for a third-party
	// service.
	Public bool
	// Note is the user-facing warning shown in the settings page.
	Note string
}

// presets returns the add-provider templates shown in settings.
//
// The free profile is measured, not guessed: five letters with full
// instructions used 266 completion tokens on text.pollinations.ai, and eight
// letters used 462 of the 1500 allowed. Five keeps roughly half of the budget
// as headroom for long summaries, so a truncated answer under the 45-second
// service pause is unlikely. The remaining templates only pre-fill known
// OpenAI-compatible endpoints; vendor limits and model availability are owned
// by the provider, not by this list.
func presets() []Preset {
	return []Preset{
		{
			ID:      FreePresetID,
			Name:    "Бесплатный (Pollinations)",
			BaseURL: "https://text.pollinations.ai/v1",
			Model:   "openai-fast",
			Models:  []string{"openai-fast"},
			// The endpoint accepts at most 1500 reply tokens per request.
			MaxTokens: 1500,
			Keyless:   true,
			BatchSize: 5,
			// The service allows one request per 45 seconds per IP.
			MinIntervalSeconds: 45,
			DailyRequestLimit:  100,
			ModelList:          false,
			Public:             true,
			Note: "Тема, отправитель и фрагмент письма уходят в публичный сервис. " +
				"Не больше одного запроса в 45 секунд и 100 в день; при исчерпании " +
				"лимита письма разбирает локальный классификатор.",
		},
		{
			ID:        "opencode-go",
			Name:      "OpenCode Go",
			BaseURL:   "https://opencode.ai/zen/go/v1",
			Model:     "minimax-m2.7",
			MaxTokens: DefaultMaxTokens,
			BatchSize: DefaultBatchSize,
			ModelList: true,
			Note: "Подписка OpenCode Go. Нужен ключ из opencode.ai/auth. " +
				"Адрес совместим с OpenAI Chat Completions; если у вас уже работает другой путь opencode.ai, оставьте его.",
		},
		{
			ID:        "openai",
			Name:      "OpenAI",
			BaseURL:   "https://api.openai.com/v1",
			Model:     "gpt-4.1-mini",
			MaxTokens: DefaultMaxTokens,
			BatchSize: DefaultBatchSize,
			ModelList: true,
			Note:      "Официальный API OpenAI. Нужен ключ с platform.openai.com.",
		},
		{
			ID:        "openrouter",
			Name:      "OpenRouter",
			BaseURL:   "https://openrouter.ai/api/v1",
			Model:     "openai/gpt-4.1-mini",
			MaxTokens: DefaultMaxTokens,
			BatchSize: DefaultBatchSize,
			ModelList: true,
			Note:      "Агрегатор моделей OpenRouter. Нужен ключ с openrouter.ai.",
		},
		{
			ID:        "deepseek",
			Name:      "DeepSeek",
			BaseURL:   "https://api.deepseek.com/v1",
			Model:     "deepseek-chat",
			MaxTokens: DefaultMaxTokens,
			BatchSize: DefaultBatchSize,
			ModelList: true,
			Note:      "Официальный API DeepSeek. Нужен ключ с platform.deepseek.com.",
		},
		{
			ID:        "groq",
			Name:      "Groq",
			BaseURL:   "https://api.groq.com/openai/v1",
			Model:     "llama-3.3-70b-versatile",
			MaxTokens: DefaultMaxTokens,
			BatchSize: DefaultBatchSize,
			ModelList: true,
			Note:      "Быстрый inference Groq. Нужен ключ с console.groq.com.",
		},
		{
			ID:        "mistral",
			Name:      "Mistral",
			BaseURL:   "https://api.mistral.ai/v1",
			Model:     "mistral-small-latest",
			MaxTokens: DefaultMaxTokens,
			BatchSize: DefaultBatchSize,
			ModelList: true,
			Note:      "Официальный API Mistral. Нужен ключ с console.mistral.ai.",
		},
		{
			ID:        "xai",
			Name:      "xAI (Grok)",
			BaseURL:   "https://api.x.ai/v1",
			Model:     "grok-4-1-fast-non-reasoning",
			MaxTokens: DefaultMaxTokens,
			BatchSize: DefaultBatchSize,
			ModelList: true,
			Note:      "Официальный API xAI. Нужен ключ с console.x.ai.",
		},
		{
			ID:        "gemini",
			Name:      "Google Gemini",
			BaseURL:   "https://generativelanguage.googleapis.com/v1beta/openai",
			Model:     "gemini-2.5-flash",
			MaxTokens: DefaultMaxTokens,
			BatchSize: DefaultBatchSize,
			ModelList: true,
			Note:      "OpenAI-совместимый endpoint Gemini. Нужен ключ из Google AI Studio.",
		},
		{
			ID:        "ollama",
			Name:      "Ollama (локально)",
			BaseURL:   "http://127.0.0.1:11434/v1",
			Model:     "llama3.2",
			MaxTokens: DefaultMaxTokens,
			BatchSize: DefaultBatchSize,
			Keyless:   true,
			ModelList: true,
			Note:      "Локальный Ollama. Ключ не нужен, письма не покидают компьютер. Сначала установите модель: ollama pull llama3.2.",
		},
		{
			ID:        "lmstudio",
			Name:      "LM Studio (локально)",
			BaseURL:   "http://127.0.0.1:1234/v1",
			Model:     "local-model",
			MaxTokens: DefaultMaxTokens,
			BatchSize: DefaultBatchSize,
			Keyless:   true,
			ModelList: true,
			Note:      "Локальный сервер LM Studio. Включите Local Server в LM Studio и загрузите модель.",
		},
		{
			ID:                 CustomPresetID,
			Name:               "Свой API",
			MaxTokens:          DefaultMaxTokens,
			BatchSize:          DefaultBatchSize,
			MinIntervalSeconds: 0,
			ModelList:          true,
			Note:               "OpenAI-совместимый адрес, модель и ключ. Для локального сервера без ключа включите «без ключа».",
		},
	}
}

// Presets returns every add-provider template in display order.
func Presets() []Preset {
	source := presets()
	result := make([]Preset, len(source))
	copy(result, source)
	for index := range result {
		result[index].Models = append([]string(nil), source[index].Models...)
	}
	return result
}

// PresetByID returns one template by identifier.
func PresetByID(id string) (Preset, bool) {
	id = strings.TrimSpace(id)
	for _, preset := range presets() {
		if preset.ID == id {
			return preset, true
		}
	}
	return Preset{}, false
}

// MatchPreset returns the template whose host matches the profile address.
//
// Only the free template has a fixed host. Any other address is a custom
// provider, so vendor knowledge stays in this file instead of business logic.
func MatchPreset(profile Profile) (Preset, bool) {
	host := urlsHost(profile.BaseURL)
	if host == "" {
		return Preset{}, false
	}
	for _, preset := range presets() {
		if preset.BaseURL == "" {
			continue
		}
		if urlsHost(preset.BaseURL) == host {
			return preset, true
		}
	}
	return Preset{}, false
}

// urlsHost returns the lower-case host:port of a URL, or an empty string.
func urlsHost(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return strings.ToLower(parsed.Host)
}
