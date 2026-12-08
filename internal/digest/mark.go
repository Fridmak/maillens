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

// ErrStaleUIDValidity means the digest was built for a previous mailbox
// UIDVALIDITY, so its cards describe messages the journal no longer tracks.
var ErrStaleUIDValidity = errors.New("digest: digest belongs to a previous uidvalidity")

// ensureCurrentUIDValidity rejects a digest produced under a different
// UIDVALIDITY than the one the journal currently tracks.
//
// A non-empty journal value is authoritative: a digest with a different value,
// including an empty legacy one, describes cards the journal cannot place in
// the current UID space and is rejected. An empty journal value means no run
// has stored a validity yet, so there is nothing to compare and marking stays
// allowed. The service mutex serializes this check with Run, which is what
// makes the comparison stable.
func (s *Service) ensureCurrentUIDValidity(ctx context.Context, digest domain.Digest) error {
	journalValidity, err := s.deps.Journal.UIDValidity(ctx)
	if err != nil {
		return fmt.Errorf("digest: read uidvalidity: %w", err)
	}
	if journalValidity != "" && digest.UIDValidity != journalValidity {
		return fmt.Errorf("%w: digest %q, journal %q",
			ErrStaleUIDValidity, digest.UIDValidity, journalValidity)
	}
	return nil
}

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
// instead of failing the whole transaction. A digest produced under a previous
// UIDVALIDITY is rejected with ErrStaleUIDValidity, because its UIDs may now
// belong to different messages. The operation is idempotent: repeating it
// reports Already and leaves the file untouched.
func (s *Service) MarkManyRead(ctx context.Context, paths Paths, req MarkRequest, historyLimit int) (MarkResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.markSelected(ctx, paths, req, historyLimit, false)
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
//
// It follows the same path as MarkManyRead: the revision and the window are
// checked, already processed cards still disappear from the page, and the
// result carries the marked card so the caller can show its subject. The
// request must contain exactly one UID.
func (s *Service) MarkRead(ctx context.Context, paths Paths, req MarkRequest, historyLimit int) (MarkResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	uids := normalizeUIDs(req.UIDs)
	if len(uids) != 1 {
		return MarkResult{}, fmt.Errorf("digest: mark one: exactly one uid is required, got %d", len(uids))
	}
	req.UIDs = uids
	return s.markSelected(ctx, paths, req, historyLimit, true)
}

// normalizeUIDs trims duplicates and empty values while preserving order.
func normalizeUIDs(raw []string) []string {
	seen := make(map[string]bool, len(raw))
	uids := make([]string, 0, len(raw))
	for _, value := range raw {
		uid := strings.TrimSpace(value)
		if uid == "" || seen[uid] {
			continue
		}
		seen[uid] = true
		uids = append(uids, uid)
	}
	return uids
}

// markSelected performs the shared mark-as-read transaction.
//
// The caller must hold the service mutex. single selects the MarkRead shape of
// the result and requires one UID.
func (s *Service) markSelected(ctx context.Context, paths Paths, req MarkRequest, historyLimit int, single bool) (MarkResult, error) {
	if s.deps.Journal == nil {
		return MarkResult{}, errors.New("digest: journal is not configured")
	}
	currentDigest, err := readDigest(paths.DigestJSON)
	missingDigest := errors.Is(err, os.ErrNotExist)
	if err != nil && !missingDigest {
		return MarkResult{}, fmt.Errorf("digest: read digest: %w", err)
	}
	if req.Revision != 0 && req.Revision != currentDigest.Revision {
		return MarkResult{}, ErrStaleRevision
	}
	if !missingDigest {
		if err := s.ensureCurrentUIDValidity(ctx, currentDigest); err != nil {
			return MarkResult{}, err
		}
	}

	visible := filterWindow(currentDigest.Items, req.Window)
	byUID := make(map[string]domain.Item, len(visible))
	for _, item := range visible {
		if uid := strings.TrimSpace(item.UID); uid != "" {
			byUID[uid] = item
		}
	}
	stored := make(map[string]bool, len(currentDigest.Items))
	for _, item := range currentDigest.Items {
		if uid := strings.TrimSpace(item.UID); uid != "" {
			stored[uid] = true
		}
	}
	seen, err := s.deps.Journal.SeenUIDs(ctx)
	if err != nil {
		return MarkResult{}, fmt.Errorf("digest: seen uids: %w", err)
	}

	selected := make([]domain.Item, 0, len(req.UIDs))
	known := make([]domain.Item, 0, len(req.UIDs))
	dropSeen := make(map[string]bool, len(req.UIDs))
	visited := make(map[string]bool, len(req.UIDs))
	already, skipped := 0, 0
	var target domain.Item
	hidden := false
	for _, raw := range req.UIDs {
		uid := strings.TrimSpace(raw)
		if uid == "" || visited[uid] {
			continue
		}
		visited[uid] = true
		item, visibleUID := byUID[uid]
		if visibleUID {
			target = item
		}
		if seen[uid] {
			already++
			// A card that is already in the journal must still disappear
			// from the digest: the user asked to clear it, and keeping it
			// on the page makes "Прочитать все" look broken. It must also
			// enter the durable mark table now: the run that journaled it
			// did not, so a UID reset would otherwise bring it back.
			if visibleUID {
				dropSeen[uid] = true
				known = append(known, item)
			}
			continue
		}
		if !visibleUID {
			skipped++
			if stored[uid] {
				hidden = true
			}
			continue
		}
		selected = append(selected, item)
	}
	result := MarkResult{
		Left:     len(visible),
		Already:  already,
		Skipped:  skipped,
		Revision: currentDigest.Revision,
	}
	if single {
		result.Item = target
	}
	if len(selected) == 0 && len(dropSeen) == 0 {
		if single && !hidden && skipped > 0 && already == 0 {
			return MarkResult{}, fmt.Errorf("digest: mark %s: %w", req.UIDs[0], os.ErrNotExist)
		}
		return result, nil
	}

	marked := 0
	if len(selected) > 0 || len(known) > 0 {
		entries := make([]domain.HistoryEntry, 0, len(selected)+len(known))
		for _, item := range selected {
			entries = append(entries, item.ToHistory(s.deps.Now()))
		}
		for _, item := range known {
			entries = append(entries, item.ToHistory(s.deps.Now()))
		}
		marked, err = s.deps.Journal.AddMarked(ctx, entries)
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
