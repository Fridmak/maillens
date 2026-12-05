// Package journal defines the processed-mail storage used by the digest service.
//
// The digest service depends only on this interface, so the concrete storage
// (SQLite in production, an in-memory fake in tests) stays replaceable.
package journal

import (
	"context"

	"github.com/Fridmak/maillens/internal/domain"
)

// Journal stores processed messages and the mailbox UIDVALIDITY.
type Journal interface {
	// UIDValidity returns the stored mailbox UIDVALIDITY, or an empty string.
	UIDValidity(ctx context.Context) (string, error)
	// SetUIDValidity stores the mailbox UIDVALIDITY.
	SetUIDValidity(ctx context.Context, value string) error
	// Reset removes every processed record; used when UIDVALIDITY changes.
	Reset(ctx context.Context) error
	// SeenUIDs returns processed IMAP uids.
	SeenUIDs(ctx context.Context) (map[string]bool, error)
	// SeenMessageIDs returns processed Message-IDs.
	SeenMessageIDs(ctx context.Context) (map[string]bool, error)
	// Contains reports whether the uid is already processed.
	Contains(ctx context.Context, uid string) (bool, error)
	// MarkProcessed stores one record idempotently by uid and Message-ID and
	// reports whether a new row was inserted.
	MarkProcessed(ctx context.Context, entry domain.HistoryEntry) (bool, error)
	// AddProcessed stores several records in one transaction.
	AddProcessed(ctx context.Context, entries []domain.HistoryEntry) (int, error)
	// History returns the newest records first.
	History(ctx context.Context, limit int) ([]domain.HistoryEntry, error)
	// Count returns the number of processed records.
	Count(ctx context.Context) (int, error)
}
