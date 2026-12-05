package web

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/Fridmak/maillens/internal/domain"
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

// timeLayouts lists accepted input formats, most specific first.
//
// RFC 5322 allows a single-digit day and Gmail adds a trailing zone comment,
// so several variants are needed around the standard layouts.
var timeLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05",
	"2006-01-02 15:04:05",
	"Mon, _2 Jan 2006 15:04:05 -0700",
	"Mon, _2 Jan 2006 15:04:05 MST",
	"_2 Jan 2006 15:04:05 -0700",
	"_2 Jan 2006 15:04:05 MST",
	time.RFC1123Z,
	time.RFC1123,
	time.RFC822Z,
	time.RFC822,
	"2006-01-02",
}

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

// parseTime parses an RFC 3339, RFC 5322 or date-only value.
//
// A trailing timezone comment such as " (MSK)" is dropped first, because Gmail
// adds it to Date headers. The second result is false when no layout matches.
func parseTime(value string) (time.Time, bool) {
	text := strings.TrimSpace(value)
	if text == "" {
		return time.Time{}, false
	}
	if end := strings.LastIndex(text, " ("); end > 0 && strings.HasSuffix(text, ")") {
		text = strings.TrimSpace(text[:end])
	}
	for _, layout := range timeLayouts {
		moment, err := time.Parse(layout, text)
		if err == nil {
			return moment, true
		}
	}
	return time.Time{}, false
}

// shortDate formats a message date for the collapsed card row.
//
// Formats: "сегодня 14:32", "вчера 09:10", "4 дек" within the current year and
// "04.12.2025" otherwise. Unparseable values are returned trimmed to 16 runes,
// matching the behavior of the Python version.
func shortDate(value string) string {
	return shortDateAt(value, time.Now())
}

// shortDateAt is shortDate with an explicit reference moment for the tests.
func shortDateAt(value string, now time.Time) string {
	text := strings.TrimSpace(value)
	if text == "" {
		return ""
	}
	moment, ok := parseTime(text)
	if !ok {
		return truncateRunes(text, 16)
	}
	moment = moment.Local()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	day := time.Date(moment.Year(), moment.Month(), moment.Day(), 0, 0, 0, 0, now.Location())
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
	text := strings.TrimSpace(value)
	if text == "" {
		return ""
	}
	moment, ok := parseTime(text)
	if !ok {
		return truncateRunes(text, 16)
	}
	moment = moment.Local()
	return fmt.Sprintf("%d %s %d, %s",
		moment.Day(), monthsFull[moment.Month()-1], moment.Year(), moment.Format("15:04"))
}

// isoDate returns an RFC 3339 timestamp for the time element, or an empty
// string when the value cannot be parsed.
func isoDate(value string) string {
	moment, ok := parseTime(value)
	if !ok {
		return ""
	}
	return moment.Format(time.RFC3339)
}

// formatGenerated formats the digest generation timestamp for the hero line.
//
// An unparseable or empty value falls back to the current local time, because
// the line always tells the user when the page was built.
func formatGenerated(value string) string {
	if moment, ok := parseTime(value); ok {
		return moment.Local().Format("02.01.2006 15:04")
	}
	return time.Now().Format("02.01.2006 15:04")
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
