package sqlite

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Fridmak/maillens/internal/domain"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "maillens.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func entry(uid, messageID, processed string) domain.HistoryEntry {
	return domain.HistoryEntry{
		UID: uid, MessageID: messageID, Subject: "Тема " + uid,
		Date:       "Fri, 05 Dec 2026 10:00:00 +0500",
		Importance: domain.ImportanceHigh, Category: domain.CategoryQuestion,
		Summary: "суть " + uid, Processed: processed,
	}
}

func TestOpenRejectsEmptyPath(t *testing.T) {
	if _, err := Open("  "); err == nil {
		t.Fatal("expected error")
	}
}

func TestUIDValidityRoundTrip(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	value, err := store.UIDValidity(ctx)
	if err != nil || value != "" {
		t.Fatalf("initial=%q err=%v", value, err)
	}
	if err := store.SetUIDValidity(ctx, "42"); err != nil {
		t.Fatalf("set: %v", err)
	}
	value, err = store.UIDValidity(ctx)
	if err != nil || value != "42" {
		t.Fatalf("value=%q err=%v", value, err)
	}
	if err := store.SetUIDValidity(ctx, "43"); err != nil {
		t.Fatalf("update: %v", err)
	}
	value, _ = store.UIDValidity(ctx)
	if value != "43" {
		t.Fatalf("value=%q", value)
	}
}

func TestMarkProcessedIsIdempotent(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	created, err := store.MarkProcessed(ctx, entry("10", "<a@x>", "2026-12-05T19:00:00Z"))
	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	created, err = store.MarkProcessed(ctx, entry("10", "<a@x>", "2026-12-05T19:05:00Z"))
	if err != nil || created {
		t.Fatalf("second created=%v err=%v", created, err)
	}
	count, _ := store.Count(ctx)
	if count != 1 {
		t.Fatalf("count=%d", count)
	}
	// Same Message-ID under a new uid must not create a second row either.
	created, err = store.MarkProcessed(ctx, entry("11", "<a@x>", "2026-12-05T19:06:00Z"))
	if err != nil || created {
		t.Fatalf("message-id duplicate created=%v err=%v", created, err)
	}
}

func TestMarkProcessedEnrichesMissingFields(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	initial := entry("20", "", "2026-12-05T19:00:00Z")
	initial.Summary = ""
	initial.Action = ""
	initial.Link = ""
	if _, err := store.MarkProcessed(ctx, initial); err != nil {
		t.Fatalf("insert: %v", err)
	}
	rich := entry("20", "<m20@x>", "2026-12-05T19:01:00Z")
	rich.Summary = "подробности"
	rich.Action = "ответить"
	rich.Link = "https://mail.google.com/x"
	if _, err := store.MarkProcessed(ctx, rich); err != nil {
		t.Fatalf("update: %v", err)
	}
	history, err := store.History(ctx, 1)
	if err != nil || len(history) != 1 {
		t.Fatalf("history=%v err=%v", history, err)
	}
	if history[0].Summary != "подробности" || history[0].Action != "ответить" || history[0].Link == "" {
		t.Fatalf("fields not enriched: %+v", history[0])
	}
	if history[0].MessageID != "<m20@x>" {
		t.Fatalf("message id=%q", history[0].MessageID)
	}
}

func TestMarkProcessedRejectsEmptyUID(t *testing.T) {
	store := openTestStore(t)
	if _, err := store.MarkProcessed(context.Background(), entry("", "<a@x>", "2026-12-05T19:00:00Z")); err == nil {
		t.Fatal("expected error")
	}
}

func TestAddProcessedBatch(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	entries := []domain.HistoryEntry{
		entry("30", "<m30@x>", "2026-12-05T19:00:00Z"),
		entry("30", "<m30@x>", "2026-12-05T19:01:00Z"),
		entry("31", "", "2026-12-05T19:02:00Z"),
	}
	inserted, err := store.AddProcessed(ctx, entries)
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if inserted != 2 {
		t.Fatalf("inserted=%d", inserted)
	}
	count, _ := store.Count(ctx)
	if count != 2 {
		t.Fatalf("count=%d", count)
	}
	if _, err := store.AddProcessed(ctx, []domain.HistoryEntry{entry("", "<x@x>", "")}); err == nil {
		t.Fatal("expected error for empty uid")
	}
}

func TestSeenMapsAndContains(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	if _, err := store.AddProcessed(ctx, []domain.HistoryEntry{
		entry("40", "<m40@x>", "2026-12-05T19:00:00Z"),
		entry("41", "", "2026-12-05T19:01:00Z"),
	}); err != nil {
		t.Fatalf("add: %v", err)
	}
	uids, err := store.SeenUIDs(ctx)
	if err != nil || !uids["40"] || !uids["41"] {
		t.Fatalf("uids=%v err=%v", uids, err)
	}
	ids, err := store.SeenMessageIDs(ctx)
	if err != nil || !ids["<m40@x>"] || len(ids) != 1 {
		t.Fatalf("ids=%v err=%v", ids, err)
	}
	found, err := store.Contains(ctx, "40")
	if err != nil || !found {
		t.Fatalf("contains=%v err=%v", found, err)
	}
	found, err = store.Contains(ctx, "404")
	if err != nil || found {
		t.Fatalf("contains missing=%v err=%v", found, err)
	}
}

func TestHistoryOrderAndLimit(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	if _, err := store.AddProcessed(ctx, []domain.HistoryEntry{
		entry("50", "<m50@x>", "2026-12-05T19:00:00Z"),
		entry("51", "<m51@x>", "2026-12-05T20:00:00Z"),
		entry("52", "<m52@x>", "2026-12-05T18:00:00Z"),
	}); err != nil {
		t.Fatalf("add: %v", err)
	}
	history, err := store.History(ctx, 2)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(history) != 2 || history[0].UID != "51" || history[1].UID != "50" {
		t.Fatalf("unexpected order: %+v", history)
	}
	all, err := store.History(ctx, 0)
	if err != nil || len(all) != 3 {
		t.Fatalf("all=%d err=%v", len(all), err)
	}
}

func TestResetAndImportState(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	state := domain.State{
		UIDValidity: "7",
		Seen: []domain.HistoryEntry{
			entry("60", "<m60@x>", "2026-12-05T19:00:00Z"),
			entry("60", "<m60@x>", "2026-12-05T19:01:00Z"),
			entry("61", "<m60@x>", "2026-12-05T19:02:00Z"),
		},
	}
	inserted, err := store.ImportState(ctx, state)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if inserted != 1 {
		t.Fatalf("inserted=%d", inserted)
	}
	uidv, _ := store.UIDValidity(ctx)
	if uidv != "7" {
		t.Fatalf("uidvalidity=%q", uidv)
	}
	inserted, err = store.ImportState(ctx, state)
	if err != nil || inserted != 0 {
		t.Fatalf("second import inserted=%d err=%v", inserted, err)
	}
	if err := store.Reset(ctx); err != nil {
		t.Fatalf("reset: %v", err)
	}
	count, _ := store.Count(ctx)
	if count != 0 {
		t.Fatalf("count after reset=%d", count)
	}
}

func TestImportEmptyStateIsNoop(t *testing.T) {
	store := openTestStore(t)
	if inserted, err := store.ImportState(context.Background(), domain.State{}); err != nil || inserted != 0 {
		t.Fatalf("inserted=%d err=%v", inserted, err)
	}
}

func TestOpenInvalidDirectory(t *testing.T) {
	dir := t.TempDir()
	if _, err := Open(dir); err == nil {
		t.Fatal("expected error when the path is a directory")
	}
}

func TestCloseNilIsSafe(t *testing.T) {
	var store *Store
	if err := store.Close(); err != nil {
		t.Fatalf("close nil: %v", err)
	}
}

func TestErrorsAreWrapped(t *testing.T) {
	store := openTestStore(t)
	_ = store.Close()
	if _, err := store.Count(context.Background()); err == nil {
		t.Fatal("expected error after close")
	}
	if _, err := store.MarkProcessed(context.Background(), entry("70", "", "x")); err == nil {
		t.Fatal("expected error after close")
	}
}

func TestRejectsUnsafePath(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "bad?name.db")); err == nil {
		t.Fatal("expected path validation error")
	}
}

func TestWALAndBusyTimeout(t *testing.T) {
	store := openTestStore(t)
	var mode string
	if err := store.db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatalf("journal_mode: %v", err)
	}
	if !strings.EqualFold(mode, "wal") {
		t.Fatalf("journal_mode=%q", mode)
	}
	var timeout int
	if err := store.db.QueryRow("PRAGMA busy_timeout").Scan(&timeout); err != nil {
		t.Fatalf("busy_timeout: %v", err)
	}
	if timeout != 5000 {
		t.Fatalf("busy_timeout=%d", timeout)
	}
}

func TestHistoryKeepsSender(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	item := entry("80", "<m80@x>", "2026-12-05T19:00:00Z")
	item.From = "HR <hr@example.com>"
	if _, err := store.MarkProcessed(ctx, item); err != nil {
		t.Fatalf("mark: %v", err)
	}
	history, err := store.History(ctx, 1)
	if err != nil || len(history) != 1 {
		t.Fatalf("history=%v err=%v", history, err)
	}
	if history[0].From != item.From {
		t.Fatalf("from=%q", history[0].From)
	}
}

func TestProcessedStoredInUTC(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	item := entry("81", "<m81@x>", "2026-12-05T19:00:00+05:00")
	if _, err := store.MarkProcessed(ctx, item); err != nil {
		t.Fatalf("mark: %v", err)
	}
	history, err := store.History(ctx, 1)
	if err != nil || len(history) != 1 {
		t.Fatalf("history=%v err=%v", history, err)
	}
	if history[0].Processed != "2026-12-05T14:00:00Z" {
		t.Fatalf("processed=%q", history[0].Processed)
	}
}
