// Package classify contains the local keyword fallback used when the LLM is
// unavailable or returns an invalid answer.
package classify

import (
	"fmt"
	"strings"
	"time"

	"github.com/Fridmak/maillens/internal/domain"
)

// Now returns the current time. Tests replace it to make relative date labels
// deterministic.
var clockNow = time.Now

var (
	// bounceWords match delivery failures.
	bounceWords = []string{
		"delivery status notification",
		"mail delivery failed",
		"undelivered",
		"адрес не найден",
		"не доставлено",
	}
	// inviteWords match invitations and mail that waits for an answer.
	inviteWords = []string{
		"собеседовани",
		"интервью",
		"приглашаем",
		"тестовое задание",
		"созвон",
		"оффер",
		"вам написали",
		"вам ответили",
	}
	// rejectWords match rejections and closed vacancies. Russian stems cover
	// the inflected forms used in mail.
	rejectWords = []string{
		"не готов пригласить",
		"не подходите",
		"отказ",
		"вакансия закрыта",
	}
	// promoWords match marketing and bulk mail.
	promoWords = []string{
		"скидк",
		"акци",
		"промокод",
		"распродаж",
		"вебинар",
		"курс",
		"опрос",
		"рассылк",
		"подписк",
	}
	// financeActionWords match financial mail that needs a decision: money was
	// taken, a card was blocked, a debt or a payment deadline exists. Stems
	// cover the inflected forms used in mail.
	financeActionWords = []string{
		"списан",       // списание, списаны, списал
		"блокиров",     // блокировка, заблокирована
		"долг",         // долг, долги
		"задолженност", // задолженность
		"срок платежа",
		"просроч", // просрочка, просрочен
	}
	// financeInfoWords match financial mail that is useful to know but needs no
	// action today: balances, tariffs, statements and payment confirmations.
	financeInfoWords = []string{
		"платеж",
		"платёж",
		"оплат",
		"счет",
		"счёт",
		"документ",
		"договор",
		"баланс",
		"тариф",
		"кэшбэк",
		"кешбэк",
		"выписк",
	}
	// monthNames are the short Russian month names used in date labels.
	monthNames = [...]string{
		"янв", "фев", "мар", "апр", "мая", "июн",
		"июл", "авг", "сен", "окт", "ноя", "дек",
	}
)

// Local classifies messages without a model.
//
// The first matching rule wins: bounce, invitation, rejection, promo, finance
// action, finance information, everything else. The subject and body are
// matched case-insensitively. Every item gets its 1-based Index, the message
// metadata, Summary equal to the subject, a short human date and the action
// required by the matched rule. Unknown mail is medium importance, matching the
// prompt rule that doubt between low and medium resolves to medium.
func Local(messages []domain.Message) []domain.Item {
	return LocalAt(messages, clockNow())
}

// LocalAt classifies messages and formats their dates relative to now.
//
// The caller supplies the clock so the mobile app can use the phone's time
// zone: Go sets time.Local to UTC on Android, which would shift "today" and
// "yesterday" labels by the device offset.
func LocalAt(messages []domain.Message, now time.Time) []domain.Item {
	if len(messages) == 0 {
		return nil
	}
	items := make([]domain.Item, 0, len(messages))
	for position, message := range messages {
		importance, category, action := rule(
			strings.ToLower(message.Subject + " " + message.Body),
		)
		items = append(items, domain.Item{
			Index:      position + 1,
			UID:        message.UID,
			MessageID:  message.MessageID,
			Category:   category,
			Importance: importance,
			Summary:    message.Subject,
			Action:     action,
			From:       message.From,
			Subject:    message.Subject,
			Date:       formatDate(message.Date),
			DateShort:  shortDate(message.Date, now),
			Link:       message.Link,
		})
	}
	return items
}

// rule returns the importance, category and action for a lowercased subject and
// body.
func rule(text string) (domain.Importance, domain.Category, string) {
	switch {
	case containsAny(text, bounceWords):
		return domain.ImportanceHigh, domain.CategoryDelivery, "Проверить адрес и отправить заново."
	case containsAny(text, inviteWords):
		return domain.ImportanceHigh, domain.CategoryQuestion, "Прочитать письмо и ответить."
	case containsAny(text, rejectWords):
		return domain.ImportanceMedium, domain.CategoryNotice, ""
	case containsAny(text, promoWords):
		return domain.ImportanceLow, domain.CategoryNewsletter, ""
	case containsAny(text, financeActionWords):
		return domain.ImportanceHigh, domain.CategoryFinance, "Проверить срок или сумму."
	case containsAny(text, financeInfoWords):
		return domain.ImportanceMedium, domain.CategoryFinance, ""
	default:
		return domain.ImportanceMedium, domain.CategoryOther, ""
	}
}

// containsAny reports whether text contains at least one of words.
func containsAny(text string, words []string) bool {
	for _, word := range words {
		if strings.Contains(text, word) {
			return true
		}
	}
	return false
}

// shortDate formats a date relative to now: "сегодня 14:32", "вчера 09:10",
// "4 дек" within the last week and "04.12.2026" after that. The label uses the
// location of now.
func shortDate(value, now time.Time) string {
	if value.IsZero() {
		return ""
	}
	local := value.In(now.Location())
	switch days := daysBetween(now, local); {
	case days == 0:
		return "сегодня " + local.Format("15:04")
	case days == 1:
		return "вчера " + local.Format("15:04")
	case days > 1 && days <= 7:
		return fmt.Sprintf("%d %s", local.Day(), monthNames[local.Month()-1])
	default:
		return local.Format("02.01.2006")
	}
}

// daysBetween returns the number of calendar days from before to now.
func daysBetween(now, before time.Time) int {
	nowDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	beforeDay := time.Date(before.Year(), before.Month(), before.Day(), 0, 0, 0, 0, time.UTC)
	return int(nowDay.Sub(beforeDay) / (24 * time.Hour))
}

// formatDate returns an RFC 3339 timestamp, or an empty string for a zero time.
func formatDate(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.Format(time.RFC3339)
}
