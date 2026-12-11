// Package gmail builds the Gmail links and search queries MailLens stores.
//
// A direct message link needs the X-GM-MSGID value Gmail exposes over IMAP.
// When the server does not return it, the package falls back to a search query
// that names the message as precisely as the stored headers allow.
package gmail

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/Fridmak/maillens/internal/domain"
)

const (
	// searchBase opens Gmail with a search query in the default account.
	searchBase = "https://mail.google.com/mail/u/0/#search/"
	// messageBase opens one message by its X-GM-MSGID in the default account.
	messageBase = "https://mail.google.com/mail/u/0/#all/"
	// accountBase carries authuser, so the link opens the mailbox it belongs
	// to even when several Gmail accounts are signed in.
	accountBase = "https://mail.google.com/mail/?authuser="
)

// Ref is one message resolved to its Gmail identifiers.
type Ref struct {
	// ID is the lower-case hexadecimal X-GM-MSGID.
	ID string
	// Link opens the message directly in the account that resolved it.
	Link string
}

// HexID formats a numeric X-GM-MSGID as the lower-case hexadecimal token
// Gmail expects in a message URL.
func HexID(id uint64) string {
	return strconv.FormatUint(id, 16)
}

// DirectLink builds a URL that opens one Gmail message by its X-GM-MSGID.
//
// An empty accountEmail falls back to the default Gmail account. Gmail expects
// the identifier in lower-case hexadecimal; the value is normalized so a
// caller cannot produce a link that silently opens nothing.
func DirectLink(hexID, accountEmail string) string {
	base := messageBase
	if email := strings.TrimSpace(accountEmail); email != "" {
		base = accountBase + url.QueryEscape(email) + "#all/"
	}
	return base + strings.ToLower(strings.TrimSpace(hexID))
}

// SearchLink builds a Gmail search URL for a query.
//
// An empty accountEmail falls back to the default Gmail account. Spaces are
// written as %20, matching the links stored by earlier versions.
func SearchLink(query, accountEmail string) string {
	base := searchBase
	if email := strings.TrimSpace(accountEmail); email != "" {
		base = accountBase + url.QueryEscape(email) + "#search/"
	}
	return base + strings.ReplaceAll(url.QueryEscape(query), "+", "%20")
}

// SearchQuery builds the most precise Gmail search query for one message.
//
// A usable RFC 822 Message-ID is the exact key. Gmail sometimes exposes a
// synthetic ID such as "...SMTPIN_ADDED_BROKEN@mx.google.com" for a message
// accepted without a real header; searching for it opens nothing, so the query
// falls back to the sender domain and the quoted subject.
func SearchQuery(messageID, subject, from string) string {
	if UsableMessageID(messageID) {
		return "rfc822msgid:" + strings.TrimSpace(messageID)
	}
	parts := make([]string, 0, 2)
	if sender := searchSender(from); sender != "" {
		parts = append(parts, "from:("+sender+")")
	}
	subject = strings.TrimSpace(subject)
	if subject == domain.NoSubject {
		// The placeholder is MailLens display text, not a real subject;
		// searching for it would never match the message.
		subject = ""
	}
	if subject != "" {
		parts = append(parts, "subject:(\""+quote(subject)+"\")")
	}
	if len(parts) > 0 {
		return strings.Join(parts, " ")
	}
	return subject
}

// UsableMessageID reports whether a Message-ID can be used in Gmail search.
//
// Gmail sometimes exposes synthetic IDs such as
// "...SMTPIN_ADDED_BROKEN@mx.google.com" for messages accepted without a valid
// Message-ID header. Searching for them does not open the message.
func UsableMessageID(messageID string) bool {
	messageID = strings.TrimSpace(messageID)
	if messageID == "" {
		return false
	}
	lower := strings.ToLower(messageID)
	if strings.Contains(lower, "smtp_in_added_broken") || strings.Contains(lower, "smtpin_added_broken") {
		return false
	}
	return !strings.HasSuffix(lower, "@mx.google.com")
}

// searchSender extracts a stable sender token for Gmail search: the address
// domain when the header carries one, otherwise the raw value.
func searchSender(from string) string {
	from = strings.TrimSpace(from)
	if from == "" {
		return ""
	}
	if start := strings.LastIndex(from, "<"); start >= 0 {
		if end := strings.LastIndex(from, ">"); end > start+1 {
			from = from[start+1 : end]
		}
	}
	from = strings.TrimSpace(strings.Trim(from, "\"' "))
	if from == "" {
		return ""
	}
	if at := strings.LastIndex(from, "@"); at > 0 && at < len(from)-1 {
		if domain := strings.ToLower(strings.TrimSpace(from[at+1:])); domain != "" {
			return domain
		}
	}
	return from
}

// quote escapes a value used inside a quoted Gmail search term.
func quote(value string) string {
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, "\"", "\\\"")
	return value
}
