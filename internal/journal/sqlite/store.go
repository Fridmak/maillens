// Package sqlite stores the MailLens journal in a local SQLite database.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	_ "modernc.org/sqlite" // pure-Go driver, works on Windows and Android

	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/journal"
)

// Store is a SQLite-backed journal.
type Store struct {
	db   *sql.DB
	path string
}

var _ journal.Journal = (*Store)(nil)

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
    processed_at TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS mails_message_id
    ON mails(message_id) WHERE message_id IS NOT NULL AND message_id <> '';
CREATE INDEX IF NOT EXISTS mails_processed_at ON mails(processed_at);
`

// Open opens or creates the database and applies the schema.
func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("sqlite: database path is empty")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("sqlite: open %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA busy_timeout=5000",
		"PRAGMA foreign_keys=ON",
	} {
		if _, err := db.Exec(pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("sqlite: %s: %w", pragma, err)
		}
	}
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("sqlite: apply schema: %w", err)
	}
	return &Store{db: db, path: path}, nil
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

// Reset removes every processed record.
func (s *Store) Reset(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM mails`); err != nil {
		return fmt.Errorf("sqlite: reset journal: %w", err)
	}
	return nil
}

// SeenUIDs returns processed IMAP uids.
func (s *Store) SeenUIDs(ctx context.Context) (map[string]bool, error) {
	return s.stringSet(ctx, `SELECT uid FROM mails WHERE uid <> ''`)
}

// SeenMessageIDs returns processed Message-IDs.
func (s *Store) SeenMessageIDs(ctx context.Context) (map[string]bool, error) {
	return s.stringSet(ctx, `SELECT message_id FROM mails WHERE message_id IS NOT NULL AND message_id <> ''`)
}

func (s *Store) stringSet(ctx context.Context, query string) (map[string]bool, error) {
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
func (s *Store) MarkProcessed(ctx context.Context, entry domain.HistoryEntry) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("sqlite: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	created, err := markProcessed(ctx, tx, entry)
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
func markProcessed(ctx context.Context, exec executor, entry domain.HistoryEntry) (bool, error) {
	if strings.TrimSpace(entry.UID) == "" {
		return false, errors.New("sqlite: uid is empty")
	}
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
		if _, err := exec.ExecContext(ctx, `
			UPDATE mails SET
				message_id = CASE WHEN message_id = '' THEN ? ELSE message_id END,
				summary    = CASE WHEN summary = '' THEN ? ELSE summary END,
				action     = CASE WHEN action = '' THEN ? ELSE action END,
				link       = CASE WHEN link = '' THEN ? ELSE link END
			WHERE uid = ?`,
			entry.MessageID, entry.Summary, entry.Action, entry.Link, existingUID); err != nil {
			return false, fmt.Errorf("sqlite: update %s: %w", existingUID, err)
		}
		return false, nil
	case errors.Is(err, sql.ErrNoRows):
		if _, err := exec.ExecContext(ctx, `
			INSERT INTO mails(uid, message_id, subject, from_addr, mail_date, importance,
			                  category, summary, action, link, processed_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			entry.UID, entry.MessageID, entry.Subject, "", entry.Date, string(entry.Importance),
			string(entry.Category), entry.Summary, entry.Action, entry.Link, entry.Processed); err != nil {
			return false, fmt.Errorf("sqlite: insert %s: %w", entry.UID, err)
		}
		return true, nil
	default:
		return false, fmt.Errorf("sqlite: lookup %s: %w", entry.UID, err)
	}
}

// AddProcessed stores several records in one transaction.
func (s *Store) AddProcessed(ctx context.Context, entries []domain.HistoryEntry) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("sqlite: begin batch: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	inserted := 0
	for _, entry := range entries {
		created, err := markProcessed(ctx, tx, entry)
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
	query := `SELECT uid, message_id, subject, mail_date, importance, category,
	                 summary, action, link, processed_at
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
		if err := rows.Scan(&entry.UID, &messageID, &entry.Subject, &entry.Date,
			&entry.Importance, &entry.Category, &entry.Summary, &entry.Action,
			&entry.Link, &entry.Processed); err != nil {
			return nil, fmt.Errorf("sqlite: scan history: %w", err)
		}
		if messageID.Valid {
			entry.MessageID = messageID.String
		}
		result = append(result, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: iterate history: %w", err)
	}
	return result, nil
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
// A non-empty database is left untouched, so the import is safe to run on every
// start: it only happens once, right after the migration.
func (s *Store) ImportState(ctx context.Context, state domain.State) (int, error) {
	count, err := s.Count(ctx)
	if err != nil {
		return 0, err
	}
	if count > 0 || len(state.Seen) == 0 {
		return 0, nil
	}
	inserted, err := s.AddProcessed(ctx, state.Seen)
	if err != nil {
		return inserted, err
	}
	if state.UIDValidity != "" {
		if err := s.SetUIDValidity(ctx, state.UIDValidity); err != nil {
			return inserted, err
		}
	}
	return inserted, nil
}
