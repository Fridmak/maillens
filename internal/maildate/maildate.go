// Package maildate parses the date formats found in stored mail metadata.
//
// MailLens reads dates from three places: IMAP Date headers, digest.json files
// written by older versions, and SQLite journal rows. They use different
// layouts and sometimes omit the time zone, so every parser funnels through
// Parse to keep the result consistent.
package maildate

import (
	"strings"
	"time"
)

// layouts lists accepted formats, most specific first.
//
// RFC 5322 allows a single-digit day and Gmail appends a trailing zone
// comment such as "(MSK)", which Parse strips before trying the layouts.
var layouts = []string{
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

// zonedLayouts mark the layouts that carry an explicit offset or zone name.
// Everything else is a wall-clock value and needs a fallback location.
var zonedLayouts = map[string]bool{
	time.RFC3339Nano:                  true,
	"Mon, _2 Jan 2006 15:04:05 -0700": true,
	"Mon, _2 Jan 2006 15:04:05 MST":   true,
	"_2 Jan 2006 15:04:05 -0700":      true,
	"_2 Jan 2006 15:04:05 MST":        true,
	time.RFC1123Z:                     true,
	time.RFC1123:                      true,
	time.RFC822Z:                      true,
	time.RFC822:                       true,
}

// Parse converts a stored or header date into an absolute moment.
//
// Values without a zone are interpreted in fallback; a nil fallback means UTC.
// The second result is false when no layout matches, so callers can decide
// whether to hide the value or keep it with a placeholder.
func Parse(value string, fallback *time.Location) (time.Time, bool) {
	text := strings.TrimSpace(value)
	if text == "" {
		return time.Time{}, false
	}
	text = stripZoneComment(text)
	if fallback == nil {
		fallback = time.UTC
	}
	for _, layout := range layouts {
		if zonedLayouts[layout] {
			moment, err := time.Parse(layout, text)
			if err == nil {
				return moment, true
			}
			continue
		}
		moment, err := time.ParseInLocation(layout, text, fallback)
		if err == nil {
			return moment, true
		}
	}
	return time.Time{}, false
}

// stripZoneComment removes a trailing parenthesised zone comment.
//
// Gmail writes "Thu, 04 Dec 2026 09:10:00 +0300 (MSK)". The offset is already
// present, and the comment confuses time.Parse.
func stripZoneComment(text string) string {
	if !strings.HasSuffix(text, ")") {
		return text
	}
	end := strings.LastIndex(text, " (")
	if end <= 0 {
		return text
	}
	return strings.TrimSpace(text[:end])
}
