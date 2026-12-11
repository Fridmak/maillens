// Package sqlite stores the MailLens journal in a local SQLite database.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver, works on Windows and Android

	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/gmail"
	"github.com/Fridmak/maillens/internal/journal"
)

// Store is a SQLite-backed journal.
type Store struct {
	db   *sql.DB
	path string
}

var _ journal.Journal = (*Store)(nil)

// schema creates the tables and the non-unique indexes. The unique Message-ID
// index is created only after migrateMessageIDs has canonicalized the stored
// IDs and removed duplicates, because a legacy database may violate it.
const schema = `
CREATE TABLE IF NOT EXISTS meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS mails (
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
    gmail_id     TEXT NOT NULL DEFAULT '',
    processed_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS mails_processed_at ON mails(processed_at);
CREATE TABLE IF NOT EXISTS seen_message_ids (
    message_id TEXT PRIMARY KEY
);
`

// uniqueMessageIDIndex guarantees one journal row per non-empty Message-ID.
const uniqueMessageIDIndex = `
CREATE UNIQUE INDEX IF NOT EXISTS mails_message_id
    ON mails(message_id) WHERE message_id IS NOT NULL AND message_id <> ''`

// messageIDMigrationVersion is the PRAGMA user_version stamped once the
// Message-ID canonicalization migration has run. Later opens skip the
// full-table deduplication scan.
const messageIDMigrationVersion = 2

// deduplicateMessageIDs removes every row that has a newer row with the same
// non-empty Message-ID. processed_at orders the rows, rowid breaks ties.
const deduplicateMessageIDs = `
DELETE FROM mails
WHERE message_id IS NOT NULL AND message_id <> ''
  AND EXISTS (
      SELECT 1 FROM mails AS keeper
      WHERE keeper.message_id = mails.message_id
        AND (keeper.processed_at > mails.processed_at
             OR (keeper.processed_at = mails.processed_at AND keeper.rowid > mails.rowid))
  )`

// Open opens or creates the database and applies the schema.
func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("sqlite: database path is empty")
	}
	if strings.ContainsAny(path, "?#") {
		return nil, fmt.Errorf("sqlite: path must not contain '?' or '#': %s", path)
	}
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, fmt.Errorf("sqlite: open %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("sqlite: apply schema: %w", err)
	}
	if err := migrateGmailID(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := migrateMessageIDs(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	// The journal contains mail subjects and summaries; keep it user-only.
	// The WAL sidecar files hold the same bodies, so they get the same mode.
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Chmod(path+suffix, 0o600); err != nil && !errors.Is(err, os.ErrPermission) && !errors.Is(err, os.ErrNotExist) {
			_ = db.Close()
			return nil, fmt.Errorf("sqlite: chmod %s: %w", path+suffix, err)
		}
	}
	return &Store{db: db, path: path}, nil
}

// dsn builds a connection string with per-connection pragmas.
//
// PRAGMAs issued through Exec apply to one pooled connection only; putting them
// in the DSN keeps WAL and busy_timeout after a reconnect.
func dsn(path string) string {
	return "file:" + filepath.ToSlash(path) +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
}

// migrateMessageIDs canonicalizes legacy Message-IDs, normalizes the durable
// mark table and removes duplicate mails before the unique index is created.
//
// A journal written by an older version stored Message-IDs verbatim, so the
// same letter could be present as both "<id>" and "id". The unique index on
// the raw column would also fail to build on a database that already held
// duplicate non-empty IDs, leaving the application unable to start. The newest
// row of every duplicate group survives, because it describes the latest state
// of that letter.
//
// The migration is stamped with PRAGMA user_version; later opens only ensure
// the index exists instead of rescanning the whole table on every start.
func migrateMessageIDs(db *sql.DB) error {
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("sqlite: read user version: %w", err)
	}
	if version >= messageIDMigrationVersion {
		if _, err := db.Exec(uniqueMessageIDIndex); err != nil {
			return fmt.Errorf("sqlite: create message id index: %w", err)
		}
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("sqlite: begin message id migration: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	updates, err := messageIDUpdates(tx)
	if err != nil {
		return err
	}
	if len(updates) > 0 {
		// Rewriting IDs may collide with an existing canonical row, so the
		// unique index must be out of the way until duplicates are removed.
		if _, err := tx.Exec(`DROP INDEX IF EXISTS mails_message_id`); err != nil {
			return fmt.Errorf("sqlite: drop message id index: %w", err)
		}
		for _, update := range updates {
			if _, err := tx.Exec(
				`UPDATE mails SET message_id = ? WHERE uid = ?`, update.messageID, update.uid); err != nil {
				return fmt.Errorf("sqlite: normalize message id of %s: %w", update.uid, err)
			}
		}
	}
	if err := normalizeSeenMessageIDs(tx); err != nil {
		return err
	}
	if _, err := tx.Exec(deduplicateMessageIDs); err != nil {
		return fmt.Errorf("sqlite: deduplicate message ids: %w", err)
	}
	if _, err := tx.Exec(uniqueMessageIDIndex); err != nil {
		return fmt.Errorf("sqlite: create message id index: %w", err)
	}
	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, messageIDMigrationVersion)); err != nil {
		return fmt.Errorf("sqlite: stamp user version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: commit message id migration: %w", err)
	}
	return nil
}

// migrateGmailID adds the Gmail identifier column to a database written before
// the column existed. CREATE TABLE IF NOT EXISTS does not alter an existing
// table, so the column is added explicitly; every old row then gets an empty
// value and is backfilled on a later digest run.
func migrateGmailID(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(mails)`)
	if err != nil {
		return fmt.Errorf("sqlite: inspect mails: %w", err)
	}
	found := false
	for rows.Next() {
		var name string
		// Only the column name matters; the remaining PRAGMA fields are
		// scanned into throwaway values so the row can be read at all.
		if err := rows.Scan(new(int), &name, new(string), new(int), new(sql.NullString), new(int)); err != nil {
			_ = rows.Close()
			return fmt.Errorf("sqlite: scan mails column: %w", err)
		}
		if name == "gmail_id" {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("sqlite: iterate mails columns: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("sqlite: close mails columns: %w", err)
	}
	if found {
		return nil
	}
	if _, err := db.Exec(
		`ALTER TABLE mails ADD COLUMN gmail_id TEXT NOT NULL DEFAULT ''`); err != nil {
		return fmt.Errorf("sqlite: add gmail id column: %w", err)
	}
	return nil
}

// messageIDUpdate is one stored Message-ID that needs its canonical form.
type messageIDUpdate struct {
	uid       string
	messageID string
}

// messageIDUpdates collects the rows whose Message-ID is not canonical yet.
func messageIDUpdates(tx *sql.Tx) ([]messageIDUpdate, error) {
	rows, err := tx.Query(
		`SELECT uid, message_id FROM mails WHERE message_id IS NOT NULL AND message_id <> ''`)
	if err != nil {
		return nil, fmt.Errorf("sqlite: scan legacy message ids: %w", err)
	}
	defer rows.Close()
	var updates []messageIDUpdate
	for rows.Next() {
		var uid, stored string
		if err := rows.Scan(&uid, &stored); err != nil {
			return nil, fmt.Errorf("sqlite: scan legacy message id: %w", err)
		}
		if normalized := journal.NormalizeMessageID(stored); normalized != stored {
			updates = append(updates, messageIDUpdate{uid: uid, messageID: normalized})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: iterate legacy message ids: %w", err)
	}
	return updates, nil
}

// normalizeSeenMessageIDs rewrites the durable mark table into canonical IDs.
//
// The table has a primary key on the raw value, so "<id>" and "id" can coexist
// in a legacy database. A full rewrite merges them into one row.
func normalizeSeenMessageIDs(tx *sql.Tx) error {
	rows, err := tx.Query(`SELECT message_id FROM seen_message_ids`)
	if err != nil {
		return fmt.Errorf("sqlite: scan seen message ids: %w", err)
	}
	defer rows.Close()
	ids := make(map[string]bool)
	changed := false
	for rows.Next() {
		var stored string
		if err := rows.Scan(&stored); err != nil {
			return fmt.Errorf("sqlite: scan seen message id: %w", err)
		}
		normalized := journal.NormalizeMessageID(stored)
		if normalized != stored {
			changed = true
		}
		if normalized != "" {
			ids[normalized] = true
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("sqlite: iterate seen message ids: %w", err)
	}
	if !changed {
		return nil
	}
	if _, err := tx.Exec(`DELETE FROM seen_message_ids`); err != nil {
		return fmt.Errorf("sqlite: clear seen message ids: %w", err)
	}
	for id := range ids {
		if _, err := tx.Exec(
			`INSERT OR IGNORE INTO seen_message_ids(message_id) VALUES(?)`, id); err != nil {
			return fmt.Errorf("sqlite: store normalized message id %s: %w", id, err)
		}
	}
	return nil
}

// Close releases the database handle.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Path returns the database file path.
func (s *Store) Path() string { return s.path }

// UIDValidity returns the stored mailbox UIDVALIDITY.
func (s *Store) UIDValidity(ctx context.Context) (string, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'uidvalidity'`).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("sqlite: read uidvalidity: %w", err)
	}
	return value, nil
}

// SetUIDValidity stores the mailbox UIDVALIDITY.
func (s *Store) SetUIDValidity(ctx context.Context, value string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO meta(key, value) VALUES('uidvalidity', ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, value)
	if err != nil {
		return fmt.Errorf("sqlite: store uidvalidity: %w", err)
	}
	return nil
}

// Reset removes every processed record that belongs to the current
// UIDVALIDITY.
//
// Only Message-IDs the user marked as read are stored separately and survive
// the reset. A card that was merely shown and journaled by a run must return
// under its new UID, because the user never acted on it.
func (s *Store) Reset(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM mails`); err != nil {
		return fmt.Errorf("sqlite: reset journal: %w", err)
	}
	return nil
}

// SeenUIDs returns processed IMAP uids.
func (s *Store) SeenUIDs(ctx context.Context) (map[string]bool, error) {
	return s.stringSet(ctx, `SELECT uid FROM mails WHERE uid <> ''`, nil)
}

// SeenMessageIDs returns the Message-IDs known to the current journal plus the
// ones the user marked as read.
//
// The union matters: rows in mails describe the current UIDVALIDITY, while
// seen_message_ids keeps the user's marks across a reset. Every value is
// canonicalized before it enters the set, so a legacy bracketed ID still
// matches the ID the IMAP client returns.
func (s *Store) SeenMessageIDs(ctx context.Context) (map[string]bool, error) {
	return s.stringSet(ctx, `
		SELECT message_id FROM mails WHERE message_id IS NOT NULL AND message_id <> ''
		UNION
		SELECT message_id FROM seen_message_ids WHERE message_id <> ''`,
		journal.NormalizeMessageID)
}

// stringSet scans a one-column query into a set. A non-nil canonicalize maps
// each value before insertion and drops values that become empty.
func (s *Store) stringSet(
	ctx context.Context, query string, canonicalize func(string) string,
) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("sqlite: query set: %w", err)
	}
	defer rows.Close()
	result := make(map[string]bool)
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, fmt.Errorf("sqlite: scan set: %w", err)
		}
		if canonicalize != nil {
			value = canonicalize(value)
		}
		if value == "" {
			continue
		}
		result[value] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: iterate set: %w", err)
	}
	return result, nil
}

// Contains reports whether the uid is already processed.
func (s *Store) Contains(ctx context.Context, uid string) (bool, error) {
	var exists int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM mails WHERE uid = ? LIMIT 1`, uid).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("sqlite: contains %s: %w", uid, err)
	}
	return true, nil
}

// MarkProcessed stores one record idempotently by uid and Message-ID.
//
// It is a mark path: the Message-ID is also kept in seen_message_ids, so the
// letter stays deduplicated after a UIDVALIDITY reset.
func (s *Store) MarkProcessed(ctx context.Context, entry domain.HistoryEntry) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("sqlite: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	created, err := markProcessed(ctx, tx, entry, true)
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("sqlite: commit: %w", err)
	}
	return created, nil
}

// executor is the subset shared by *sql.DB and *sql.Tx.
type executor interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// markProcessed inserts or enriches one record inside the given executor.
//
// The Message-ID is canonicalized before any lookup or write, so "<id>" and
// "id" describe the same letter. remember controls the durable Message-ID row.
// Only the user's explicit mark passes true: a card that a run merely
// journaled must return after a UIDVALIDITY reset, because the user never
// acted on it.
func markProcessed(ctx context.Context, exec executor, entry domain.HistoryEntry, remember bool) (bool, error) {
	if strings.TrimSpace(entry.UID) == "" {
		return false, errors.New("sqlite: uid is empty")
	}
	entry.MessageID = journal.NormalizeMessageID(entry.MessageID)
	entry.Processed = normalizeTime(entry.Processed)
	created := false
	var existingUID string
	query := `SELECT uid FROM mails WHERE uid = ?`
	args := []any{entry.UID}
	if entry.MessageID != "" {
		query = `SELECT uid FROM mails WHERE uid = ? OR (message_id = ? AND message_id <> '')`
		args = append(args, entry.MessageID)
	}
	err := exec.QueryRowContext(ctx, query, args...).Scan(&existingUID)
	switch {
	case err == nil:
		if err := enrichRow(ctx, exec, existingUID, entry); err != nil {
			return false, err
		}
	case errors.Is(err, sql.ErrNoRows):
		if _, err := exec.ExecContext(ctx, `
			INSERT INTO mails(uid, message_id, subject, from_addr, mail_date, importance,
			                  category, summary, action, link, gmail_id, processed_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			entry.UID, entry.MessageID, entry.Subject, entry.From, entry.Date, string(entry.Importance),
			string(entry.Category), entry.Summary, entry.Action, entry.Link, entry.GmailID,
			entry.Processed); err != nil {
			// A concurrent writer may have inserted the same Message-ID under a
			// different uid between the SELECT and the INSERT.
			var conflictUID string
			lookupErr := exec.QueryRowContext(ctx,
				`SELECT uid FROM mails WHERE message_id = ? AND message_id <> ''`,
				entry.MessageID).Scan(&conflictUID)
			if entry.MessageID == "" || lookupErr != nil {
				return false, fmt.Errorf("sqlite: insert %s: %w", entry.UID, err)
			}
			if err := enrichRow(ctx, exec, conflictUID, entry); err != nil {
				return false, err
			}
		} else {
			created = true
		}
	default:
		return false, fmt.Errorf("sqlite: lookup %s: %w", entry.UID, err)
	}
	if remember {
		if err := rememberMessageID(ctx, exec, entry.MessageID); err != nil {
			return false, err
		}
	}
	return created, nil
}

// rememberMessageID records the canonical Message-ID of a letter the user
// marked as read, so the dedup row outlives a journal reset. An empty id is
// ignored. The same canonical form is kept in mails and in seen_message_ids.
func rememberMessageID(ctx context.Context, exec executor, messageID string) error {
	messageID = journal.NormalizeMessageID(messageID)
	if messageID == "" {
		return nil
	}
	if _, err := exec.ExecContext(ctx,
		`INSERT OR IGNORE INTO seen_message_ids(message_id) VALUES(?)`, messageID); err != nil {
		return fmt.Errorf("sqlite: remember message id %s: %w", messageID, err)
	}
	return nil
}

// enrichRow fills empty fields of an existing record without overwriting data.
func enrichRow(ctx context.Context, exec executor, uid string, entry domain.HistoryEntry) error {
	if _, err := exec.ExecContext(ctx, `
		UPDATE mails SET
			message_id = CASE WHEN message_id = '' THEN ? ELSE message_id END,
			summary    = CASE WHEN summary = '' THEN ? ELSE summary END,
			action     = CASE WHEN action = '' THEN ? ELSE action END,
			link       = CASE WHEN link = '' THEN ? ELSE link END,
			from_addr  = CASE WHEN from_addr = '' THEN ? ELSE from_addr END,
			gmail_id   = CASE WHEN gmail_id = '' THEN ? ELSE gmail_id END
		WHERE uid = ?`,
		entry.MessageID, entry.Summary, entry.Action, entry.Link, entry.From, entry.GmailID, uid); err != nil {
		return fmt.Errorf("sqlite: update %s: %w", uid, err)
	}
	return nil
}

// normalizeTime stores timestamps in UTC so lexical ordering matches time order.
func normalizeTime(value string) string {
	moment, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return value
	}
	return moment.UTC().Format(time.RFC3339)
}

// AddProcessed stores several records of a digest run in one transaction.
//
// The Message-IDs stay scoped to the current UIDVALIDITY: a shown but unread
// card must come back after a reset, so this path never fills
// seen_message_ids. Use AddMarked for the user's explicit mark.
func (s *Store) AddProcessed(ctx context.Context, entries []domain.HistoryEntry) (int, error) {
	return s.add(ctx, entries, false)
}

// AddMarked stores several records the user marked as read in one transaction
// and keeps their Message-IDs across a UIDVALIDITY reset.
func (s *Store) AddMarked(ctx context.Context, entries []domain.HistoryEntry) (int, error) {
	return s.add(ctx, entries, true)
}

// add stores a batch inside one transaction; remember selects the durable
// Message-ID path.
func (s *Store) add(ctx context.Context, entries []domain.HistoryEntry, remember bool) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("sqlite: begin batch: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	inserted := 0
	for _, entry := range entries {
		created, err := markProcessed(ctx, tx, entry, remember)
		if err != nil {
			return inserted, err
		}
		if created {
			inserted++
		}
	}
	if err := tx.Commit(); err != nil {
		return inserted, fmt.Errorf("sqlite: commit batch: %w", err)
	}
	return inserted, nil
}

// History returns the newest records first.
func (s *Store) History(ctx context.Context, limit int) ([]domain.HistoryEntry, error) {
	query := `SELECT uid, message_id, subject, from_addr, mail_date, importance, category,
	                 summary, action, link, gmail_id, processed_at
	          FROM mails ORDER BY processed_at DESC, uid DESC`
	args := []any{}
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("sqlite: history: %w", err)
	}
	defer rows.Close()
	var result []domain.HistoryEntry
	for rows.Next() {
		var entry domain.HistoryEntry
		var messageID sql.NullString
		if err := rows.Scan(&entry.UID, &messageID, &entry.Subject, &entry.From, &entry.Date,
			&entry.Importance, &entry.Category, &entry.Summary, &entry.Action,
			&entry.Link, &entry.GmailID, &entry.Processed); err != nil {
			return nil, fmt.Errorf("sqlite: scan history: %w", err)
		}
		if messageID.Valid {
			entry.MessageID = journal.NormalizeMessageID(messageID.String)
		}
		result = append(result, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: iterate history: %w", err)
	}
	return result, nil
}

// MissingGmailIDs returns the UIDs of records that have no Gmail identifier,
// newest first. A positive limit bounds one backfill batch.
func (s *Store) MissingGmailIDs(ctx context.Context, limit int) ([]string, error) {
	query := `SELECT uid FROM mails
	          WHERE gmail_id = '' AND uid <> ''
	          ORDER BY processed_at DESC, uid DESC`
	args := []any{}
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("sqlite: missing gmail ids: %w", err)
	}
	defer rows.Close()
	var uids []string
	for rows.Next() {
		var uid string
		if err := rows.Scan(&uid); err != nil {
			return nil, fmt.Errorf("sqlite: scan missing gmail id: %w", err)
		}
		uids = append(uids, uid)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: iterate missing gmail ids: %w", err)
	}
	return uids, nil
}

// SetGmailIDs stores resolved Gmail references and replaces the stored links
// with their direct form.
//
// The update runs in one transaction, so a failed batch leaves every record as
// it was. A reference without both an identifier and a link is ignored instead
// of writing a link that opens nothing.
func (s *Store) SetGmailIDs(ctx context.Context, refs map[string]gmail.Ref) error {
	if len(refs) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: begin gmail ids: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for uid, ref := range refs {
		if strings.TrimSpace(uid) == "" || ref.ID == "" || ref.Link == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE mails SET gmail_id = ?, link = ? WHERE uid = ?`,
			ref.ID, ref.Link, uid); err != nil {
			return fmt.Errorf("sqlite: store gmail id of %s: %w", uid, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: commit gmail ids: %w", err)
	}
	return nil
}

// Count returns the number of processed records.
func (s *Store) Count(ctx context.Context) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM mails`).Scan(&count); err != nil {
		return 0, fmt.Errorf("sqlite: count: %w", err)
	}
	return count, nil
}

// ImportState fills an empty database from a legacy state.json value.
//
// The legacy state.json only recorded letters the user had already read, so
// every imported entry is written through the mark path and keeps its
// Message-ID across a later UIDVALIDITY reset.
//
// A non-empty journal is left untouched, so the import is safe to run on every
// start: it only happens once, right after the migration. Message-ID rows count
// as journal contents too, because they survive a UIDVALIDITY reset; without
// that check a later start would resurrect the old UID rows the reset removed.
//
// A corrupt legacy entry without a UID is skipped instead of failing the whole
// import: one broken record must not lose every readable one.
func (s *Store) ImportState(ctx context.Context, state domain.State) (int, error) {
	if len(state.Seen) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("sqlite: begin import: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var count int
	if err := tx.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM mails) + (SELECT COUNT(*) FROM seen_message_ids)`).Scan(&count); err != nil {
		return 0, fmt.Errorf("sqlite: count import: %w", err)
	}
	if count > 0 {
		return 0, nil
	}
	inserted := 0
	for _, entry := range state.Seen {
		if strings.TrimSpace(entry.UID) == "" {
			continue
		}
		created, err := markProcessed(ctx, tx, entry, true)
		if err != nil {
			return inserted, err
		}
		if created {
			inserted++
		}
	}
	if state.UIDValidity != "" {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO meta(key, value) VALUES('uidvalidity', ?)
			 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
			state.UIDValidity); err != nil {
			return inserted, fmt.Errorf("sqlite: import uidvalidity: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return inserted, fmt.Errorf("sqlite: commit import: %w", err)
	}
	return inserted, nil
}
