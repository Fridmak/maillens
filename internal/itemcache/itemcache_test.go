package itemcache

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Fridmak/maillens/internal/domain"
)

func TestPutGetFlushReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.json")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	store.Put("scope-a", domain.Item{MessageID: "<one@example.com>", Summary: "кратко", Importance: domain.ImportanceHigh})
	item, ok := store.Get("scope-a", "<one@example.com>")
	if !ok || item.Summary != "кратко" {
		t.Fatalf("cached item = %+v, ok=%v", item, ok)
	}
	if err := store.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := store.Flush(); err != nil {
		t.Fatalf("second flush: %v", err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	item, ok = reopened.Get("scope-a", "<one@example.com>")
	if !ok || item.Importance != domain.ImportanceHigh {
		t.Fatalf("reopened item = %+v, ok=%v", item, ok)
	}
	if _, ok := reopened.Get("scope-b", "<one@example.com>"); ok {
		t.Fatal("an answer stored under another scope must not match")
	}
}

// TestScopesAreIndependent proves that a cached answer is not reused after the
// prompt, model or private-mode scope changes.
func TestScopesAreIndependent(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "cache.json"))
	if err != nil {
		t.Fatal(err)
	}
	store.Put("scope-a", domain.Item{MessageID: "<one@example.com>", Summary: "старое"})

	if _, ok := store.Get("scope-b", "<one@example.com>"); ok {
		t.Fatal("another scope must miss")
	}
	if _, ok := store.Get("", "<one@example.com>"); ok {
		t.Fatal("an empty scope must not match a stored scope")
	}
	item, ok := store.Get("scope-a", "<one@example.com>")
	if !ok || item.Summary != "старое" {
		t.Fatalf("same scope = %+v, ok=%v", item, ok)
	}
}

// TestOpenDropsOldFormat proves that a cache file written by an older rule set
// is ignored instead of reusing outdated importance values.
func TestOpenDropsOldFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.json")
	old := `{"order":["<old@example.com>"],"items":{"<old@example.com>":{"message_id":"<old@example.com>","summary":"старое","importance":"низкая"}}}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Get("scope", "<old@example.com>"); ok {
		t.Fatal("a cache written by another format version must be ignored")
	}
}

// TestUnscopedEntriesAreKeptButNeverMatch proves the compatibility rule: a
// version-2 entry keyed by Message-ID alone is not returned, yet flushing the
// cache does not delete it.
func TestUnscopedEntriesAreKeptButNeverMatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.json")
	old := `{"version":2,"order":["<old@example.com>"],"items":{"<old@example.com>":{"message_id":"<old@example.com>","summary":"старое","importance":"средняя"}}}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Get("scope", "<old@example.com>"); ok {
		t.Fatal("an unscoped entry must not match a scoped lookup")
	}
	store.Put("scope", domain.Item{MessageID: "<new@example.com>", Summary: "новое"})
	if err := store.Flush(); err != nil {
		t.Fatal(err)
	}

	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file cacheFile
	if err := json.Unmarshal(payload, &file); err != nil {
		t.Fatal(err)
	}
	if _, ok := file.Items["<old@example.com>"]; !ok {
		t.Fatal("the unscoped entry was deleted from the file")
	}
	if item, ok := store.Get("scope", "<new@example.com>"); !ok || item.Summary != "новое" {
		t.Fatalf("scoped item = %+v, ok=%v", item, ok)
	}
}

func TestPrunesOldestEntries(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "cache.json"))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxEntries+5; i++ {
		store.Put("scope", domain.Item{MessageID: string(rune('a'+i%26)) + "-" + string(rune('a'+i/26))})
	}
	store.mu.Lock()
	size := len(store.items)
	store.mu.Unlock()
	if size > maxEntries {
		t.Fatalf("cache size = %d, want at most %d", size, maxEntries)
	}
}
