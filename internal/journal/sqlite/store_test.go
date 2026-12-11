package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/gmail"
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
	if history[0].MessageID != "m20@x" {
		t.Fatalf("message id=%q", history[0].MessageID)
	}
}

func TestMarkProcessedRejectsEmptyUID(t *testing.T) {
	store := openTestStore(t)
	if _, err := store.MarkProcessed(context.Background(), entry("", "<a@x>", "2026-12-05T19:00:00Z")); err == nil {
		t.Fatal("expected error")
	}
}

func TestMessageIDsAreStoredCanonically(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	created, err := store.MarkProcessed(ctx, entry("70", "<same@example.com>", "2026-12-05T19:00:00Z"))
	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	created, err = store.MarkProcessed(ctx, entry("71", " same@example.com ", "2026-12-05T19:01:00Z"))
	if err != nil {
		t.Fatalf("second mark: %v", err)
	}
	if created {
		t.Fatal("a bracketed and a plain Message-ID must name the same letter")
	}
	if count, _ := store.Count(ctx); count != 1 {
		t.Fatalf("count=%d, want one row for one letter", count)
	}
	ids, err := store.SeenMessageIDs(ctx)
	if err != nil || !ids["same@example.com"] || len(ids) != 1 {
		t.Fatalf("ids=%v err=%v", ids, err)
	}
	history, err := store.History(ctx, 1)
	if err != nil || len(history) != 1 || history[0].MessageID != "same@example.com" {
		t.Fatalf("history=%+v err=%v", history, err)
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

func TestGmailIDsBackfillStoredRecords(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	first := entry("60", "<m60@x>", "2026-12-05T19:00:00Z")
	first.Link = "https://mail.google.com/mail/u/0/#search/rfc822msgid%3Am60%40x"
	second := entry("61", "<m61@x>", "2026-12-05T20:00:00Z")
	second.GmailID = "1a2604d840ccc7e3"
	second.Link = "https://mail.google.com/mail/?authuser=user%40example.com#all/1a2604d840ccc7e3"
	if _, err := store.AddProcessed(ctx, []domain.HistoryEntry{first, second}); err != nil {
		t.Fatalf("add: %v", err)
	}
	missing, err := store.MissingGmailIDs(ctx, 0)
	if err != nil || len(missing) != 1 || missing[0] != "60" {
		t.Fatalf("missing=%v err=%v, want only the record without an id", missing, err)
	}
	ref := gmail.Ref{
		ID:   "1a26323d412dc850",
		Link: gmail.DirectLink("1a26323d412dc850", "user@example.com"),
	}
	if err := store.SetGmailIDs(ctx, map[string]gmail.Ref{"60": ref}); err != nil {
		t.Fatalf("set: %v", err)
	}
	if missing, err := store.MissingGmailIDs(ctx, 0); err != nil || len(missing) != 0 {
		t.Fatalf("missing after backfill=%v err=%v", missing, err)
	}
	history, err := store.History(ctx, 0)
	if err != nil || len(history) != 2 {
		t.Fatalf("history=%+v err=%v", history, err)
	}
	for _, row := range history {
		switch row.UID {
		case "60":
			if row.GmailID != ref.ID || row.Link != ref.Link {
				t.Fatalf("row 60=%+v, want the direct reference", row)
			}
		case "61":
			if row.GmailID != second.GmailID || row.Link != second.Link {
				t.Fatalf("row 61=%+v, want the stored reference", row)
			}
		}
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
	if err != nil || !ids["m40@x"] || len(ids) != 1 {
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
	uids, err := store.SeenUIDs(ctx)
	if err != nil || len(uids) != 0 {
		t.Fatalf("uids after reset=%v err=%v, the UID scope must be cleared", uids, err)
	}
	ids, err := store.SeenMessageIDs(ctx)
	if err != nil || !ids["m60@x"] {
		t.Fatalf("ids after reset=%v err=%v, Message-ID dedup must survive", ids, err)
	}
}

func TestOpenDoesNotMigrateRunJournalToSeenMessageIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	raw, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatalf("open legacy: %v", err)
	}
	const legacySchema = `
CREATE TABLE meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
CREATE TABLE mails (
    uid          TEXT PRIMARY KEY,
    message_id   TEXT,
    subject      TEXT NOT NULL DEFAULT '',
    from_addr    TEXT NOT NULL DEFAULT '',
    mail_date    TEXT NOT NULL DEFAULT '',
    importance   TEXT NOT NULL DEFAULT '',
    category     TEXT NOT NULL DEFAULT '',
    summary      TEXT NOT NULL DEFAULT '',
    action       TEXT NOT NULL DEFAULT '',
    link         TEXT NOT NULL DEFAULT '',
    processed_at TEXT NOT NULL
);
CREATE UNIQUE INDEX mails_message_id
    ON mails(message_id) WHERE message_id IS NOT NULL AND message_id <> '';`
	if _, err := raw.Exec(legacySchema); err != nil {
		_ = raw.Close()
		t.Fatalf("create legacy schema: %v", err)
	}
	if _, err := raw.Exec(`
		INSERT INTO mails(uid, message_id, subject, processed_at)
		VALUES('10', '<legacy@x>', 'Тема', '2026-12-05T19:00:00Z')`); err != nil {
		_ = raw.Close()
		t.Fatalf("insert legacy row: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close legacy: %v", err)
	}

	store, err := Open(path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = store.Close() }()
	ctx := context.Background()
	ids, err := store.SeenMessageIDs(ctx)
	if err != nil || !ids["legacy@x"] {
		t.Fatalf("ids=%v err=%v, the current journal row must stay deduplicated", ids, err)
	}
	if count, _ := store.Count(ctx); count != 1 {
		t.Fatalf("count=%d, the legacy row must stay visible", count)
	}
	if err := store.Reset(ctx); err != nil {
		t.Fatalf("reset: %v", err)
	}
	ids, err = store.SeenMessageIDs(ctx)
	if err != nil || ids["legacy@x"] {
		t.Fatalf("ids=%v err=%v, a run-journaled Message-ID must not survive Reset", ids, err)
	}
}

func TestOldDatabaseWithoutSeenTableKeepsLegacyReadAfterReset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy-state.db")
	raw, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatalf("open legacy: %v", err)
	}
	const legacySchema = `
CREATE TABLE meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
CREATE TABLE mails (
    uid          TEXT PRIMARY KEY,
    message_id   TEXT,
    subject      TEXT NOT NULL DEFAULT '',
    from_addr    TEXT NOT NULL DEFAULT '',
    mail_date    TEXT NOT NULL DEFAULT '',
    importance   TEXT NOT NULL DEFAULT '',
    category     TEXT NOT NULL DEFAULT '',
    summary      TEXT NOT NULL DEFAULT '',
    action       TEXT NOT NULL DEFAULT '',
    link         TEXT NOT NULL DEFAULT '',
    processed_at TEXT NOT NULL
);`
	if _, err := raw.Exec(legacySchema); err != nil {
		_ = raw.Close()
		t.Fatalf("create legacy schema: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close legacy: %v", err)
	}

	store, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = store.Close() }()
	ctx := context.Background()
	inserted, err := store.ImportState(ctx, domain.State{
		Seen: []domain.HistoryEntry{entry("5", "<read@x>", "2026-12-05T19:00:00Z")},
	})
	if err != nil || inserted != 1 {
		t.Fatalf("inserted=%d err=%v", inserted, err)
	}
	if err := store.Reset(ctx); err != nil {
		t.Fatalf("reset: %v", err)
	}
	ids, err := store.SeenMessageIDs(ctx)
	if err != nil || !ids["read@x"] {
		t.Fatalf("ids=%v err=%v, legacy state.json entries count as read", ids, err)
	}
}

func TestOpenDeduplicatesMessageIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "duplicates.db")
	raw, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatalf("open legacy: %v", err)
	}
	const legacySchema = `
CREATE TABLE meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
CREATE TABLE mails (
    uid          TEXT PRIMARY KEY,
    message_id   TEXT,
    subject      TEXT NOT NULL DEFAULT '',
    from_addr    TEXT NOT NULL DEFAULT '',
    mail_date    TEXT NOT NULL DEFAULT '',
    importance   TEXT NOT NULL DEFAULT '',
    category     TEXT NOT NULL DEFAULT '',
    summary      TEXT NOT NULL DEFAULT '',
    action       TEXT NOT NULL DEFAULT '',
    link         TEXT NOT NULL DEFAULT '',
    processed_at TEXT NOT NULL
);`
	if _, err := raw.Exec(legacySchema); err != nil {
		_ = raw.Close()
		t.Fatalf("create legacy schema: %v", err)
	}
	if _, err := raw.Exec(`
		INSERT INTO mails(uid, message_id, subject, processed_at) VALUES
		('10', 'dup@x', 'Старое', '2026-12-05T18:00:00Z'),
		('11', 'dup@x', 'Новое', '2026-12-05T20:00:00Z'),
		('12', '', 'Без идентификатора', '2026-12-05T19:00:00Z')`); err != nil {
		_ = raw.Close()
		t.Fatalf("insert legacy rows: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close legacy: %v", err)
	}

	store, err := Open(path)
	if err != nil {
		t.Fatalf("open store with duplicate message ids: %v", err)
	}
	defer func() { _ = store.Close() }()
	ctx := context.Background()
	if count, _ := store.Count(ctx); count != 2 {
		t.Fatalf("count=%d, want the newer duplicate and the row without an id", count)
	}
	history, err := store.History(ctx, 0)
	if err != nil || len(history) != 2 {
		t.Fatalf("history=%+v err=%v", history, err)
	}
	if history[0].UID != "11" || history[0].Subject != "Новое" {
		t.Fatalf("kept row=%+v, want the newer duplicate", history[0])
	}
}

func TestOpenNormalizesLegacyMessageIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy-ids.db")
	raw, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatalf("open legacy: %v", err)
	}
	const legacySchema = `
CREATE TABLE meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
CREATE TABLE mails (
    uid          TEXT PRIMARY KEY,
    message_id   TEXT,
    subject      TEXT NOT NULL DEFAULT '',
    from_addr    TEXT NOT NULL DEFAULT '',
    mail_date    TEXT NOT NULL DEFAULT '',
    importance   TEXT NOT NULL DEFAULT '',
    category     TEXT NOT NULL DEFAULT '',
    summary      TEXT NOT NULL DEFAULT '',
    action       TEXT NOT NULL DEFAULT '',
    link         TEXT NOT NULL DEFAULT '',
    processed_at TEXT NOT NULL
);
CREATE TABLE seen_message_ids (
    message_id TEXT PRIMARY KEY
);`
	if _, err := raw.Exec(legacySchema); err != nil {
		_ = raw.Close()
		t.Fatalf("create legacy schema: %v", err)
	}
	if _, err := raw.Exec(`
		INSERT INTO mails(uid, message_id, subject, processed_at) VALUES
		('20', '<first@x>', 'Старое', '2026-12-05T18:00:00Z'),
		('21', 'first@x', 'Новое', '2026-12-05T20:00:00Z'),
		('22', '<other@x>', 'Другое', '2026-12-05T19:00:00Z');
		INSERT INTO seen_message_ids(message_id) VALUES
		('<marked@x>'), ('marked@x')`); err != nil {
		_ = raw.Close()
		t.Fatalf("insert legacy rows: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close legacy: %v", err)
	}

	store, err := Open(path)
	if err != nil {
		t.Fatalf("open store with legacy ids: %v", err)
	}
	defer func() { _ = store.Close() }()
	ctx := context.Background()
	if count, _ := store.Count(ctx); count != 2 {
		t.Fatalf("count=%d, want the bracket variants merged into one letter", count)
	}
	history, err := store.History(ctx, 0)
	if err != nil || len(history) != 2 {
		t.Fatalf("history=%+v err=%v", history, err)
	}
	if history[0].UID != "21" || history[0].MessageID != "first@x" {
		t.Fatalf("kept row=%+v, want the newer canonical row", history[0])
	}
	ids, err := store.SeenMessageIDs(ctx)
	if err != nil || !ids["marked@x"] || !ids["first@x"] || !ids["other@x"] {
		t.Fatalf("ids=%v err=%v, want only canonical values", ids, err)
	}
	for id := range ids {
		if strings.ContainsAny(id, "<>") {
			t.Fatalf("ids=%v still contain angle brackets", ids)
		}
	}
}

func TestAddProcessedDropsMessageIDsOnReset(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	if _, err := store.AddProcessed(ctx, []domain.HistoryEntry{entry("91", "<run@x>", "2026-12-05T19:00:00Z")}); err != nil {
		t.Fatalf("add: %v", err)
	}
	if err := store.Reset(ctx); err != nil {
		t.Fatalf("reset: %v", err)
	}
	ids, err := store.SeenMessageIDs(ctx)
	if err != nil || ids["run@x"] {
		t.Fatalf("ids=%v err=%v, a shown card must return after the reset", ids, err)
	}
}

func TestAddMarkedKeepsMessageIDsAcrossReset(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	inserted, err := store.AddMarked(ctx, []domain.HistoryEntry{entry("92", "<marked@x>", "2026-12-05T19:00:00Z")})
	if err != nil || inserted != 1 {
		t.Fatalf("inserted=%d err=%v", inserted, err)
	}
	if err := store.Reset(ctx); err != nil {
		t.Fatalf("reset: %v", err)
	}
	ids, err := store.SeenMessageIDs(ctx)
	if err != nil || !ids["marked@x"] {
		t.Fatalf("ids=%v err=%v, a marked letter must stay deduplicated", ids, err)
	}
	uids, err := store.SeenUIDs(ctx)
	if err != nil || len(uids) != 0 {
		t.Fatalf("uids=%v err=%v, the UID scope must be cleared", uids, err)
	}
}

func TestImportStateSkipsAfterReset(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	if _, err := store.MarkProcessed(ctx, entry("90", "<m90@x>", "2026-12-05T19:00:00Z")); err != nil {
		t.Fatalf("mark: %v", err)
	}
	if err := store.Reset(ctx); err != nil {
		t.Fatalf("reset: %v", err)
	}
	inserted, err := store.ImportState(ctx, domain.State{
		UIDValidity: "1",
		Seen:        []domain.HistoryEntry{entry("old", "<old@x>", "2026-12-05T19:00:00Z")},
	})
	if err != nil || inserted != 0 {
		t.Fatalf("inserted=%d err=%v, the reset journal must not re-import legacy UIDs", inserted, err)
	}
	ids, err := store.SeenMessageIDs(ctx)
	if err != nil || !ids["m90@x"] || ids["old@x"] {
		t.Fatalf("ids=%v err=%v", ids, err)
	}
}

func TestImportEmptyStateIsNoop(t *testing.T) {
	store := openTestStore(t)
	if inserted, err := store.ImportState(context.Background(), domain.State{}); err != nil || inserted != 0 {
		t.Fatalf("inserted=%d err=%v", inserted, err)
	}
}

func TestImportStateSkipsEntryWithoutUID(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	inserted, err := store.ImportState(ctx, domain.State{
		Seen: []domain.HistoryEntry{
			{MessageID: "<broken@x>", Subject: "Битая запись", Processed: "2026-12-05T19:00:00Z"},
			entry("61", "<ok@x>", "2026-12-05T19:01:00Z"),
		},
	})
	if err != nil {
		t.Fatalf("import must skip a broken entry, not fail: %v", err)
	}
	if inserted != 1 {
		t.Fatalf("inserted=%d, want the readable entry only", inserted)
	}
	if count, _ := store.Count(ctx); count != 1 {
		t.Fatalf("count=%d", count)
	}
	ids, err := store.SeenMessageIDs(ctx)
	if err != nil || !ids["ok@x"] || ids["broken@x"] {
		t.Fatalf("ids=%v err=%v", ids, err)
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
