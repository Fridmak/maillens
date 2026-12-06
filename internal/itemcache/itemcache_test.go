package itemcache

import (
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
