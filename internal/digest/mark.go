package digest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/timewindow"
)

// ErrStaleRevision means the digest changed between rendering and marking.
var ErrStaleRevision = errors.New("digest: digest changed during the request")

// MarkRequest selects cards to move into the processed journal.
type MarkRequest struct {
	// UIDs is the explicit selection sent by the page.
	UIDs []string
	// Revision guards against a digest rewritten after the page rendered.
	//
	// Zero disables the check, which keeps older callers working.
	Revision int
	// Window hides cards the user cannot see.
	Window timewindow.Window
}

// MarkManyRead moves the selected cards into the processed journal.
//
// The selection is intersected with the cards visible in window, so a stale
// page cannot mark mail hidden by the cutoff. Cards without a UID are skipped
// instead of failing the whole transaction. The operation is idempotent:
// repeating it reports Already and leaves the file untouched.
func (s *Service) MarkManyRead(ctx context.Context, paths Paths, req MarkRequest, historyLimit int) (MarkResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deps.Journal == nil {
		return MarkResult{}, errors.New("digest: journal is not configured")
	}
	currentDigest, err := readDigest(paths.DigestJSON)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return MarkResult{}, fmt.Errorf("digest: read digest: %w", err)
	}
	if req.Revision != 0 && req.Revision != currentDigest.Revision {
		return MarkResult{}, ErrStaleRevision
	}

	visible := filterWindow(currentDigest.Items, req.Window)
	byUID := make(map[string]domain.Item, len(visible))
	for _, item := range visible {
		if uid := strings.TrimSpace(item.UID); uid != "" {
			byUID[uid] = item
		}
	}
	seen, err := s.deps.Journal.SeenUIDs(ctx)
	if err != nil {
		return MarkResult{}, fmt.Errorf("digest: seen uids: %w", err)
	}

	selected := make([]domain.Item, 0, len(req.UIDs))
	dropSeen := make(map[string]bool, len(req.UIDs))
	visited := make(map[string]bool, len(req.UIDs))
	already, skipped := 0, 0
	for _, raw := range req.UIDs {
		uid := strings.TrimSpace(raw)
		if uid == "" || visited[uid] {
			continue
		}
		visited[uid] = true
		_, visibleUID := byUID[uid]
		if seen[uid] {
			already++
			// A card that is already in the journal must still disappear
			// from the digest: the user asked to clear it, and keeping it
			// on the page makes "Прочитать все" look broken.
			if visibleUID {
				dropSeen[uid] = true
			}
			continue
		}
		if !visibleUID {
			skipped++
			continue
		}
		selected = append(selected, byUID[uid])
	}
	result := MarkResult{
		Left:     len(visible),
		Already:  already,
		Skipped:  skipped,
		Revision: currentDigest.Revision,
	}
	if len(selected) == 0 && len(dropSeen) == 0 {
		return result, nil
	}

	marked := 0
	if len(selected) > 0 {
		entries := make([]domain.HistoryEntry, 0, len(selected))
		for _, item := range selected {
			entries = append(entries, item.ToHistory(s.deps.Now()))
		}
		marked, err = s.deps.Journal.AddProcessed(ctx, entries)
		if err != nil {
			return MarkResult{}, fmt.Errorf("digest: mark selected: %w", err)
		}
	}
	result.Marked = marked
	result.Already += len(selected) - marked

	drop := make(map[string]bool, len(selected)+len(dropSeen))
	for _, item := range selected {
		drop[item.UID] = true
	}
	for uid := range dropSeen {
		drop[uid] = true
	}
	remaining := make([]domain.Item, 0, len(currentDigest.Items))
	for _, item := range currentDigest.Items {
		if drop[item.UID] {
			continue
		}
		remaining = append(remaining, item)
	}
	history, err := s.history(ctx, s.deps.Journal, remaining)
	if err != nil {
		return MarkResult{}, err
	}
	if historyLimit > 0 && len(history) > historyLimit {
		history = history[:historyLimit]
	}
	currentDigest.Items = remaining
	currentDigest.History = history
	currentDigest.Total = len(remaining)
	currentDigest.Revision++
	currentDigest.Updated = s.deps.Now().UTC().Format(time.RFC3339)
	if len(remaining) == 0 {
		currentDigest.Scanned = 0
		currentDigest.Target = 0
		currentDigest.Note = ""
		currentDigest.Complete = true
	}
	view := filterWindow(remaining, req.Window)
	if err := s.write(ctx, currentDigest, view, history, RunOptions{
		Paths:  paths,
		Window: req.Window,
		Cutoff: req.Window.DisplayCutoff(),
	}, false); err != nil {
		return MarkResult{}, err
	}
	result.Left = len(remaining)
	result.Revision = currentDigest.Revision
	return result, nil
}

// MarkAllRead moves every stored card into the processed journal.
//
// Deprecated: the page marks an explicit selection through MarkManyRead. This
// wrapper stays for callers that intentionally clear the whole digest.
func (s *Service) MarkAllRead(ctx context.Context, paths Paths, historyLimit int) (MarkResult, error) {
	currentDigest, err := readDigest(paths.DigestJSON)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return MarkResult{}, fmt.Errorf("digest: read digest: %w", err)
	}
	uids := make([]string, 0, len(currentDigest.Items))
	for _, item := range currentDigest.Items {
		uids = append(uids, item.UID)
	}
	if len(uids) == 0 {
		return MarkResult{Already: 1}, nil
	}
	return s.MarkManyRead(ctx, paths, MarkRequest{UIDs: uids}, historyLimit)
}

// MarkRead moves one card into the processed journal and rewrites the digest.
// It is idempotent: a repeated call reports Already without duplicating a row.
func (s *Service) MarkRead(ctx context.Context, uid string, paths Paths, window timewindow.Window, historyLimit int) (MarkResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deps.Journal == nil {
		return MarkResult{}, errors.New("digest: journal is not configured")
	}
	currentDigest, err := readDigest(paths.DigestJSON)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return MarkResult{}, fmt.Errorf("digest: read digest: %w", err)
	}

	targetIndex := -1
	for i, item := range currentDigest.Items {
		if item.UID == uid {
			targetIndex = i
			break
		}
	}
	if targetIndex < 0 {
		if found, err := s.deps.Journal.Contains(ctx, uid); err != nil {
			return MarkResult{}, err
		} else if found {
			return MarkResult{Left: len(currentDigest.Items), Already: 1}, nil
		}
		return MarkResult{}, fmt.Errorf("digest: mark %s: %w", uid, os.ErrNotExist)
	}

	target := currentDigest.Items[targetIndex]
	if _, err := s.deps.Journal.MarkProcessed(ctx, target.ToHistory(s.deps.Now())); err != nil {
		return MarkResult{}, fmt.Errorf("digest: journal mark: %w", err)
	}

	remaining := append([]domain.Item{}, currentDigest.Items[:targetIndex]...)
	remaining = append(remaining, currentDigest.Items[targetIndex+1:]...)
	history, err := s.history(ctx, s.deps.Journal, remaining)
	if err != nil {
		return MarkResult{}, err
	}
	if historyLimit > 0 && len(history) > historyLimit {
		history = history[:historyLimit]
	}
	currentDigest.Items = remaining
	currentDigest.History = history
	currentDigest.Total = len(remaining)
	currentDigest.Revision++
	currentDigest.Updated = s.deps.Now().UTC().Format(time.RFC3339)
	view := filterWindow(remaining, window)
	if err := s.write(ctx, currentDigest, view, history, RunOptions{
		Paths:  paths,
		Window: window,
		Cutoff: window.DisplayCutoff(),
	}, false); err != nil {
		return MarkResult{}, err
	}
	return MarkResult{Left: len(remaining), Item: target}, nil
}
