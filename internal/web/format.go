package web

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/maildate"
)

// CSS level names used by digest.css and digest.js.
const (
	levelHigh   = "high"
	levelMedium = "medium"
	levelLow    = "low"
)

// monthsShort holds the Russian abbreviated month names used in card dates.
var monthsShort = [...]string{
	"янв", "фев", "мар", "апр", "мая", "июн",
	"июл", "авг", "сен", "окт", "ноя", "дек",
}

// monthsFull holds the Russian genitive month names used in full dates.
var monthsFull = [...]string{
	"января", "февраля", "марта", "апреля", "мая", "июня",
	"июля", "августа", "сентября", "октября", "ноября", "декабря",
}

// fromPattern splits a From header into an optional display name and an
// address, matching the expression of the Python version.
var fromPattern = regexp.MustCompile(`^\s*"?([^"<]*?)"?\s*<([^>]+)>\s*$`)

// timeLayouts is kept for the legacy parser documentation; all formats are
// handled by internal/maildate.

// sender is a From header split into a display name and an address.
type sender struct {
	Name  string
	Email string
}

// levelOf maps an importance to the CSS class used by the page.
func levelOf(importance domain.Importance) string {
	switch importance {
	case domain.ImportanceHigh:
		return levelHigh
	case domain.ImportanceMedium:
		return levelMedium
	default:
		return levelLow
	}
}

// levelLabel returns the Russian label of a CSS level.
func levelLabel(level string) string {
	switch level {
	case levelHigh:
		return string(domain.ImportanceHigh)
	case levelMedium:
		return string(domain.ImportanceMedium)
	default:
		return string(domain.ImportanceLow)
	}
}

// badgeText returns the text of the importance badge.
func badgeText(importance domain.Importance) string {
	if strings.TrimSpace(string(importance)) == "" {
		return levelLabel(levelOf(importance))
	}
	return string(importance)
}

// parseFrom splits a From header into a display name and an address.
//
// A bare address or a bare name is returned as the name without an address.
// An empty display name falls back to the local part of the address, so a
// card never shows an empty sender line.
func parseFrom(raw string) sender {
	match := fromPattern.FindStringSubmatch(strings.TrimSpace(raw))
	if match == nil {
		return sender{Name: strings.TrimSpace(raw)}
	}
	name := strings.TrimSpace(match[1])
	email := strings.TrimSpace(match[2])
	if name == "" {
		name = email
		if at := strings.IndexByte(name, '@'); at > 0 {
			name = name[:at]
		}
	}
	return sender{Name: name, Email: email}
}

// pluralRU returns the Russian plural form for count.
//
// The count is treated as non-negative, so a negative value selects many.
func pluralRU(count int, one, few, many string) string {
	if count < 0 {
		count = -count
	}
	last := count % 10
	lastTwo := count % 100
	switch {
	case last == 1 && lastTwo != 11:
		return one
	case last >= 2 && last <= 4 && (lastTwo < 10 || lastTwo >= 20):
		return few
	default:
		return many
	}
}

// parseTimeAt parses a stored date, interpreting zone-less values in loc.
func parseTimeAt(value string, loc *time.Location) (time.Time, bool) {
	return maildate.Parse(value, loc)
}

// shortDateAt is shortDate with an explicit reference moment and zone.
func shortDateAt(value string, now time.Time) string {
	text := strings.TrimSpace(value)
	if text == "" {
		return ""
	}
	moment, ok := parseTimeAt(text, now.Location())
	if !ok {
		return truncateRunes(text, 16)
	}
	location := now.Location()
	moment = moment.In(location)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, location)
	day := time.Date(moment.Year(), moment.Month(), moment.Day(), 0, 0, 0, 0, location)
	switch {
	case day.Equal(today):
		return "сегодня " + moment.Format("15:04")
	case day.Equal(today.AddDate(0, 0, -1)):
		return "вчера " + moment.Format("15:04")
	case moment.Year() == now.Year():
		return fmt.Sprintf("%d %s", moment.Day(), monthsShort[moment.Month()-1])
	default:
		return moment.Format("02.01.2006")
	}
}

// fullDateTime formats a message date for the expanded card body.
//
// The result looks like "4 декабря 2026, 09:10". Unparseable values are
// returned trimmed to 16 runes, and empty values yield an empty string.
func fullDateTime(value string) string {
	return fullDateTimeAt(value, time.Local)
}

// fullDateTimeAt is fullDateTime in an explicit zone.
func fullDateTimeAt(value string, loc *time.Location) string {
	text := strings.TrimSpace(value)
	if text == "" {
		return ""
	}
	moment, ok := parseTimeAt(text, loc)
	if !ok {
		return truncateRunes(text, 16)
	}
	if loc == nil {
		loc = time.Local
	}
	moment = moment.In(loc)
	return fmt.Sprintf("%d %s %d, %s",
		moment.Day(), monthsFull[moment.Month()-1], moment.Year(), moment.Format("15:04"))
}

// isoDateAt returns an RFC 3339 timestamp in UTC for the time element.
//
// The attribute is machine-readable, so it is always UTC regardless of the
// user's zone. An unparseable value yields an empty string.
func isoDateAt(value string, loc *time.Location) string {
	moment, ok := parseTimeAt(value, loc)
	if !ok {
		return ""
	}
	return moment.UTC().Format(time.RFC3339)
}

// isoDate is isoDateAt in the platform zone.
func isoDate(value string) string {
	return isoDateAt(value, time.Local)
}

// formatGeneratedAt formats the digest generation timestamp for the hero line.
//
// An empty value yields an empty string. A non-empty but unparseable value
// yields an em dash: the line must not claim the page was built just now.
func formatGeneratedAt(value string, loc *time.Location) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	moment, ok := parseTimeAt(value, loc)
	if !ok {
		return "—"
	}
	if loc == nil {
		loc = time.Local
	}
	return moment.In(loc).Format("02.01.2006 15:04")
}

// truncateRunes cuts value to at most limit runes without splitting UTF-8.
func truncateRunes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

// gmailLink returns a Gmail search URL that opens one message.
//
// A Message-ID is more precise than a subject, so it wins when both are
// present. The query is escaped with %20 for spaces, matching urllib.quote of
// the Python version.
func gmailLink(messageID, subject string) string {
	const base = "https://mail.google.com/mail/u/0/#search/"
	query := subject
	if strings.TrimSpace(messageID) != "" {
		query = "rfc822msgid:" + strings.TrimSpace(messageID)
	}
	escaped := strings.ReplaceAll(url.QueryEscape(query), "+", "%20")
	return base + escaped
}

// splitMode separates the mode label from the cutoff suffix.
//
// The digest service builds labels like "модель X · неактуально до 2026-12-01";
// the page shows the two parts in different chips.
func splitMode(mode string) (label, cutoff string) {
	label, cutoff, found := strings.Cut(mode, " · неактуально до ")
	if !found {
		return mode, ""
	}
	return label, strings.TrimSpace(cutoff)
}
