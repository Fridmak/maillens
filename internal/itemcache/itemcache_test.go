package itemcache

import (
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
	store.Put(domain.Item{MessageID: "<one@example.com>", Summary: "кратко", Importance: domain.ImportanceHigh})
	item, ok := store.Get("<one@example.com>")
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
	item, ok = reopened.Get("<one@example.com>")
	if !ok || item.Importance != domain.ImportanceHigh {
		t.Fatalf("reopened item = %+v, ok=%v", item, ok)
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
	if _, ok := store.Get("<old@example.com>"); ok {
		t.Fatal("a cache written by another format version must be ignored")
	}
}

func TestPrunesOldestEntries(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "cache.json"))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxEntries+5; i++ {
		store.Put(domain.Item{MessageID: string(rune('a'+i%26)) + "-" + string(rune('a'+i/26))})
	}
	store.mu.Lock()
	size := len(store.items)
	store.mu.Unlock()
	if size > maxEntries {
		t.Fatalf("cache size = %d, want at most %d", size, maxEntries)
	}
}
