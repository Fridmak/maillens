package digest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"time"

	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/journal"
)

func (s *Service) fetch(
	ctx context.Context, opts RunOptions, journalStore journal.Journal,
) ([]domain.Message, string, int, error) {
	if s.deps.Mailboxes == nil {
		return nil, "", 0, errors.New("digest: mailbox factory is not configured")
	}
	seenUIDs, err := journalStore.SeenUIDs(ctx)
	if err != nil {
		return nil, "", 0, fmt.Errorf("digest: seen uids: %w", err)
	}
	seenIDs, err := journalStore.SeenMessageIDs(ctx)
	if err != nil {
		return nil, "", 0, fmt.Errorf("digest: seen message ids: %w", err)
	}

	mailbox, err := s.deps.Mailboxes(ctx)
	if err != nil {
		return nil, "", 0, fmt.Errorf("digest: open mailbox: %w", err)
	}
	defer mailbox.Close()

	uidValidity, err := mailbox.SelectINBOX(ctx)
	if err != nil {
		return nil, "", 0, fmt.Errorf("digest: select inbox: %w", err)
	}
	since := opts.Since
	if window := opts.effectiveWindow(); window.Valid() {
		since = window.SearchFrom()
	}
	uids, err := mailbox.SearchUnseenSince(ctx, since)
	if err != nil {
		return nil, "", 0, fmt.Errorf("digest: search: %w", err)
	}
	// Newest first: UIDs grow with arrival order, and the per-run limit must
	// cover fresh mail before older backlog.
	sort.SliceStable(uids, func(i, j int) bool {
		left, leftErr := strconv.Atoi(uids[i])
		right, rightErr := strconv.Atoi(uids[j])
		if leftErr == nil && rightErr == nil {
			return left > right
		}
		return uids[i] > uids[j]
	})

	candidates := 0
	for _, uid := range uids {
		if !seenUIDs[uid] {
			candidates++
		}
	}

	var messages []domain.Message
	local := make(map[string]bool)
	for _, uid := range uids {
		if len(messages) >= opts.Limit {
			break
		}
		if seenUIDs[uid] || local[uid] {
			continue
		}
		message, err := mailbox.Fetch(ctx, uid)
		if err != nil {
			s.deps.Logger(fmt.Sprintf("digest: skip uid %s: %v", uid, err))
			continue
		}
		if message.MessageID != "" && seenIDs[message.MessageID] {
			continue
		}
		if message.MessageID != "" {
			seenIDs[message.MessageID] = true
		}
		local[uid] = true
		messages = append(messages, message)
	}
	return messages, uidValidity, candidates, nil
}

func (s *Service) history(
	ctx context.Context, journalStore journal.Journal, items []domain.Item,
) ([]domain.HistoryEntry, error) {
	entries, err := journalStore.History(ctx, historyQueryLimit)
	if err != nil {
		return nil, fmt.Errorf("digest: history: %w", err)
	}
	uids := make(map[string]bool, len(items))
	ids := make(map[string]bool, len(items))
	for _, item := range items {
		if item.UID != "" {
			uids[item.UID] = true
		}
		if item.MessageID != "" {
			ids[item.MessageID] = true
		}
	}
	filtered := make([]domain.HistoryEntry, 0, len(entries))
	for _, entry := range entries {
		if uids[entry.UID] || (entry.MessageID != "" && ids[entry.MessageID]) {
			continue
		}
		filtered = append(filtered, entry)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		return filtered[i].Processed > filtered[j].Processed
	})
	if len(filtered) > 15 {
		filtered = filtered[:15]
	}
	return filtered, nil
}

func (s *Service) write(
	ctx context.Context, digest domain.Digest, visible []domain.Item,
	history []domain.HistoryEntry, opts RunOptions, dryRun bool,
) error {
	loaded := digest
	loaded.Items = visible
	loaded.History = history
	loaded.Total = len(visible)
	html := ""
	if s.deps.Renderer != nil {
		html = s.deps.Renderer(loaded, history)
	}
	jsonPath, htmlPath, mdPath := digestFilePaths(opts.Paths, dryRun)
	if err := writeJSON(jsonPath, digest); err != nil {
		return err
	}
	if html != "" {
		if err := writeFile(htmlPath, []byte(html)); err != nil {
			return err
		}
	}
	if err := writeFile(mdPath, []byte(renderMarkdown(visible, history))); err != nil {
		return err
	}
	return nil
}

func (s *Service) modeLabel(source string, opts RunOptions, localOnly bool) string {
	if opts.DryRun {
		return "пробный запуск, без модели"
	}
	if source == "llm" {
		return "модель " + opts.ModelLabel
	}
	return "локальный режим, без модели"
}

func (s *Service) dailyCount(path string) (int, error) {
	if path == "" {
		return 0, nil
	}
	payload, err := os.ReadFile(path) // #nosec G304 -- operator-configured usage path
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("digest: read usage: %w", err)
	}
	var usage struct {
		Daily struct {
			Date   string `json:"date"`
			Emails int    `json:"emails"`
		} `json:"daily"`
	}
	if err := json.Unmarshal(payload, &usage); err != nil {
		s.deps.Logger(fmt.Sprintf("digest: usage.json is broken, counting from zero: %v", err))
		return 0, nil
	}
	if usage.Daily.Date != s.deps.Now().Format("2006-01-02") {
		return 0, nil
	}
	return usage.Daily.Emails, nil
}

func (s *Service) recordUsage(paths Paths, count int, source, model string, tokens int, cost float64) error {
	if paths.UsageJSON == "" {
		return nil
	}
	now := s.deps.Now()
	usage := map[string]any{
		"last_run": now.Format(time.RFC3339),
		"daily": map[string]any{
			"date":   now.Format("2006-01-02"),
			"emails": s.mustDaily(paths.UsageJSON) + count,
			"tokens": tokens,
			"cost":   cost,
		},
	}
	payload, err := json.MarshalIndent(usage, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFile(paths.UsageJSON, payload); err != nil {
		return fmt.Errorf("digest: write usage: %w", err)
	}
	if paths.UsageLog != "" {
		line, _ := json.Marshal(map[string]any{
			"time":     now.Format(time.RFC3339),
			"model":    model,
			"messages": count,
			"source":   source,
			"tokens":   tokens,
			"cost":     cost,
		})
		file, err := os.OpenFile(paths.UsageLog, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = file.Write(append(line, '\n'))
			_ = file.Close()
		}
	}
	return nil
}

func (s *Service) mustDaily(path string) int {
	count, _ := s.dailyCount(path)
	return count
}
