// Package llmprovider describes the language-model providers MailLens can
// talk to.
//
// The package is a leaf: it does not read files, call the network or know
// about mail. Vendor knowledge (addresses, models, limits) lives in presets,
// while every installed provider is a Profile stored in config.json. Resolve
// is the single place that turns the active profile into effective request
// settings.
package llmprovider

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	// MaxLLMProviders bounds the number of provider profiles, mirroring
	// config.MaxAccounts.
	MaxLLMProviders = 5
	// MinMaxTokens is the smallest reply budget a profile may declare.
	MinMaxTokens = 64
	// MaxMaxTokens is the largest reply budget a profile may declare.
	MaxMaxTokens = 32000
	// MinBatchSize is the smallest allowed number of letters per request.
	MinBatchSize = 1
	// MaxBatchSize is the largest allowed number of letters per request.
	MaxBatchSize = 20
	// MaxMinIntervalSeconds bounds the pause between requests.
	MaxMinIntervalSeconds = 3600
	// DefaultBatchSize is used when a custom profile does not set one.
	DefaultBatchSize = 8
	// DefaultMaxTokens is used when a custom profile does not set one.
	DefaultMaxTokens = 12000
	// FreePresetID is the identifier of the built-in free template.
	FreePresetID = "free"
	// CustomPresetID is the identifier of the custom API template.
	CustomPresetID = "custom"
)

// profileIDPattern keeps identifiers readable in config.json and in the
// settings page. Keys now live in SQLite, so the pattern is a sanity rule,
// not a file-name requirement.
var profileIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// ErrNoProfiles means the configuration lists no provider at all.
var ErrNoProfiles = errors.New("llm: ни один поставщик не настроен")

// Profile is one stored provider profile.
//
// Secrets are not part of a profile: APIKeyEnv and APIKeyFile only reference
// an environment variable or a legacy key file. New keys are stored in the
// local SQLite keystore, so both reference fields stay empty for fresh
// profiles.
type Profile struct {
	// ID is the stable identifier used for the key store row.
	ID string `json:"id"`
	// Name is the label shown in the settings page.
	Name string `json:"name"`
	// BaseURL is the OpenAI-compatible API root without a trailing slash.
	BaseURL string `json:"base_url"`
	// Model is the model identifier sent with every request.
	Model string `json:"model"`
	// MaxTokens is the reply budget of one request and the hard ceiling for
	// the retry.
	MaxTokens int `json:"max_tokens"`
	// Keyless allows requests without a bearer token.
	Keyless bool `json:"keyless"`
	// BatchSize is the number of letters sent in one prompt.
	BatchSize int `json:"batch_size"`
	// MinIntervalSeconds is the minimum pause before every HTTP request.
	MinIntervalSeconds int `json:"min_interval_seconds"`
	// APIKeyEnv is the legacy environment variable that holds the key.
	APIKeyEnv string `json:"api_key_env,omitempty"`
	// APIKeyFile is the legacy key file; it keeps working after migration.
	APIKeyFile string `json:"api_key_file,omitempty"`
}

// Resolved is a profile with defaults, limits and preset capabilities applied.
type Resolved struct {
	// ID and Name identify the profile.
	ID   string
	Name string
	// BaseURL and Model are the effective request target.
	BaseURL string
	Model   string
	// MaxTokens and BatchSize are already clamped to the allowed ranges.
	MaxTokens int
	BatchSize int
	// Keyless reports that the endpoint works without a bearer token.
	Keyless bool
	// MinInterval is the pause enforced before every HTTP request.
	MinInterval time.Duration
	// APIKeyEnv and APIKeyFile are the legacy key sources of this profile.
	APIKeyEnv  string
	APIKeyFile string
	// ModelListSupported reports whether GET /models is expected to return
	// JSON. A keyless public endpoint may answer with Markdown instead.
	ModelListSupported bool
	// Public reports that the prompt leaves this machine for a third-party
	// service: the free preset, or a keyless profile whose host is not
	// loopback. The settings page shows a privacy warning and new mailboxes
	// start in private mode.
	Public bool
	// DailyRequestLimit is the local safety cap for a public provider. Zero
	// means the app does not count requests.
	DailyRequestLimit int
}

// displayName returns a label for error messages.
func (p Profile) displayName() string {
	if name := strings.TrimSpace(p.Name); name != "" {
		return name
	}
	if id := strings.TrimSpace(p.ID); id != "" {
		return id
	}
	return "поставщик"
}

// SlugID turns a display name into a safe profile identifier.
//
// Only ASCII letters and digits survive; everything else becomes a dash.
// An empty or unusable result yields "provider".
func SlugID(name string) string {
	var builder strings.Builder
	lastDash := false
	for _, symbol := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case symbol >= 'a' && symbol <= 'z', symbol >= '0' && symbol <= '9':
			builder.WriteRune(symbol)
			lastDash = false
		case symbol == '_' && builder.Len() > 0:
			builder.WriteRune(symbol)
			lastDash = false
		case builder.Len() > 0 && !lastDash:
			builder.WriteByte('-')
			lastDash = true
		}
	}
	slug := strings.Trim(builder.String(), "-")
	if slug == "" {
		return "provider"
	}
	if len(slug) > 32 {
		slug = strings.Trim(slug[:32], "-")
	}
	return slug
}

// UniqueID returns id or the first free numeric suffix among profiles.
//
// An empty or malformed id is replaced by a slug of fallbackName.
func UniqueID(id, fallbackName string, profiles []Profile) string {
	base := strings.TrimSpace(id)
	if !profileIDPattern.MatchString(base) {
		base = SlugID(fallbackName)
	}
	if base == "" {
		base = "provider"
	}
	taken := make(map[string]bool, len(profiles))
	for _, profile := range profiles {
		taken[profile.ID] = true
	}
	if !taken[base] {
		return base
	}
	for suffix := 2; ; suffix++ {
		candidate := fmt.Sprintf("%s-%d", base, suffix)
		if !taken[candidate] {
			return candidate
		}
	}
}

// ApplyDefaults fills empty profile fields from the matching preset.
//
// A profile that does not match a preset keeps the generic defaults. The
// function is idempotent, so Normalized can call it on every load.
func ApplyDefaults(profile Profile) Profile {
	profile.ID = strings.TrimSpace(profile.ID)
	profile.Name = strings.TrimSpace(profile.Name)
	profile.BaseURL = strings.TrimRight(strings.TrimSpace(profile.BaseURL), "/")
	profile.Model = strings.TrimSpace(profile.Model)
	profile.APIKeyEnv = strings.TrimSpace(profile.APIKeyEnv)
	profile.APIKeyFile = strings.TrimSpace(profile.APIKeyFile)

	preset, matched := MatchPreset(profile)
	if profile.Name == "" {
		switch {
		case matched:
			profile.Name = preset.Name
		case profile.ID != "":
			profile.Name = profile.ID
		default:
			profile.Name = "Свой API"
		}
	}
	if profile.MaxTokens <= 0 {
		if matched {
			profile.MaxTokens = preset.MaxTokens
		} else {
			profile.MaxTokens = DefaultMaxTokens
		}
	}
	if profile.BatchSize <= 0 {
		if matched {
			profile.BatchSize = preset.BatchSize
		} else {
			profile.BatchSize = DefaultBatchSize
		}
	}
	if profile.MinIntervalSeconds <= 0 && matched {
		profile.MinIntervalSeconds = preset.MinIntervalSeconds
	}
	if matched && preset.Keyless {
		profile.Keyless = true
	}
	return profile
}

// DefaultProfile returns the built-in free Pollinations profile.
func DefaultProfile() Profile {
	profile, _ := FromPreset(FreePresetID)
	return profile
}

// FromPreset builds a new profile from one of the add-provider templates.
func FromPreset(id string) (Profile, bool) {
	preset, ok := PresetByID(id)
	if !ok {
		return Profile{}, false
	}
	return Profile{
		ID:                 preset.ID,
		Name:               preset.Name,
		BaseURL:            preset.BaseURL,
		Model:              preset.Model,
		MaxTokens:          preset.MaxTokens,
		Keyless:            preset.Keyless,
		BatchSize:          preset.BatchSize,
		MinIntervalSeconds: preset.MinIntervalSeconds,
	}, true
}

// findProfile returns the active profile, or the first one when active is
// empty.
func findProfile(active string, profiles []Profile) (Profile, bool) {
	active = strings.TrimSpace(active)
	for _, profile := range profiles {
		if profile.ID == active {
			return profile, true
		}
	}
	if active == "" && len(profiles) > 0 {
		return profiles[0], true
	}
	return Profile{}, false
}

// isLoopbackHost reports whether a host name is the local machine.
func isLoopbackHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

// validateBaseURL accepts https, or plain http only for loopback hosts.
func validateBaseURL(raw string) error {
	text := strings.TrimSpace(raw)
	if text == "" {
		return errors.New("укажите адрес API")
	}
	parsed, err := url.Parse(text)
	if err != nil || parsed.Host == "" {
		return fmt.Errorf("некорректный адрес %q", raw)
	}
	if parsed.User != nil || parsed.Fragment != "" {
		return errors.New("логин в URL и fragment запрещены")
	}
	host := parsed.Hostname()
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && isLoopbackHost(host)) {
		return fmt.Errorf("нужен https, получено %q", parsed.Scheme)
	}
	return nil
}

// isLoopbackBaseURL reports whether the profile address points at this machine.
func isLoopbackBaseURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return isLoopbackHost(parsed.Hostname())
}
