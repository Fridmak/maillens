package llm

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Fridmak/maillens/internal/domain"
)

const (
	// maxSummaryRunes is the documented summary length in characters.
	maxSummaryRunes = 220
	// minSentenceAt is the earliest position where a sentence boundary may end
	// a shortened summary.
	minSentenceAt = 120
	// maxActionRunes is the documented action length in characters.
	maxActionRunes = 120
)

// answerFence matches a markdown JSON fence around the answer.
var answerFence = regexp.MustCompile("(?is)^```(?:json)?\\s*(.*?)\\s*```$")

// rawItem is one object of the model answer.
type rawItem struct {
	Index      int    `json:"index"`
	Category   string `json:"category"`
	Importance string `json:"importance"`
	Summary    string `json:"summary"`
	Action     string `json:"action"`
}

// ParseItems turns the model answer into one digest item per message.
//
// The answer must be a JSON array with exactly one object for every message and
// its index values must cover 1..len(messages) without gaps or duplicates; a
// single markdown ```json fence around the array is accepted. Category and
// importance are normalized with domain.ParseCategory and
// domain.ParseImportance. The summary is collapsed to one line of at most 220
// characters, ends on a sentence boundary when one occurs after position 120,
// and falls back to the message subject when empty. The action is collapsed to
// one line of at most 120 characters. The UID, MessageID, GmailID, From,
// Subject, Date and Link fields are copied from the message with the matching
// index.
//
// ParseItems returns an error when the answer is not a JSON array or its index
// set does not match the messages.
func ParseItems(content string, messages []domain.Message) ([]domain.Item, error) {
	text := strings.TrimSpace(content)
	if match := answerFence.FindStringSubmatch(text); match != nil {
		text = match[1]
	}

	var raw []rawItem
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return nil, fmt.Errorf("llm: parse items: %w", err)
	}
	if len(raw) != len(messages) {
		return nil, fmt.Errorf(
			"llm: expected %d items with indexes 1..%d, got %d",
			len(messages), len(messages), len(raw),
		)
	}

	byIndex := make(map[int]rawItem, len(raw))
	indexes := make([]int, 0, len(raw))
	for _, item := range raw {
		indexes = append(indexes, item.Index)
		if item.Index < 1 || item.Index > len(messages) {
			continue
		}
		if _, exists := byIndex[item.Index]; exists {
			continue
		}
		byIndex[item.Index] = item
	}
	if len(byIndex) != len(messages) {
		sort.Ints(indexes)
		return nil, fmt.Errorf("llm: expected indexes 1..%d, got %v", len(messages), indexes)
	}

	items := make([]domain.Item, 0, len(messages))
	for position, message := range messages {
		parsed := byIndex[position+1]
		summary := collapseSpace(parsed.Summary)
		if summary == "" {
			summary = collapseSpace(message.Subject)
		}
		// Unknown importance degrades to "низкая" on purpose: promoting a
		// failed value would invent a priority the model never chose.
		items = append(items, domain.Item{
			Index:      position + 1,
			UID:        message.UID,
			MessageID:  message.MessageID,
			GmailID:    message.GmailID,
			Category:   domain.ParseCategory(parsed.Category),
			Importance: domain.ParseImportance(parsed.Importance),
			Summary:    clampSummary(summary),
			Action:     clampRunes(collapseSpace(parsed.Action), maxActionRunes),
			From:       message.From,
			Subject:    message.Subject,
			Date:       formatDate(message.Date),
			Link:       message.Link,
		})
	}
	return items, nil
}

// collapseSpace replaces every whitespace run with a single space and trims the
// ends.
func collapseSpace(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// clampSummary limits a summary to maxSummaryRunes and prefers the last
// sentence boundary after minSentenceAt.
func clampSummary(text string) string {
	runes := []rune(text)
	if len(runes) <= maxSummaryRunes {
		return text
	}
	cut := string(runes[:maxSummaryRunes])
	stop := -1
	for _, boundary := range []string{". ", "! ", "? "} {
		if position := strings.LastIndex(cut, boundary); position > stop {
			stop = position
		}
	}
	if stop >= 0 && utf8.RuneCountInString(cut[:stop]) > minSentenceAt {
		return cut[:stop+1]
	}
	return cut
}

// clampRunes limits text to limit characters without splitting a rune.
func clampRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

// formatDate returns an RFC 3339 timestamp, or an empty string for a zero time.
func formatDate(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.Format(time.RFC3339)
}
