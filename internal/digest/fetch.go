package digest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/journal"
	"github.com/Fridmak/maillens/internal/timewindow"
)

// fetch opens the mailbox, synchronizes UIDVALIDITY and returns unprocessed
// messages together with the number of letters still waiting for the next run.
// The caller passes the window already resolved from the injected clock, so the
// IMAP search and the local filter cannot disagree about the lower bound.
//
// UIDVALIDITY is checked before seen UIDs are loaded: after a change the old
// UIDs describe different messages, so the UID reset must happen before
// filtering. Message-ID deduplication is kept by the journal across the reset,
// so a letter the user marked as read does not return under its new UID. The
// digest file is discarded immediately after the reset as well: it still holds
// cards from the previous UID space, and a failure before the next write must
// not let a later run merge them into the new digest.
//
// pending counts only letters the next run can still act on: already seen
// UIDs and Message-ID duplicates are excluded, a successful fetch is excluded
// even when the window hides the card, while a failed fetch and a letter
// beyond the per-run limit stay pending because they were not handled.
func (s *Service) fetch(
	ctx context.Context, opts RunOptions, journalStore journal.Journal, window timewindow.Window,
) (messages []domain.Message, uidValidity string, pending int, validityChanged bool, err error) {
	if err := ctx.Err(); err != nil {
		return nil, "", 0, false, err
	}
	if s.deps.Mailboxes == nil {
		return nil, "", 0, false, errors.New("digest: mailbox factory is not configured")
	}
	storedValidity, err := journalStore.UIDValidity(ctx)
	if err != nil {
		return nil, "", 0, false, fmt.Errorf("digest: read uidvalidity: %w", err)
	}

	mailbox, err := s.deps.Mailboxes(ctx)
	if err != nil {
		return nil, "", 0, false, fmt.Errorf("digest: open mailbox: %w", err)
	}
	defer mailbox.Close()

	uidValidity, err = mailbox.SelectINBOX(ctx)
	if err != nil {
		return nil, "", 0, false, fmt.Errorf("digest: select inbox: %w", err)
	}
	validityChanged = storedValidity != "" && uidValidity != "" && storedValidity != uidValidity
	if uidValidity != "" && !opts.DryRun {
		if validityChanged {
			if err := journalStore.Reset(ctx); err != nil {
				return nil, "", 0, false, fmt.Errorf("digest: reset journal: %w", err)
			}
			// The cards on disk belong to the old UID space. Drop them before
			// any search so a failed run cannot leave them for the next run,
			// which would no longer see the validity change and would merge
			// stale cards into the new digest.
			if err := s.invalidateDigest(opts.Paths.DigestJSON); err != nil {
				return nil, "", 0, false, err
			}
		}
		if err := journalStore.SetUIDValidity(ctx, uidValidity); err != nil {
			return nil, "", 0, false, fmt.Errorf("digest: store uidvalidity: %w", err)
		}
	}

	seenUIDs, err := journalStore.SeenUIDs(ctx)
	if err != nil {
		return nil, "", 0, false, fmt.Errorf("digest: seen uids: %w", err)
	}
	seenIDs, err := journalStore.SeenMessageIDs(ctx)
	if err != nil {
		return nil, "", 0, false, fmt.Errorf("digest: seen message ids: %w", err)
	}
	seenIDs = canonicalMessageIDs(seenIDs)

	since := opts.Since
	if window.Valid() {
		since = window.SearchFrom()
	}
	uids, err := mailbox.SearchUnseenSince(ctx, since)
	if err != nil {
		return nil, "", 0, false, fmt.Errorf("digest: search: %w", err)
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

	local := make(map[string]bool)
	for _, uid := range uids {
		if seenUIDs[uid] || local[uid] {
			continue
		}
		if len(messages) >= opts.Limit {
			pending++
			continue
		}
		message, err := mailbox.Fetch(ctx, uid)
		if err != nil {
			s.deps.Logger(fmt.Sprintf("digest: skip uid %s: %v", uid, err))
			// A failed fetch is not handled mail: the next run must retry it.
			pending++
			continue
		}
		messageID := journal.NormalizeMessageID(message.MessageID)
		if messageID != "" && seenIDs[messageID] {
			// The same letter is already journaled or marked; it is not
			// waiting for anything.
			continue
		}
		if messageID != "" {
			seenIDs[messageID] = true
		}
		local[uid] = true
		messages = append(messages, message)
	}
	return messages, uidValidity, pending, validityChanged, nil
}

// canonicalMessageIDs maps a journal Message-ID set into its canonical form.
//
// The store already returns canonical values, but the interface does not
// require it: a fake journal or a legacy implementation may still hold "<id>".
// Canonicalizing here keeps the fetch comparison independent of that detail.
func canonicalMessageIDs(ids map[string]bool) map[string]bool {
	result := make(map[string]bool, len(ids))
	for id := range ids {
		if canonical := journal.NormalizeMessageID(id); canonical != "" {
			result[canonical] = true
		}
	}
	return result
}

// invalidateDigest removes the digest written under the previous UIDVALIDITY.
//
// Deleting the file is deliberate: the journal reset already removed the
// records those cards describe, so keeping them could only reseed the next
// digest with misnumbered mail.
func (s *Service) invalidateDigest(path string) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("digest: discard stale digest: %w", err)
	}
	return nil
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

// write stores the digest files. A canceled context aborts before the first
// file is replaced, so an interrupted run cannot publish partial results.
func (s *Service) write(
	ctx context.Context, digest domain.Digest, visible []domain.Item,
	history []domain.HistoryEntry, opts RunOptions, dryRun bool,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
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
