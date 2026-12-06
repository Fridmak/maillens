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

// presets returns the two supported add-provider templates.
//
// The free profile is measured, not guessed: five letters with full
// instructions used 266 completion tokens on text.pollinations.ai, and eight
// letters used 462 of the 1500 allowed. Five keeps roughly half of the budget
// as headroom for long summaries, so a truncated answer under the 45-second
// service pause is unlikely.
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
