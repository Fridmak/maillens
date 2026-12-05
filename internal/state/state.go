// Package state stores the journal of processed messages in state.json.
//
// The journal answers two questions: which messages were already shown, and
// which IMAP UIDVALIDITY the stored UIDs belong to. Entries are deduplicated
// by UID and by Message-ID so a mailbox reset or a duplicated fetch cannot
// make the digest repeat the same letter.
package state

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Fridmak/maillens/internal/domain"
)

// MaxEntries is the number of newest processed messages kept on disk.
// Older entries are dropped when the journal grows past this limit.
const MaxEntries = 5000

// Store persists a domain.State in a JSON file at Path.
//
// A Store is a plain value with no cached state: every Load reads the file and
// every Save replaces it atomically, so two processes never share memory.
type Store struct {
	// Path is the state.json location.
	Path string
}

// Load reads the processed-message journal.
//
// A missing file is a normal first run and yields an empty state with no
// error. An empty or whitespace-only file is treated the same way. Malformed
// JSON returns a wrapped parse error instead of silently dropping history.
// Load keeps entries as written; Save applies deduplication and the limit.
func (s *Store) Load() (domain.State, error) {
	empty := domain.State{Seen: []domain.HistoryEntry{}}
	if strings.TrimSpace(s.Path) == "" {
		return empty, errors.New("state: path is empty")
	}
	data, err := os.ReadFile(s.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return empty, nil
		}
		return empty, fmt.Errorf("state: read %q: %w", s.Path, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return empty, nil
	}
	var loaded domain.State
	if err := json.Unmarshal(data, &loaded); err != nil {
		return empty, fmt.Errorf("state: parse %q: %w", s.Path, err)
	}
	if loaded.Seen == nil {
		loaded.Seen = []domain.HistoryEntry{}
	}
	return loaded, nil
}

// Save writes the journal atomically.
//
// Before writing, entries with an empty UID are dropped, duplicates are
// resolved by UID and then by non-empty Message-ID (the last entry wins), the
// result is sorted by Processed and only the newest MaxEntries are kept. The
// file is written to a temporary sibling and renamed into place.
func (s *Store) Save(st domain.State) error {
	if strings.TrimSpace(s.Path) == "" {
		return errors.New("state: path is empty")
	}
	payload := domain.State{
		UIDValidity: st.UIDValidity,
		Seen:        normalize(st.Seen),
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Errorf("state: encode: %w", err)
	}
	data = append(data, '\n')
	if err := writeFileAtomic(s.Path, data); err != nil {
		return fmt.Errorf("state: save %q: %w", s.Path, err)
	}
	return nil
}

// AddProcessed returns a new state with entries appended.
//
// The input state is not modified. The result goes through the same
// deduplication, sorting and MaxEntries limit as Save, so a caller can append
// a whole batch and persist it without extra cleanup.
func AddProcessed(st domain.State, entries []domain.HistoryEntry) domain.State {
	combined := make([]domain.HistoryEntry, 0, len(st.Seen)+len(entries))
	combined = append(combined, st.Seen...)
	combined = append(combined, entries...)
	return domain.State{
		UIDValidity: st.UIDValidity,
		Seen:        normalize(combined),
	}
}

// MarkProcessed returns a new state with entry recorded once.
//
// If an entry with the same UID or the same non-empty Message-ID already
// exists, no duplicate is added; empty Summary, Action and Link fields of the
// existing record are filled from entry. That makes a repeated mark after a
// partial run harmless. An entry with an empty UID is not stored because the
// journal is keyed by UID; the state is still returned normalized.
func MarkProcessed(st domain.State, entry domain.HistoryEntry) domain.State {
	entry.UID = strings.TrimSpace(entry.UID)
	entry.MessageID = strings.TrimSpace(entry.MessageID)

	seen := make([]domain.HistoryEntry, len(st.Seen))
	copy(seen, st.Seen)

	if entry.UID != "" {
		for i := range seen {
			if strings.TrimSpace(seen[i].UID) != entry.UID {
				continue
			}
			fillMissing(&seen[i], entry)
			return domain.State{UIDValidity: st.UIDValidity, Seen: normalize(seen)}
		}
	}
	if entry.MessageID != "" {
		for i := range seen {
			if strings.TrimSpace(seen[i].MessageID) != entry.MessageID {
				continue
			}
			fillMissing(&seen[i], entry)
			return domain.State{UIDValidity: st.UIDValidity, Seen: normalize(seen)}
		}
	}
	seen = append(seen, entry)
	return domain.State{UIDValidity: st.UIDValidity, Seen: normalize(seen)}
}

// Contains reports whether the journal has an entry with the given UID.
// An empty UID always returns false.
func Contains(st domain.State, uid string) bool {
	uid = strings.TrimSpace(uid)
	if uid == "" {
		return false
	}
	for _, entry := range st.Seen {
		if strings.TrimSpace(entry.UID) == uid {
			return true
		}
	}
	return false
}

// UIDValidityMismatch reports whether stored and actual UIDVALIDITY values
// prove that the mailbox was rebuilt.
//
// The check is deliberately conservative: it returns true only when both
// values are non-empty and differ. An empty stored value means the journal was
// written before UIDVALIDITY was tracked, and an empty actual value means the
// server did not report one; neither is evidence of a reset.
func UIDValidityMismatch(st domain.State, actual string) bool {
	stored := strings.TrimSpace(st.UIDValidity)
	actual = strings.TrimSpace(actual)
	return stored != "" && actual != "" && stored != actual
}

// normalize drops entries without a UID, resolves duplicates and applies the
// size limit. The returned slice is always non-nil and sorted by Processed in
// ascending order. The sort is lexicographic to match the Python version, so
// timestamps should be stored in UTC to keep chronological order.
func normalize(entries []domain.HistoryEntry) []domain.HistoryEntry {
	byUID := make(map[string]domain.HistoryEntry, len(entries))
	uidOrder := make([]string, 0, len(entries))
	for _, entry := range entries {
		uid := strings.TrimSpace(entry.UID)
		if uid == "" {
			continue
		}
		entry.UID = uid
		if _, exists := byUID[uid]; !exists {
			uidOrder = append(uidOrder, uid)
		}
		byUID[uid] = entry
	}

	unique := make([]domain.HistoryEntry, 0, len(uidOrder))
	for _, uid := range uidOrder {
		unique = append(unique, byUID[uid])
	}
	sortByProcessed(unique)

	byMessageID := make(map[string]domain.HistoryEntry, len(unique))
	messageIDOrder := make([]string, 0, len(unique))
	withoutMessageID := make([]domain.HistoryEntry, 0, len(unique))
	for _, entry := range unique {
		messageID := strings.TrimSpace(entry.MessageID)
		if messageID == "" {
			withoutMessageID = append(withoutMessageID, entry)
			continue
		}
		if _, exists := byMessageID[messageID]; !exists {
			messageIDOrder = append(messageIDOrder, messageID)
		}
		byMessageID[messageID] = entry
	}

	merged := make([]domain.HistoryEntry, 0, len(unique))
	merged = append(merged, withoutMessageID...)
	for _, messageID := range messageIDOrder {
		merged = append(merged, byMessageID[messageID])
	}
	sortByProcessed(merged)

	if len(merged) > MaxEntries {
		merged = merged[len(merged)-MaxEntries:]
	}
	return merged
}

// sortByProcessed orders entries by their RFC3339 timestamp, keeping the
// relative order of equal timestamps.
func sortByProcessed(entries []domain.HistoryEntry) {
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].Processed < entries[j].Processed
	})
}

// fillMissing copies the presentation fields that the existing record lacks.
// It never overwrites a value that is already present.
func fillMissing(dst *domain.HistoryEntry, src domain.HistoryEntry) {
	if dst.Summary == "" {
		dst.Summary = src.Summary
	}
	if dst.Action == "" {
		dst.Action = src.Action
	}
	if dst.Link == "" {
		dst.Link = src.Link
	}
}

// writeFileAtomic writes data to a temporary sibling of path and renames it
// into place. The temporary file is removed when any step fails.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("create directory %q: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		if tmpName != "" {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("rename temp file: %w", err)
	}
	tmpName = ""
	return nil
}
