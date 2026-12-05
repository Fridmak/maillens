package state

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/domain"
)

func entry(uid, messageID, processed, summary string) domain.HistoryEntry {
	return domain.HistoryEntry{
		UID:       uid,
		MessageID: messageID,
		Subject:   "Тема " + uid,
		Date:      "2026-12-01",
		Summary:   summary,
		Processed: processed,
	}
}

func TestStoreLoadMissingFile(t *testing.T) {
	store := &Store{Path: filepath.Join(t.TempDir(), "state.json")}

	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got.UIDValidity != "" {
		t.Errorf("UIDValidity = %q, want empty", got.UIDValidity)
	}
	if got.Seen == nil {
		t.Fatal("Seen = nil, want an empty non-nil slice")
	}
	if len(got.Seen) != 0 {
		t.Errorf("Seen = %v, want empty", got.Seen)
	}
}

func TestStoreLoadEmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	writeStateFile(t, path, "  \n")

	got, err := (&Store{Path: path}).Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(got.Seen) != 0 {
		t.Errorf("Seen = %v, want empty", got.Seen)
	}
}

func TestStoreLoadBrokenJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	writeStateFile(t, path, `{"seen": [`)

	got, err := (&Store{Path: path}).Load()
	if err == nil {
		t.Fatal("Load() error = nil, want a parse error")
	}
	if got.Seen == nil {
		t.Error("Seen = nil, want an empty non-nil slice on error")
	}
}

func TestStoreLoadErrors(t *testing.T) {
	if _, err := (&Store{Path: " "}).Load(); err == nil {
		t.Error("Load(empty path) error = nil")
	}

	dir := t.TempDir()
	if _, err := (&Store{Path: dir}).Load(); err == nil {
		t.Error("Load(directory) error = nil")
	}
}

func TestStoreSaveLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "state.json")
	store := &Store{Path: path}
	st := domain.State{
		UIDValidity: "777",
		Seen: []domain.HistoryEntry{
			entry("3", "m3", "2026-01-03T10:00:00Z", "third"),
			entry("1", "m1", "2026-01-01T10:00:00Z", "first"),
			entry("2", "", "2026-01-02T10:00:00Z", "second"),
		},
	}

	if err := store.Save(st); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if loaded.UIDValidity != "777" {
		t.Errorf("UIDValidity = %q, want 777", loaded.UIDValidity)
	}
	if len(loaded.Seen) != 3 {
		t.Fatalf("len(Seen) = %d, want 3", len(loaded.Seen))
	}
	for i, wantUID := range []string{"1", "2", "3"} {
		if loaded.Seen[i].UID != wantUID {
			t.Errorf("Seen[%d].UID = %q, want %q (sorted by Processed)", i, loaded.Seen[i].UID, wantUID)
		}
	}

	leftovers, err := filepath.Glob(filepath.Join(filepath.Dir(path), "*.tmp-*"))
	if err != nil {
		t.Fatalf("Glob() error = %v", err)
	}
	if len(leftovers) != 0 {
		t.Errorf("Save left temporary files: %v", leftovers)
	}
}

func TestStoreSaveDedupByUID(t *testing.T) {
	store := &Store{Path: filepath.Join(t.TempDir(), "state.json")}
	st := domain.State{Seen: []domain.HistoryEntry{
		entry("1", "m1", "2026-01-01T10:00:00Z", "old"),
		entry("2", "m2", "2026-01-01T11:00:00Z", "other"),
		entry("1", "m1", "2026-01-01T10:00:00Z", "new"),
	}}

	if err := store.Save(st); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(loaded.Seen) != 2 {
		t.Fatalf("len(Seen) = %d, want 2", len(loaded.Seen))
	}
	for _, item := range loaded.Seen {
		if item.UID == "1" && item.Summary != "new" {
			t.Errorf("Summary for uid 1 = %q, want the last record %q", item.Summary, "new")
		}
	}
}

func TestStoreSaveDedupByMessageID(t *testing.T) {
	store := &Store{Path: filepath.Join(t.TempDir(), "state.json")}
	st := domain.State{Seen: []domain.HistoryEntry{
		entry("1", "shared", "2026-01-01T10:00:00Z", "middle"),
		entry("2", "shared", "2026-01-01T09:00:00Z", "earliest"),
		entry("3", "shared", "2026-01-01T11:00:00Z", "latest"),
	}}

	if err := store.Save(st); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(loaded.Seen) != 1 {
		t.Fatalf("len(Seen) = %d, want 1 after Message-ID dedup", len(loaded.Seen))
	}
	if loaded.Seen[0].UID != "3" {
		t.Errorf("kept UID = %q, want 3 (latest Processed)", loaded.Seen[0].UID)
	}
	if loaded.Seen[0].Summary != "latest" {
		t.Errorf("Summary = %q, want latest", loaded.Seen[0].Summary)
	}
}

func TestStoreSaveDropsEmptyUID(t *testing.T) {
	store := &Store{Path: filepath.Join(t.TempDir(), "state.json")}
	st := domain.State{Seen: []domain.HistoryEntry{
		entry("", "m0", "2026-01-01T09:00:00Z", "no uid"),
		entry("1", "m1", "2026-01-01T10:00:00Z", "valid"),
	}}

	if err := store.Save(st); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(loaded.Seen) != 1 || loaded.Seen[0].UID != "1" {
		t.Fatalf("Seen = %+v, want only uid 1", loaded.Seen)
	}
}

func TestStoreSaveLimit(t *testing.T) {
	if MaxEntries != 5000 {
		t.Fatalf("MaxEntries = %d, want 5000", MaxEntries)
	}
	store := &Store{Path: filepath.Join(t.TempDir(), "state.json")}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	total := MaxEntries + 5
	st := domain.State{Seen: make([]domain.HistoryEntry, 0, total)}
	for i := 0; i < total; i++ {
		processed := base.Add(time.Duration(i) * time.Minute).Format(time.RFC3339)
		st.Seen = append(st.Seen, entry(strconv.Itoa(i), fmt.Sprintf("m-%d", i), processed, "s"))
	}

	if err := store.Save(st); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(loaded.Seen) != MaxEntries {
		t.Fatalf("len(Seen) = %d, want %d", len(loaded.Seen), MaxEntries)
	}
	if got, want := loaded.Seen[0].UID, "5"; got != want {
		t.Errorf("Seen[0].UID = %q, want %q (five oldest dropped)", got, want)
	}
	if got, want := loaded.Seen[len(loaded.Seen)-1].UID, strconv.Itoa(total-1); got != want {
		t.Errorf("last UID = %q, want %q", got, want)
	}
}

func TestStoreSaveOverwrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	store := &Store{Path: path}

	first := domain.State{UIDValidity: "1", Seen: []domain.HistoryEntry{
		entry("1", "m1", "2026-01-01T10:00:00Z", "first"),
	}}
	second := domain.State{UIDValidity: "2", Seen: []domain.HistoryEntry{
		entry("2", "m2", "2026-01-02T10:00:00Z", "second"),
	}}

	if err := store.Save(first); err != nil {
		t.Fatalf("first Save() error = %v", err)
	}
	if err := store.Save(second); err != nil {
		t.Fatalf("second Save() error = %v", err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if loaded.UIDValidity != "2" {
		t.Errorf("UIDValidity = %q, want 2", loaded.UIDValidity)
	}
	if len(loaded.Seen) != 1 || loaded.Seen[0].UID != "2" {
		t.Errorf("Seen = %+v, want only the second entry", loaded.Seen)
	}
}

func TestStoreSaveErrors(t *testing.T) {
	if err := (&Store{Path: " "}).Save(domain.State{}); err == nil {
		t.Error("Save(empty path) error = nil")
	}

	dir := t.TempDir()
	if err := (&Store{Path: dir}).Save(domain.State{}); err == nil {
		t.Error("Save(existing directory) error = nil")
	}

	blocker := filepath.Join(t.TempDir(), "blocker")
	writeStateFile(t, blocker, "not a directory")
	if err := (&Store{Path: filepath.Join(blocker, "state.json")}).Save(domain.State{}); err == nil {
		t.Error("Save(path under a file) error = nil")
	}
}

func TestAddProcessed(t *testing.T) {
	st := domain.State{
		UIDValidity: "1",
		Seen:        []domain.HistoryEntry{entry("1", "m1", "2026-01-01T10:00:00Z", "old")},
	}
	added := []domain.HistoryEntry{
		entry("2", "m2", "2026-01-01T12:00:00Z", "second"),
		entry("1", "m1", "2026-01-01T10:00:00Z", "new"),
	}

	got := AddProcessed(st, added)

	if len(got.Seen) != 2 {
		t.Fatalf("len(Seen) = %d, want 2", len(got.Seen))
	}
	if got.UIDValidity != "1" {
		t.Errorf("UIDValidity = %q, want 1", got.UIDValidity)
	}
	if got.Seen[0].UID != "1" || got.Seen[0].Summary != "new" {
		t.Errorf("Seen[0] = %+v, want uid 1 with the last summary", got.Seen[0])
	}
	if got.Seen[1].UID != "2" {
		t.Errorf("Seen[1].UID = %q, want 2", got.Seen[1].UID)
	}
	if len(st.Seen) != 1 || st.Seen[0].Summary != "old" {
		t.Errorf("AddProcessed modified its input: %+v", st.Seen)
	}
}

func TestMarkProcessedAppends(t *testing.T) {
	st := domain.State{UIDValidity: "1"}

	got := MarkProcessed(st, entry("1", "m1", "2026-01-01T10:00:00Z", "first"))

	if len(got.Seen) != 1 {
		t.Fatalf("len(Seen) = %d, want 1", len(got.Seen))
	}
	if got.Seen[0].UID != "1" {
		t.Errorf("UID = %q, want 1", got.Seen[0].UID)
	}
	if got.UIDValidity != "1" {
		t.Errorf("UIDValidity = %q, want 1", got.UIDValidity)
	}
	if len(st.Seen) != 0 {
		t.Errorf("MarkProcessed modified its input: %+v", st.Seen)
	}
}

func TestMarkProcessedIsIdempotent(t *testing.T) {
	item := entry("1", "m1", "2026-01-01T10:00:00Z", "summary")

	first := MarkProcessed(domain.State{}, item)
	second := MarkProcessed(first, item)

	if len(second.Seen) != 1 {
		t.Fatalf("len(Seen) = %d, want 1 after marking twice", len(second.Seen))
	}
	if second.Seen[0].Summary != "summary" {
		t.Errorf("Summary = %q, want summary", second.Seen[0].Summary)
	}
}

func TestMarkProcessedFillsMissingFields(t *testing.T) {
	st := domain.State{Seen: []domain.HistoryEntry{{
		UID:       "1",
		MessageID: "m1",
		Summary:   "старое",
		Processed: "2026-01-01T10:00:00Z",
	}}}

	got := MarkProcessed(st, domain.HistoryEntry{
		UID:       "1",
		MessageID: "m1",
		Summary:   "новое",
		Action:    "ответить",
		Link:      "https://mail.example.com/1",
	})

	if len(got.Seen) != 1 {
		t.Fatalf("len(Seen) = %d, want 1", len(got.Seen))
	}
	item := got.Seen[0]
	if item.Summary != "старое" {
		t.Errorf("Summary = %q, want the existing value", item.Summary)
	}
	if item.Action != "ответить" {
		t.Errorf("Action = %q, want it to be filled", item.Action)
	}
	if item.Link != "https://mail.example.com/1" {
		t.Errorf("Link = %q, want it to be filled", item.Link)
	}
	if st.Seen[0].Action != "" || st.Seen[0].Link != "" {
		t.Errorf("MarkProcessed modified its input: %+v", st.Seen[0])
	}
}

func TestMarkProcessedMatchesByMessageID(t *testing.T) {
	st := domain.State{Seen: []domain.HistoryEntry{{
		UID:       "1",
		MessageID: "m1",
		Processed: "2026-01-01T10:00:00Z",
	}}}

	got := MarkProcessed(st, domain.HistoryEntry{
		UID:       "2",
		MessageID: "m1",
		Summary:   "из второго uid",
	})

	if len(got.Seen) != 1 {
		t.Fatalf("len(Seen) = %d, want 1", len(got.Seen))
	}
	if got.Seen[0].UID != "1" {
		t.Errorf("UID = %q, want the existing 1", got.Seen[0].UID)
	}
	if got.Seen[0].Summary != "из второго uid" {
		t.Errorf("Summary = %q, want it to be filled", got.Seen[0].Summary)
	}
}

func TestMarkProcessedSkipsEmptyUID(t *testing.T) {
	st := domain.State{Seen: []domain.HistoryEntry{entry("1", "m1", "2026-01-01T10:00:00Z", "s")}}

	got := MarkProcessed(st, domain.HistoryEntry{UID: "  ", Summary: "no uid"})

	if len(got.Seen) != 1 {
		t.Fatalf("len(Seen) = %d, want 1", len(got.Seen))
	}
	if got.Seen[0].UID != "1" {
		t.Errorf("UID = %q, want 1", got.Seen[0].UID)
	}
}

func TestContains(t *testing.T) {
	st := domain.State{Seen: []domain.HistoryEntry{entry("1", "", "", "s")}}

	if !Contains(st, "1") {
		t.Error("Contains(1) = false, want true")
	}
	if !Contains(st, " 1 ") {
		t.Error("Contains(\" 1 \") = false, want true")
	}
	if Contains(st, "2") {
		t.Error("Contains(2) = true, want false")
	}
	if Contains(st, "") {
		t.Error("Contains(empty) = true, want false")
	}
}

func TestUIDValidityMismatch(t *testing.T) {
	tests := []struct {
		name   string
		stored string
		actual string
		want   bool
	}{
		{name: "equal", stored: "1", actual: "1", want: false},
		{name: "different", stored: "1", actual: "2", want: true},
		{name: "stored empty", stored: "", actual: "2", want: false},
		{name: "actual empty", stored: "1", actual: "", want: false},
		{name: "both empty", stored: "", actual: "", want: false},
		{name: "spaces only", stored: "  ", actual: "  ", want: false},
		{name: "spaces around equal", stored: " 1 ", actual: "1", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := domain.State{UIDValidity: tt.stored}
			if got := UIDValidityMismatch(st, tt.actual); got != tt.want {
				t.Errorf("UIDValidityMismatch(%q, %q) = %t, want %t", tt.stored, tt.actual, got, tt.want)
			}
		})
	}
}

func TestStoreLoadKeepsEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	writeStateFile(t, path, `{
  "uidvalidity": "42",
  "seen": [
    {"uid": "2", "message_id": "m2", "processed": "2026-01-02T10:00:00Z"},
    {"uid": "1", "message_id": "m1", "processed": "2026-01-01T10:00:00Z"}
  ]
}`)

	got, err := (&Store{Path: path}).Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got.UIDValidity != "42" || len(got.Seen) != 2 {
		t.Fatalf("loaded = %+v", got)
	}
	if got.Seen[0].UID != "2" {
		t.Errorf("Load reordered entries: %+v", got.Seen)
	}
}

// writeStateFile creates a file with the given content and fails the test on
// error.
func writeStateFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
}
