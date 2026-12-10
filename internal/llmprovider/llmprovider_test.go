package llmprovider

import (
	"strings"
	"testing"
	"time"
)

func TestPresets(t *testing.T) {
	presets := Presets()
	if len(presets) < 3 {
		t.Fatalf("presets = %d, want at least 3", len(presets))
	}
	if presets[0].ID != FreePresetID || presets[len(presets)-1].ID != CustomPresetID {
		t.Fatalf("preset order = first %q last %q", presets[0].ID, presets[len(presets)-1].ID)
	}
	free := presets[0]
	if !free.Keyless || !free.Public || free.ModelList {
		t.Fatalf("free capabilities = %+v", free)
	}
	if free.MaxTokens != 1500 || free.BatchSize != 5 || free.MinIntervalSeconds != 45 {
		t.Fatalf("free limits = %d/%d/%d", free.MaxTokens, free.BatchSize, free.MinIntervalSeconds)
	}
	if free.DailyRequestLimit != 100 {
		t.Fatalf("daily limit = %d", free.DailyRequestLimit)
	}
	if strings.TrimSpace(free.Note) == "" {
		t.Fatal("free preset has no privacy note")
	}
	if len(free.Models) != 1 || free.Models[0] != "openai-fast" {
		t.Fatalf("free preset models = %v, want only the anonymous openai-fast", free.Models)
	}

	ids := make(map[string]bool, len(presets))
	for _, preset := range presets {
		if strings.TrimSpace(preset.ID) == "" || strings.TrimSpace(preset.Name) == "" {
			t.Fatalf("preset missing id/name: %+v", preset)
		}
		if ids[preset.ID] {
			t.Fatalf("duplicate preset id %q", preset.ID)
		}
		ids[preset.ID] = true
		if preset.ID == CustomPresetID {
			continue
		}
		if strings.TrimSpace(preset.BaseURL) == "" || strings.TrimSpace(preset.Model) == "" {
			t.Fatalf("preset %q missing base_url/model: %+v", preset.ID, preset)
		}
		if strings.TrimSpace(preset.Note) == "" {
			t.Fatalf("preset %q missing note", preset.ID)
		}
	}

	opencode, ok := PresetByID("opencode-go")
	if !ok {
		t.Fatal("opencode-go preset missing")
	}
	if opencode.BaseURL != "https://opencode.ai/zen/go/v1" || !opencode.ModelList || opencode.Keyless {
		t.Fatalf("opencode-go preset = %+v", opencode)
	}
}

func TestDefaultProfileIsFree(t *testing.T) {
	profile := DefaultProfile()
	if profile.ID != FreePresetID || !profile.Keyless || profile.BatchSize != 5 || profile.MaxTokens != 1500 {
		t.Fatalf("default profile = %+v", profile)
	}
	if profile.MinIntervalSeconds != 45 {
		t.Fatalf("interval = %d", profile.MinIntervalSeconds)
	}
}

func TestResolveFreeDefaults(t *testing.T) {
	resolved, err := Resolve(FreePresetID, []Profile{{
		ID: FreePresetID, BaseURL: "https://text.pollinations.ai/v1", Model: "openai-fast",
	}})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if resolved.MaxTokens != 1500 || resolved.BatchSize != 5 {
		t.Fatalf("limits = %d/%d", resolved.MaxTokens, resolved.BatchSize)
	}
	if resolved.MinInterval != 45*time.Second {
		t.Fatalf("interval = %s", resolved.MinInterval)
	}
	if !resolved.Keyless || !resolved.Public {
		t.Fatalf("flags = keyless %v public %v", resolved.Keyless, resolved.Public)
	}
	if resolved.ModelListSupported {
		t.Fatal("free provider must not claim a JSON model list")
	}
	if resolved.DailyRequestLimit != 100 {
		t.Fatalf("daily limit = %d", resolved.DailyRequestLimit)
	}
}

func TestResolveCustomDefaults(t *testing.T) {
	resolved, err := Resolve("default", []Profile{{
		ID: "default", Name: "Основной", BaseURL: "https://api.example.com/v1", Model: "model-x",
	}})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if resolved.MaxTokens != DefaultMaxTokens || resolved.BatchSize != DefaultBatchSize {
		t.Fatalf("limits = %d/%d", resolved.MaxTokens, resolved.BatchSize)
	}
	if resolved.MinInterval != 0 || resolved.Keyless || resolved.Public {
		t.Fatalf("defaults = %+v", resolved)
	}
	if !resolved.ModelListSupported || resolved.DailyRequestLimit != 0 {
		t.Fatalf("custom capabilities = %+v", resolved)
	}
}

func TestResolveClampsLimits(t *testing.T) {
	resolved, err := Resolve("big", []Profile{{
		ID: "big", BaseURL: "https://api.example.com/v1", Model: "m",
		MaxTokens: 999999, BatchSize: 99, MinIntervalSeconds: 99999,
	}})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if resolved.MaxTokens != MaxMaxTokens || resolved.BatchSize != MaxBatchSize {
		t.Fatalf("clamped = %d/%d", resolved.MaxTokens, resolved.BatchSize)
	}
	if resolved.MinInterval != MaxMinIntervalSeconds*time.Second {
		t.Fatalf("interval = %s", resolved.MinInterval)
	}
}

func TestResolvePublicOnlyOutsideLoopback(t *testing.T) {
	local, err := Resolve("local", []Profile{{
		ID: "local", BaseURL: "http://127.0.0.1:11434/v1", Model: "m", Keyless: true,
	}})
	if err != nil {
		t.Fatalf("local: %v", err)
	}
	if local.Public {
		t.Fatal("a loopback keyless provider must not be public")
	}
	remote, err := Resolve("remote", []Profile{{
		ID: "remote", BaseURL: "https://api.example.com/v1", Model: "m", Keyless: true,
	}})
	if err != nil {
		t.Fatalf("remote: %v", err)
	}
	if !remote.Public {
		t.Fatal("a remote keyless provider must be public")
	}
	keyed, err := Resolve("keyed", []Profile{{
		ID: "keyed", BaseURL: "https://api.example.com/v1", Model: "m",
	}})
	if err != nil {
		t.Fatalf("keyed: %v", err)
	}
	if keyed.Public {
		t.Fatal("a keyed provider must not trigger the public warning")
	}
	free, err := Resolve("free", []Profile{{
		ID: "free", BaseURL: "https://text.pollinations.ai/v1", Model: "openai-fast", Keyless: true,
	}})
	if err != nil {
		t.Fatalf("free: %v", err)
	}
	if !free.Public {
		t.Fatal("the free Pollinations profile must be public")
	}
}

func TestResolveEnforcesFreePause(t *testing.T) {
	resolved, err := Resolve(FreePresetID, []Profile{{
		ID: FreePresetID, BaseURL: "https://text.pollinations.ai/v1", Model: "openai-fast",
		MinIntervalSeconds: 1,
	}})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if resolved.MinInterval != 45*time.Second {
		t.Fatalf("interval = %s, want the vendor pause", resolved.MinInterval)
	}
}

func TestResolveErrors(t *testing.T) {
	if _, err := Resolve("", nil); err == nil {
		t.Fatal("expected an error for an empty provider list")
	}
	if _, err := Resolve("missing", []Profile{{ID: "default", BaseURL: "https://api.example.com/v1", Model: "m"}}); err == nil {
		t.Fatal("expected an error for an unknown active provider")
	}
	if _, err := Resolve("a", []Profile{{ID: "a", BaseURL: "http://api.example.com/v1", Model: "m"}}); err == nil ||
		!strings.Contains(err.Error(), "https") {
		t.Fatalf("http error = %v", err)
	}
	if _, err := Resolve("a", []Profile{{ID: "a", BaseURL: "http://127.0.0.1:11434/v1", Model: "m"}}); err != nil {
		t.Fatalf("loopback must be allowed: %v", err)
	}
	if _, err := Resolve("a", []Profile{{ID: "a", BaseURL: "https://api.example.com/v1", Model: " "}}); err == nil ||
		!strings.Contains(err.Error(), "модель") {
		t.Fatalf("model error = %v", err)
	}
}

func TestValidate(t *testing.T) {
	valid := func() []Profile {
		return []Profile{{
			ID: "default", BaseURL: "https://api.example.com/v1", Model: "m",
		}}
	}
	if err := Validate(valid(), "default"); err != nil {
		t.Fatalf("valid config: %v", err)
	}

	cases := []struct {
		name     string
		profiles []Profile
		active   string
		want     string
	}{
		{"empty", nil, "", "providers"},
		{"empty id", []Profile{{BaseURL: "https://api.example.com/v1", Model: "m"}}, "default", "id"},
		{"bad id", []Profile{{ID: "Bad ID", BaseURL: "https://api.example.com/v1", Model: "m"}}, "default", "id"},
		{"duplicate id", []Profile{
			{ID: "a", BaseURL: "https://api.example.com/v1", Model: "m"},
			{ID: "a", BaseURL: "https://api.example.com/v2", Model: "m"},
		}, "a", "повторяется"},
		{"too many", []Profile{
			{ID: "a", BaseURL: "https://api.example.com/1", Model: "m"},
			{ID: "b", BaseURL: "https://api.example.com/2", Model: "m"},
			{ID: "c", BaseURL: "https://api.example.com/3", Model: "m"},
			{ID: "d", BaseURL: "https://api.example.com/4", Model: "m"},
			{ID: "e", BaseURL: "https://api.example.com/5", Model: "m"},
			{ID: "f", BaseURL: "https://api.example.com/6", Model: "m"},
		}, "a", "не больше"},
		{"unknown active", valid(), "other", "active"},
		{"empty active", valid(), "", "active"},
		{"negative tokens", []Profile{{ID: "a", BaseURL: "https://api.example.com/v1", Model: "m", MaxTokens: -1}}, "a", "max_tokens"},
		{"tiny tokens", []Profile{{ID: "a", BaseURL: "https://api.example.com/v1", Model: "m", MaxTokens: 1}}, "a", "max_tokens"},
		{"negative batch", []Profile{{ID: "a", BaseURL: "https://api.example.com/v1", Model: "m", BatchSize: -1}}, "a", "batch_size"},
		{"negative interval", []Profile{{ID: "a", BaseURL: "https://api.example.com/v1", Model: "m", MinIntervalSeconds: -1}}, "a", "min_interval_seconds"},
		{"empty url", []Profile{{ID: "a", Model: "m"}}, "a", "адрес"},
		{"fragment", []Profile{{ID: "a", BaseURL: "https://api.example.com/v1#x", Model: "m"}}, "a", "fragment"},
		{"userinfo", []Profile{{ID: "a", BaseURL: "https://user:pass@api.example.com/v1", Model: "m"}}, "a", "логин"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			err := Validate(testCase.profiles, testCase.active)
			if err == nil {
				t.Fatalf("Validate() = nil, want an error containing %q", testCase.want)
			}
			if !strings.Contains(err.Error(), testCase.want) {
				t.Fatalf("Validate() = %q, want %q", err, testCase.want)
			}
		})
	}
}

func TestSlugIDAndUniqueID(t *testing.T) {
	cases := map[string]string{
		"OpenCode Go":     "opencode-go",
		"  My API  ":      "my-api",
		"Основной":        "provider",
		"a/b":             "a-b",
		"Already_Safe-12": "already_safe-12",
	}
	for input, want := range cases {
		if got := SlugID(input); got != want {
			t.Errorf("SlugID(%q) = %q, want %q", input, got, want)
		}
	}
	profiles := []Profile{{ID: "free"}, {ID: "free-2"}, {ID: "opencode"}}
	if got := UniqueID("free", "x", profiles); got != "free-3" {
		t.Fatalf("UniqueID(free) = %q", got)
	}
	if got := UniqueID("", "OpenCode", profiles); got != "opencode-2" {
		t.Fatalf("UniqueID(empty) = %q", got)
	}
	if got := UniqueID("fresh", "x", profiles); got != "fresh" {
		t.Fatalf("UniqueID(fresh) = %q", got)
	}
}

func TestApplyDefaultsIsIdempotent(t *testing.T) {
	profile := ApplyDefaults(Profile{ID: FreePresetID, BaseURL: "https://text.pollinations.ai/v1", Model: "openai-fast"})
	again := ApplyDefaults(profile)
	if profile != again {
		t.Fatalf("not idempotent:\n first %+v\nsecond %+v", profile, again)
	}
}
