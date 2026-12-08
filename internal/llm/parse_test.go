package llm

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Fridmak/maillens/internal/domain"
)

// sampleMessages returns two messages with distinct metadata.
func sampleMessages() []domain.Message {
	msk := time.FixedZone("MSK", 3*60*60)
	return []domain.Message{
		{
			UID:       "101",
			MessageID: "<one@example.com>",
			From:      "Анна <anna@example.com>",
			Subject:   "Первое письмо",
			Date:      time.Date(2026, 12, 4, 14, 32, 0, 0, msk),
			Link:      "https://mail.example.com/101",
		},
		{
			UID:       "102",
			MessageID: "<two@example.com>",
			From:      "Борис <boris@example.com>",
			Subject:   "Второе письмо",
			Date:      time.Date(2026, 12, 5, 9, 10, 0, 0, msk),
			Link:      "https://mail.example.com/102",
		},
	}
}

// encodeItems marshals a model answer.
func encodeItems(t *testing.T, items []map[string]any) string {
	t.Helper()
	data, err := json.Marshal(items)
	if err != nil {
		t.Fatalf("marshal items: %v", err)
	}
	return string(data)
}

// parseOne parses a single-item answer for one message.
func parseOne(t *testing.T, summary, action string) domain.Item {
	t.Helper()
	content := encodeItems(t, []map[string]any{{
		"index":      1,
		"category":   "другое",
		"importance": "низкая",
		"summary":    summary,
		"action":     action,
	}})
	items, err := ParseItems(content, []domain.Message{{Subject: "Тема письма"}})
	if err != nil {
		t.Fatalf("ParseItems: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	return items[0]
}

func TestParseItemsValid(t *testing.T) {
	content := `[
		{"index": 2, "category": "вопрос", "importance": "HIGH", "summary": "  Модель   ответила  ", "action": " Ответить сегодня "},
		{"index": 1, "category": "приглашение", "importance": "urgent", "summary": "", "action": ""}
	]`
	items, err := ParseItems(content, sampleMessages())
	if err != nil {
		t.Fatalf("ParseItems: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2", len(items))
	}

	first := items[0]
	if first.Index != 1 || first.UID != "101" || first.MessageID != "<one@example.com>" {
		t.Fatalf("first identity = %+v", first)
	}
	if first.From != "Анна <anna@example.com>" || first.Subject != "Первое письмо" {
		t.Fatalf("first metadata = %+v", first)
	}
	if first.Date != "2026-12-04T14:32:00+03:00" {
		t.Fatalf("first date = %q", first.Date)
	}
	if first.Link != "https://mail.example.com/101" {
		t.Fatalf("first link = %q", first.Link)
	}
	if first.Category != domain.CategoryQuestion {
		t.Fatalf("first category = %q", first.Category)
	}
	if first.Importance != domain.ImportanceHigh {
		t.Fatalf("first importance = %q", first.Importance)
	}
	if first.Summary != "Первое письмо" {
		t.Fatalf("first summary = %q", first.Summary)
	}
	if first.Action != "" {
		t.Fatalf("first action = %q", first.Action)
	}

	second := items[1]
	if second.Index != 2 || second.UID != "102" || second.Subject != "Второе письмо" {
		t.Fatalf("second = %+v", second)
	}
	if second.Category != domain.CategoryQuestion || second.Importance != domain.ImportanceHigh {
		t.Fatalf("second category/importance = %q/%q", second.Category, second.Importance)
	}
	if second.Summary != "Модель ответила" {
		t.Fatalf("second summary = %q", second.Summary)
	}
	if second.Action != "Ответить сегодня" {
		t.Fatalf("second action = %q", second.Action)
	}
	if second.Date != "2026-12-05T09:10:00+03:00" {
		t.Fatalf("second date = %q", second.Date)
	}
}

func TestParseItemsAcceptsFence(t *testing.T) {
	body := encodeItems(t, []map[string]any{{
		"index":      1,
		"category":   "важное",
		"importance": "высокая",
		"summary":    "Коротко",
		"action":     "",
	}})
	fences := []string{
		"%s",
		"```json\n%s\n```",
		"```JSON\n%s\n```",
		"```\n%s\n```",
		"\n```json\n%s\n```\n",
	}
	for _, fence := range fences {
		content := strings.Replace(fence, "%s", body, 1)
		items, err := ParseItems(content, []domain.Message{{Subject: "Тема"}})
		if err != nil {
			t.Fatalf("fence %q: ParseItems: %v", fence, err)
		}
		if len(items) != 1 || items[0].Category != domain.CategoryImportant {
			t.Fatalf("fence %q: items = %+v", fence, items)
		}
	}
}

func TestParseItemsNormalizesUnknownValues(t *testing.T) {
	content := `[{"index": 1, "category": "странная", "importance": "срочно"}]`
	items, err := ParseItems(content, []domain.Message{{Subject: "Тема"}})
	if err != nil {
		t.Fatalf("ParseItems: %v", err)
	}
	if items[0].Category != domain.CategoryOther {
		t.Fatalf("category = %q", items[0].Category)
	}
	if items[0].Importance != domain.ImportanceLow {
		t.Fatalf("importance = %q", items[0].Importance)
	}
	if items[0].Summary != "Тема" {
		t.Fatalf("summary = %q", items[0].Summary)
	}
}

func TestParseItemsNormalizesAliases(t *testing.T) {
	content := `[{"index": 1, "category": "оффер", "importance": "normal", "summary": "Есть оффер"}]`
	items, err := ParseItems(content, []domain.Message{{Subject: "Тема"}})
	if err != nil {
		t.Fatalf("ParseItems: %v", err)
	}
	if items[0].Category != domain.CategoryImportant {
		t.Fatalf("category = %q", items[0].Category)
	}
	if items[0].Importance != domain.ImportanceMedium {
		t.Fatalf("importance = %q", items[0].Importance)
	}
}

func TestParseItemsSummaryUsesSubject(t *testing.T) {
	content := `[{"index": 1, "category": "важное", "importance": "высокая", "summary": "   ", "action": ""}]`
	messages := []domain.Message{{Subject: "  Срочное\tписьмо  "}}
	items, err := ParseItems(content, messages)
	if err != nil {
		t.Fatalf("ParseItems: %v", err)
	}
	if items[0].Summary != "Срочное письмо" {
		t.Fatalf("summary = %q", items[0].Summary)
	}
}

func TestParseItemsLongSummaryEndsAtSentence(t *testing.T) {
	first := strings.Repeat("а", 130)
	item := parseOne(t, first+". "+strings.Repeat("б", 150), "")
	if got := utf8.RuneCountInString(item.Summary); got != 131 {
		t.Fatalf("summary length = %d, want 131", got)
	}
	if !strings.HasSuffix(item.Summary, ".") {
		t.Fatalf("summary = %q", item.Summary)
	}
	if strings.Contains(item.Summary, "б") {
		t.Fatalf("summary kept the second sentence: %q", item.Summary)
	}
}

func TestParseItemsLongSummaryWithoutBoundary(t *testing.T) {
	item := parseOne(t, strings.Repeat("в", 300), "")
	if got := utf8.RuneCountInString(item.Summary); got != maxSummaryRunes {
		t.Fatalf("summary length = %d, want %d", got, maxSummaryRunes)
	}
}

func TestParseItemsLongSummaryKeepsEarlyBoundaryInsideLimit(t *testing.T) {
	item := parseOne(t, strings.Repeat("г", 100)+". "+strings.Repeat("д", 200), "")
	if got := utf8.RuneCountInString(item.Summary); got != maxSummaryRunes {
		t.Fatalf("summary length = %d, want %d", got, maxSummaryRunes)
	}
	if !strings.Contains(item.Summary, "г.") {
		t.Fatalf("summary = %q", item.Summary)
	}
}

func TestParseItemsClampsAction(t *testing.T) {
	if maxActionRunes != 120 {
		t.Fatalf("maxActionRunes = %d, want 120 to match the prompt contract", maxActionRunes)
	}
	item := parseOne(t, "Коротко", strings.Repeat("д", 200))
	if got := utf8.RuneCountInString(item.Action); got != maxActionRunes {
		t.Fatalf("action length = %d, want %d", got, maxActionRunes)
	}
}

func TestParseItemsValidationErrors(t *testing.T) {
	messages := sampleMessages()
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{"empty answer", "", "parse items"},
		{"broken json", "not json", "parse items"},
		{"object instead of array", `{"items": []}`, "parse items"},
		{"null answer", `null`, "expected 2 items"},
		{"missing item", `[{"index": 1}]`, "expected 2 items"},
		{"extra item", `[{"index": 1}, {"index": 2}, {"index": 3}]`, "expected 2 items"},
		{"duplicate index", `[{"index": 1}, {"index": 1}]`, "expected indexes"},
		{"out of range index", `[{"index": 1}, {"index": 3}]`, "expected indexes"},
		{"zero index", `[{"index": 0}, {"index": 1}]`, "expected indexes"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := ParseItems(testCase.content, messages)
			if err == nil || !strings.Contains(err.Error(), testCase.want) {
				t.Fatalf("error = %v, want %q", err, testCase.want)
			}
		})
	}
}

func TestParseItemsEmptyMessages(t *testing.T) {
	items, err := ParseItems("[]", nil)
	if err != nil {
		t.Fatalf("ParseItems: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("items = %d, want 0", len(items))
	}
	if _, err := ParseItems(`[{"index": 1}]`, nil); err == nil {
		t.Fatal("expected an error for an item without a message")
	}
}

func TestParseItemsZeroDate(t *testing.T) {
	items, err := ParseItems(`[{"index": 1, "summary": "x"}]`, []domain.Message{{Subject: "Тема"}})
	if err != nil {
		t.Fatalf("ParseItems: %v", err)
	}
	if items[0].Date != "" {
		t.Fatalf("date = %q, want empty", items[0].Date)
	}
}
