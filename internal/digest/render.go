package digest

import (
	"fmt"
	"strings"
	"time"

	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/notify"
)

func truncateRunes(value string, limit int) string {
	if limit <= 0 {
		return value
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

// notificationTitle names the mailbox first, so a toast or a system
// notification tells the user which account found the mail.
//
// The wording depends on the configured level: a "high only" setting counts
// important mail, every other level counts all new cards and mentions how many
// of them are important.
func notificationTitle(email string, count, high int, level notify.Level) string {
	prefix := "Почта"
	if label := mailboxLabel(email); label != "" {
		prefix = label
	}
	if level.Normalize() == notify.LevelHigh {
		return fmt.Sprintf("%s: %d %s", prefix, high,
			pluralRU(high, "важное письмо", "важных письма", "важных писем"))
	}
	return fmt.Sprintf("%s: %d %s, важных %d", prefix, count,
		pluralRU(count, "новое письмо", "новых письма", "новых писем"), high)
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

// mailboxLabel keeps a long address from pushing the counters out of the
// notification title.
func mailboxLabel(email string) string {
	email = strings.TrimSpace(email)
	if email == "" {
		return ""
	}
	if len([]rune(email)) <= 28 {
		return email
	}
	return truncateRunes(email, 27) + "…"
}

func countHigh(items []domain.Item) int {
	count := 0
	for _, item := range items {
		if item.Importance == domain.ImportanceHigh {
			count++
		}
	}
	return count
}

func chunk[T any](values []T, size int) [][]T {
	if size <= 0 {
		size = len(values)
	}
	var result [][]T
	for start := 0; start < len(values); start += size {
		end := min(start+size, len(values))
		result = append(result, values[start:end])
	}
	return result
}

func formatShort(value string, location *time.Location) string {
	moment, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return value
	}
	if location != nil {
		moment = moment.In(location)
	}
	return moment.Format("02.01.2006 15:04")
}

type noopNotifier struct{}

func (noopNotifier) Notify(string, string, string) error { return nil }

func renderMarkdown(items []domain.Item, history []domain.HistoryEntry) string {
	var builder strings.Builder
	builder.WriteString("# Дайджест почты\n\n")
	for _, item := range items {
		fmt.Fprintf(&builder, "## %d. [%s] %s\n\n", item.Index, item.Importance, mdSafe(item.Subject))
		fmt.Fprintf(&builder, "**От:** %s  \n", mdSafe(item.From))
		fmt.Fprintf(&builder, "**Категория:** %s  \n", mdSafe(string(item.Category)))
		fmt.Fprintf(&builder, "**Суть:** %s  \n", mdSafe(item.Summary))
		if item.Action != "" {
			fmt.Fprintf(&builder, "**Что сделать:** %s  \n", mdSafe(item.Action))
		}
		fmt.Fprintf(&builder, "[Открыть в Gmail](%s)\n\n", item.Link)
	}
	builder.WriteString("## Ранее обработанные\n\n")
	for _, entry := range history {
		fmt.Fprintf(&builder, "- [%s] %s\n", entry.Importance, mdSafe(entry.Subject))
	}
	return builder.String()
}

// mdSafe escapes Markdown control characters so mail text cannot inject links
// or raw HTML when digest.md is opened in a Markdown renderer.
func mdSafe(value string) string {
	replacer := strings.NewReplacer(
		"\\", "\\\\",
		"`", "\\`",
		"*", "\\*",
		"_", "\\_",
		"[", "\\[",
		"]", "\\]",
		"<", "&lt;",
		">", "&gt;",
		"#", "\\#",
		"\n", " ",
		"\r", " ",
	)
	return replacer.Replace(value)
}
