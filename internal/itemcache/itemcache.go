// Package itemcache remembers model classifications by Message-ID and scope.
//
// The same message can arrive in several mailboxes, and one user may keep a
// personal and a work copy. Classifying it twice would spend tokens twice, so
// the first answer is reused and only the account-specific fields are taken
// from the new message.
//
// A scope fingerprints the settings that shape an answer: the instructions,
// the model label and the private-mode flag. An answer produced under other
// settings is never reused, because its importance may no longer match the
// current prompt. Entries written before scopes were added stay in the file,
// but a scoped lookup cannot match their Message-ID-only keys.
package itemcache

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/Fridmak/maillens/internal/domain"
)

// maxEntries bounds the cache; the oldest entries are dropped first.
const maxEntries = 2000

// formatVersion is bumped whenever a cached answer must not be reused after a
// rule change: a file written by another version is ignored as a whole. Version
// 2 carries the rules that stop marking privacy-hidden mail as low. It stays 2
// after scoped keys were introduced: version-2 entries keyed by Message-ID
// alone are still loaded, but no scoped lookup can match them.
const formatVersion = 2

// cacheFile is the on-disk shape shared by Open and Flush.
type cacheFile struct {
	Version int                    `json:"version"`
	Order   []string               `json:"order"`
	Items   map[string]domain.Item `json:"items"`
}

// Store is a small persistent cache safe for concurrent use.
type Store struct {
	mu    sync.Mutex
	path  string
	items map[string]domain.Item
	order []string
	dirty bool
}

// Open loads the cache file, treating a missing file as an empty cache.
func Open(path string) (*Store, error) {
	store := &Store{path: path, items: make(map[string]domain.Item)}
	payload, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return store, fmt.Errorf("itemcache: read: %w", err)
	}
	var file cacheFile
	if err := json.Unmarshal(payload, &file); err != nil {
		return store, fmt.Errorf("itemcache: parse: %w", err)
	}
	if file.Version != formatVersion {
		return store, nil
	}
	for _, id := range file.Order {
		if item, ok := file.Items[id]; ok {
			store.items[id] = item
			store.order = append(store.order, id)
		}
	}
	return store, nil
}

// Get returns the cached classification stored for scope and messageID.
//
// A message classified under other instructions, another model or the opposite
// private mode has a different scope and is reported as a miss.
func (s *Store) Get(scope, messageID string) (domain.Item, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[cacheKey(scope, messageID)]
	return item, ok
}

// Put stores one classification under scope and marks the cache dirty.
//
// Items without a Message-ID are ignored: they cannot be found again. Storing
// the same message and scope again replaces the old answer without growing the
// order.
func (s *Store) Put(scope string, item domain.Item) {
	id := item.MessageID
	if id == "" {
		return
	}
	key := cacheKey(scope, id)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.items[key]; !exists {
		s.order = append(s.order, key)
	}
	s.items[key] = item
	s.dirty = true
	for len(s.order) > maxEntries {
		oldest := s.order[0]
		s.order = s.order[1:]
		delete(s.items, oldest)
	}
}

// cacheKey joins the message identity with the settings scope. The NUL
// separator cannot appear in a Message-ID or in the hex scope, so two pairs
// cannot collide.
func cacheKey(scope, messageID string) string {
	return messageID + "\x00" + scope
}

// Flush writes the cache when it changed.
func (s *Store) Flush() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dirty {
		return nil
	}
	payload, err := json.Marshal(cacheFile{Version: formatVersion, Order: s.order, Items: s.items})
	if err != nil {
		return fmt.Errorf("itemcache: encode: %w", err)
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("itemcache: create dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "itemcache.tmp-*")
	if err != nil {
		return fmt.Errorf("itemcache: temp file: %w", err)
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("itemcache: write: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("itemcache: close: %w", err)
	}
	if err := os.Rename(name, s.path); err != nil {
		return fmt.Errorf("itemcache: replace: %w", err)
	}
	s.dirty = false
	return nil
}
