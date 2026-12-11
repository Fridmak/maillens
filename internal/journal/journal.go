// Package journal defines the processed-mail storage used by the digest service.
//
// The digest service depends only on this interface, so the concrete storage
// (SQLite in production, an in-memory fake in tests) stays replaceable.
package journal

import (
	"context"
	"strings"

	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/gmail"
)

// NormalizeMessageID returns the canonical storage form of a Message-ID.
//
// The IMAP client trims the surrounding angle brackets when it reads the
// Message-ID header, while a legacy state.json kept them verbatim. The journal
// must use one form, so an imported "<id>" and a fetched "id" name the same
// letter. Surrounding whitespace and any number of leading or trailing angle
// brackets are removed; the result is empty when the value carries no ID.
func NormalizeMessageID(value string) string {
	return strings.Trim(value, "<> \t\r\n")
}

// Journal stores processed messages and the mailbox UIDVALIDITY.
type Journal interface {
	// UIDValidity returns the stored mailbox UIDVALIDITY, or an empty string.
	UIDValidity(ctx context.Context) (string, error)
	// SetUIDValidity stores the mailbox UIDVALIDITY.
	SetUIDValidity(ctx context.Context, value string) error
	// Reset removes every UID-scoped processed record; used when UIDVALIDITY
	// changes. Only Message-IDs of letters the user explicitly marked as read
	// survive the reset: a card that a run merely journaled describes mail the
	// user never acted on and must be shown again under its new UID.
	Reset(ctx context.Context) error
	// SeenUIDs returns processed IMAP uids.
	SeenUIDs(ctx context.Context) (map[string]bool, error)
	// SeenMessageIDs returns the Message-IDs known to the current journal plus
	// the user-marked IDs that outlive a reset.
	SeenMessageIDs(ctx context.Context) (map[string]bool, error)
	// Contains reports whether the uid is already processed.
	Contains(ctx context.Context, uid string) (bool, error)
	// MarkProcessed stores one record the user marked as read. It keeps the
	// Message-ID across Reset and reports whether a new row was inserted.
	MarkProcessed(ctx context.Context, entry domain.HistoryEntry) (bool, error)
	// AddProcessed stores several records of a digest run in one transaction.
	// The Message-IDs stay scoped to the current UIDVALIDITY and do not survive
	// Reset.
	AddProcessed(ctx context.Context, entries []domain.HistoryEntry) (int, error)
	// AddMarked stores several records the user marked as read in one
	// transaction and keeps their Message-IDs across Reset.
	AddMarked(ctx context.Context, entries []domain.HistoryEntry) (int, error)
	// History returns the newest records first.
	History(ctx context.Context, limit int) ([]domain.HistoryEntry, error)
	// Count returns the number of processed records.
	Count(ctx context.Context) (int, error)
	// MissingGmailIDs returns the UIDs of stored records without a Gmail
	// identifier, newest first. A positive limit bounds the batch.
	MissingGmailIDs(ctx context.Context, limit int) ([]string, error)
	// SetGmailIDs stores resolved Gmail references by UID. It rewrites the
	// link of every matched record, so an old search link becomes the direct
	// one; UIDs without a resolved reference are left untouched.
	SetGmailIDs(ctx context.Context, refs map[string]gmail.Ref) error
}
