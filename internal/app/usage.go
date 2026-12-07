package app

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"time"

	"github.com/Fridmak/maillens/internal/httpapi"
	"github.com/Fridmak/maillens/internal/llmprovider"
)

// usageEntry is one line of usage.log.
//
// The log is deliberately append-only and free of message contents: only the
// model, counts and timing are stored, so usage can be summed without reading
// the journal or the prompts.
type usageEntry struct {
	// At is the parsed local time of the run.
	At time.Time
	// Model is the model identifier used for the run.
	Model string
	// Messages is the number of letters sent to the model.
	Messages int
	// Tokens is the number of completion tokens reported by the provider.
	Tokens int
	// Cost is the provider-reported cost, when available.
	Cost float64
}

// UsageStatus returns the shared daily model usage for the redesigned pages.
//
// The daily token budget belongs to the process, not to one mailbox, so the
// result sums every account's usage.log. Files that are missing or contain a
// broken line are skipped rather than failing the settings page: usage is
// informative, and a damaged log must not hide the rest of the configuration.
func (a *App) UsageStatus() httpapi.UsageStatus {
	cfg := a.configSnapshot()
	now := a.now().In(a.location)
	date := now.Format("2006-01-02")

	var entries, activeEntries []usageEntry
	for _, runtime := range a.runtimeSnapshot() {
		accountEntries := readUsageLog(runtime.paths.UsageLog)
		entries = append(entries, accountEntries...)
		if runtime.id == cfg.ActiveAccount {
			activeEntries = append(activeEntries, accountEntries...)
		}
	}

	status := summarizeUsage(entries, cfg.LLM.Providers, cfg.LLM.Active, cfg.DailyTokenLimit, date, a.location)
	status.Quota = a.QuotaStatus()
	status.LastRun = latestUsageRun(activeEntries, a.location)
	delay := a.NextRunDelayFor(cfg.ActiveAccount)
	switch {
	case delay < 0:
		status.NextRunSeconds = -1
	case delay == 0:
		status.NextRunSeconds = 0
	default:
		status.NextRunSeconds = int64(math.Ceil(delay.Seconds()))
	}
	return status
}

// summarizeUsage builds the page view from parsed usage.log entries.
//
// Entries before date are ignored for Today but still count for LastRun. The
// provider list keeps the configured order and appends models that are no
// longer configured, so a removed profile cannot make its past usage vanish.
func summarizeUsage(entries []usageEntry, providers []llmprovider.Profile, activeID string, limit int, date string, location *time.Location) httpapi.UsageStatus {
	if location == nil {
		location = time.Local
	}
	status := httpapi.UsageStatus{
		Today:   httpapi.UsageToday{Date: date},
		Limits:  httpapi.UsageLimits{Tokens: limit},
		LastRun: nil,
	}

	byModel := make(map[string]*httpapi.UsageProvider)
	var order []string
	for index := range entries {
		entry := &entries[index]
		at := entry.At.In(location)
		if status.LastRun == nil || entry.At.After(mustParseUsageTime(status.LastRun.Time)) {
			status.LastRun = &httpapi.UsageLastRun{
				Time:   at.Format(time.RFC3339),
				Tokens: entry.Tokens,
				Model:  entry.Model,
			}
		}
		if at.Format("2006-01-02") != date {
			continue
		}
		status.Today.Tokens += entry.Tokens
		status.Today.Emails += entry.Messages
		status.Today.Runs++
		status.Today.Cost += entry.Cost

		model := strings.TrimSpace(entry.Model)
		if model == "" {
			model = "unknown"
		}
		if _, ok := byModel[model]; !ok {
			byModel[model] = &httpapi.UsageProvider{Model: model}
			order = append(order, model)
		}
		byModel[model].Tokens += entry.Tokens
		byModel[model].Runs++
	}

	configured := make(map[string]bool, len(providers))
	assigned := make(map[string]bool, len(providers))
	for _, profile := range providers {
		configured[profile.Model] = true
		usage := &httpapi.UsageProvider{Model: profile.Model}
		if !assigned[profile.Model] {
			if shared, ok := byModel[profile.Model]; ok {
				usage = shared
				assigned[profile.Model] = true
			}
		}
		usage.ID = profile.ID
		usage.Name = profile.Name
		usage.Active = profile.ID == activeID
		status.Providers = append(status.Providers, *usage)
	}
	for _, model := range order {
		if configured[model] {
			continue
		}
		usage := byModel[model]
		usage.Name = model
		status.Providers = append(status.Providers, *usage)
	}

	if limit > 0 && status.Today.Tokens > 0 {
		status.Limits.TokenPercent = math.Round(float64(status.Today.Tokens)*1000/float64(limit)) / 10
	}
	return status
}

// latestUsageRun returns the newest entry for one mailbox.
//
// The sidebar and the check page describe the active mailbox, so the latest
// run must not leak in from another account with a newer timestamp.
func latestUsageRun(entries []usageEntry, location *time.Location) *httpapi.UsageLastRun {
	if location == nil {
		location = time.Local
	}
	var latest *usageEntry
	for index := range entries {
		entry := &entries[index]
		if latest == nil || entry.At.After(latest.At) {
			latest = entry
		}
	}
	if latest == nil {
		return nil
	}
	return &httpapi.UsageLastRun{
		Time:   latest.At.In(location).Format(time.RFC3339),
		Tokens: latest.Tokens,
		Model:  latest.Model,
	}
}

// mustParseUsageTime parses the RFC3339 value stored in LastRun.
//
// The value is produced by this package, so a parse failure means the entry is
// malformed; the zero time keeps the newest valid entry.
func mustParseUsageTime(value string) time.Time {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}
	}
	return parsed
}

// readUsageLog parses usage.log, ignoring missing files and broken lines.
func readUsageLog(path string) []usageEntry {
	payload, err := os.ReadFile(path) // #nosec G304 -- path comes from the account data directory
	if err != nil {
		return nil
	}
	var entries []usageEntry
	for _, line := range strings.Split(string(payload), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var raw struct {
			Time     string  `json:"time"`
			Model    string  `json:"model"`
			Messages int     `json:"messages"`
			Tokens   int     `json:"tokens"`
			Cost     float64 `json:"cost"`
		}
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			continue
		}
		moment, err := time.Parse(time.RFC3339, raw.Time)
		if err != nil {
			continue
		}
		entries = append(entries, usageEntry{
			At:       moment,
			Model:    raw.Model,
			Messages: raw.Messages,
			Tokens:   raw.Tokens,
			Cost:     raw.Cost,
		})
	}
	return entries
}
