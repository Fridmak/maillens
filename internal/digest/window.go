package digest

import (
	"strings"
	"time"

	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/gmail"
	"github.com/Fridmak/maillens/internal/journal"
	"github.com/Fridmak/maillens/internal/maildate"
	"github.com/Fridmak/maillens/internal/timewindow"
)

// FilterByWindow keeps the cards whose date falls inside window.
//
// Cards with an unparseable date stay visible: losing mail because a Date
// header is broken would be worse than showing it.
func FilterByWindow(items []domain.Item, window timewindow.Window) []domain.Item {
	if !window.Valid() {
		return append([]domain.Item{}, items...)
	}
	visible := make([]domain.Item, 0, len(items))
	for _, item := range items {
		moment, ok := maildate.Parse(item.Date, window.Location)
		if !ok || window.Contains(moment) {
			visible = append(visible, item)
		}
	}
	return visible
}

// VisibleItems returns the stored cards the user should see for window.
//
// The rule is the one from timewindow.Window.FiltersDisplay: a rolling
// lookback limits fetching only, so cards collected earlier stay visible until
// the user marks them as read. A fixed cutoff is an explicit display filter,
// so cards dated before it are hidden. Cards with an unparseable date are kept
// either way, because a broken Date header must not remove mail.
//
// Both the digest run and the page read path call this function, so they cannot
// disagree about which stored cards are visible.
func VisibleItems(items []domain.Item, window timewindow.Window) []domain.Item {
	if !window.FiltersDisplay() {
		return append([]domain.Item{}, items...)
	}
	return FilterByWindow(items, window)
}

// filterWindow is the package-internal name of VisibleItems.
func filterWindow(items []domain.Item, window timewindow.Window) []domain.Item {
	return VisibleItems(items, window)
}

// selectWindow drops fetched messages outside the window before they reach
// the model or the journal.
func selectWindow(messages []domain.Message, window timewindow.Window) []domain.Message {
	if !window.Valid() {
		return messages
	}
	kept := make([]domain.Message, 0, len(messages))
	for _, message := range messages {
		if !window.Contains(message.Date) {
			continue
		}
		kept = append(kept, message)
	}
	return kept
}

// filterByCutoff is the legacy string-based filter used by mark operations.
//
// Deprecated: callers should resolve a timewindow.Window and use
// FilterByWindow, so the cutoff is interpreted in the user's zone.
func filterByCutoff(items []domain.Item, cutoff string) []domain.Item {
	if strings.TrimSpace(cutoff) == "" {
		return append([]domain.Item{}, items...)
	}
	window, err := timewindow.Resolve(time.Now(), time.Local, cutoff, 7)
	if err != nil {
		return append([]domain.Item{}, items...)
	}
	return FilterByWindow(items, window)
}

// mergeItems keeps the fresh cards first and appends older cards that are
// still visible in the previous digest. It deduplicates by UID and Message-ID,
// so a re-fetched message does not create a second card.
func mergeItems(fresh, previous []domain.Item) []domain.Item {
	merged := make([]domain.Item, 0, len(fresh)+len(previous))
	seenUID := make(map[string]bool, len(fresh)+len(previous))
	seenID := make(map[string]bool, len(fresh)+len(previous))
	add := func(item domain.Item) {
		if item.UID != "" && seenUID[item.UID] {
			return
		}
		canonicalID := journal.NormalizeMessageID(item.MessageID)
		if canonicalID != "" && seenID[canonicalID] {
			return
		}
		if item.UID != "" {
			seenUID[item.UID] = true
		}
		if canonicalID != "" {
			seenID[canonicalID] = true
		}
		item.Index = len(merged) + 1
		if item.Search == "" {
			item.Search = gmail.SearchQuery(item.MessageID, item.Subject, item.From)
		}
		merged = append(merged, item)
	}
	for _, item := range fresh {
		add(item)
	}
	for _, item := range previous {
		add(item)
	}
	return merged
}

func attach(items []domain.Item, messages []domain.Message, start int) {
	for i := range items {
		items[i].Index = start + i + 1
		if i < len(messages) {
			items[i].UID = messages[i].UID
			items[i].MessageID = messages[i].MessageID
			items[i].Link = messages[i].Link
			items[i].GmailID = messages[i].GmailID
			if items[i].Subject == "" {
				items[i].Subject = messages[i].Subject
			}
			if items[i].From == "" {
				items[i].From = messages[i].From
			}
		}
		items[i].Search = gmail.SearchQuery(items[i].MessageID, items[i].Subject, items[i].From)
	}
}

// FillSearchQueries sets the Gmail search query of every card and history
// row and rebuilds a missing link with the account attached to the digest.
//
// Pages and the digest API build their copy text from this field. Recomputing
// it on read keeps a digest written by an older version usable without a new
// run, and a stored query cannot go stale when only the query rules change.
// Stored links are never overwritten; a missing link falls back to the
// direct Gmail ID link, then to the search link, both carrying authuser of
// the digest account when one is attached.
func FillSearchQueries(d *domain.Digest) {
	if d == nil {
		return
	}
	for i := range d.Items {
		d.Items[i].Search = gmail.SearchQuery(d.Items[i].MessageID, d.Items[i].Subject, d.Items[i].From)
		if d.Items[i].Link == "" {
			d.Items[i].Link = fallbackLink(d.Items[i].GmailID, d.Items[i].Search, d.AccountEmail)
		}
	}
	for i := range d.History {
		d.History[i].Search = gmail.SearchQuery(d.History[i].MessageID, d.History[i].Subject, d.History[i].From)
		if d.History[i].Link == "" {
			d.History[i].Link = fallbackLink(d.History[i].GmailID, d.History[i].Search, d.AccountEmail)
		}
	}
}

// fallbackLink rebuilds a missing Gmail link for one card.
//
// The direct link wins when a Gmail ID is known; otherwise the search query
// is the fallback. An empty account email produces a default-account link.
func fallbackLink(gmailID, search, accountEmail string) string {
	if gmailID != "" {
		return gmail.DirectLink(gmailID, accountEmail)
	}
	if search != "" {
		return gmail.SearchLink(search, accountEmail)
	}
	return ""
}
