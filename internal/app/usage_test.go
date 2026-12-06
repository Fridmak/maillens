package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/llmprovider"
)

func TestSummarizeUsageSumsTodayAndKeepsLastRun(t *testing.T) {
	today := "2026-12-07"
	entries := []usageEntry{
		{At: time.Date(2026, 12, 7, 8, 12, 0, 0, time.UTC), Model: "openai-fast", Messages: 6, Tokens: 2140, Cost: 0},
		{At: time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC), Model: "openai-fast", Messages: 5, Tokens: 800, Cost: 0},
		{At: time.Date(2026, 12, 6, 20, 0, 0, 0, time.UTC), Model: "deepseek-v4.1-flash", Messages: 8, Tokens: 500, Cost: 0.01},
	}
	providers := []llmprovider.Profile{
		{ID: "free", Name: "Бесплатный (Pollinations)", Model: "openai-fast"},
		{ID: "default", Name: "OpenCode", Model: "deepseek-v4.1-flash"},
	}

	status := summarizeUsage(entries, providers, "free", 95000, today, time.UTC)

	if status.Today.Date != today {
		t.Fatalf("date = %q", status.Today.Date)
	}
	if status.Today.Tokens != 2940 || status.Today.Emails != 11 || status.Today.Runs != 2 {
		t.Fatalf("today = %+v", status.Today)
	}
	if status.Limits.TokenPercent != 3.1 {
		t.Fatalf("token percent = %v, want 3.1", status.Limits.TokenPercent)
	}
	if status.LastRun == nil || status.LastRun.Model != "openai-fast" || status.LastRun.Tokens != 800 {
		t.Fatalf("last run = %+v", status.LastRun)
	}
	if len(status.Providers) != 2 {
		t.Fatalf("providers = %+v", status.Providers)
	}
	if status.Providers[0].Tokens != 2940 || status.Providers[0].Runs != 2 || !status.Providers[0].Active {
		t.Fatalf("free provider = %+v", status.Providers[0])
	}
	if status.Providers[1].Tokens != 0 || status.Providers[1].Runs != 0 || status.Providers[1].Active {
		t.Fatalf("opencode provider = %+v", status.Providers[1])
	}
}

func TestSummarizeUsageKeepsUnknownModels(t *testing.T) {
	status := summarizeUsage([]usageEntry{{
		At:     time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC),
		Model:  "removed-model",
		Tokens: 42,
	}}, nil, "", 0, "2026-12-07", time.UTC)

	if len(status.Providers) != 1 || status.Providers[0].Name != "removed-model" || status.Providers[0].Tokens != 42 {
		t.Fatalf("providers = %+v", status.Providers)
	}
	if status.Limits.TokenPercent != 0 {
		t.Fatalf("percent without a limit = %v", status.Limits.TokenPercent)
	}
}

func TestReadUsageLogSkipsBrokenLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.log")
	payload := `{"time":"2026-12-07T08:12:04Z","model":"openai-fast","messages":5,"tokens":100}
not json
{"time":"2026-12-07T09:12:04Z","model":"openai-fast","messages":6,"tokens":200}
`
	if err := os.WriteFile(path, []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	entries := readUsageLog(path)
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	if entries[0].Tokens != 100 || entries[1].Messages != 6 {
		t.Fatalf("entries = %+v", entries)
	}
}
