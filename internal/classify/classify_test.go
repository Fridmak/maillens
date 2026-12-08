package classify

import (
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/domain"
)

// msk is the fixed time zone used by date tests.
var msk = time.FixedZone("MSK", 3*60*60)

// freezeNow replaces Now for the duration of a test.
func freezeNow(t *testing.T, now time.Time) {
	t.Helper()
	previous := clockNow
	clockNow = func() time.Time { return now }
	t.Cleanup(func() { clockNow = previous })
}

func TestLocalRules(t *testing.T) {
	freezeNow(t, time.Date(2026, 12, 5, 15, 0, 0, 0, msk))
	cases := []struct {
		name       string
		subject    string
		body       string
		importance domain.Importance
		category   domain.Category
		action     string
	}{
		{
			name:       "bounce in subject",
			subject:    "Delivery Status Notification (Failure)",
			importance: domain.ImportanceHigh,
			category:   domain.CategoryDelivery,
			action:     "Проверить адрес и отправить заново.",
		},
		{
			name:       "bounce in body",
			subject:    "Письмо не ушло",
			body:       "Undelivered Mail Returned",
			importance: domain.ImportanceHigh,
			category:   domain.CategoryDelivery,
			action:     "Проверить адрес и отправить заново.",
		},
		{
			name:       "bounce in russian uppercase",
			subject:    "Статус отправки",
			body:       "АДРЕС НЕ НАЙДЕН",
			importance: domain.ImportanceHigh,
			category:   domain.CategoryDelivery,
			action:     "Проверить адрес и отправить заново.",
		},
		{
			name:       "invitation in subject",
			subject:    "Собеседование в понедельник",
			importance: domain.ImportanceHigh,
			category:   domain.CategoryQuestion,
			action:     "Прочитать письмо и ответить.",
		},
		{
			name:       "invitation in body",
			subject:    "Re: отклик",
			body:       "ВАМ ОТВЕТИЛИ в чате",
			importance: domain.ImportanceHigh,
			category:   domain.CategoryQuestion,
			action:     "Прочитать письмо и ответить.",
		},
		{
			name:       "rejection",
			subject:    "Решение по вакансии",
			body:       "К сожалению, вы не подходите",
			importance: domain.ImportanceMedium,
			category:   domain.CategoryNotice,
		},
		{
			name:       "promo",
			subject:    "Скидки недели",
			body:       "Промокод внутри",
			importance: domain.ImportanceLow,
			category:   domain.CategoryNewsletter,
		},
		{
			name:       "bank debit is high",
			subject:    "Списание средств",
			body:       "Баланс изменился",
			importance: domain.ImportanceHigh,
			category:   domain.CategoryFinance,
			action:     "Проверить срок или сумму.",
		},
		{
			name:       "blocked card is high",
			subject:    "Карта заблокирована",
			importance: domain.ImportanceHigh,
			category:   domain.CategoryFinance,
			action:     "Проверить срок или сумму.",
		},
		{
			name:       "debt is high",
			subject:    "Задолженность по кредиту",
			importance: domain.ImportanceHigh,
			category:   domain.CategoryFinance,
			action:     "Проверить срок или сумму.",
		},
		{
			name:       "payment deadline is high",
			subject:    "Срок платежа сегодня",
			importance: domain.ImportanceHigh,
			category:   domain.CategoryFinance,
			action:     "Проверить срок или сумму.",
		},
		{
			name:       "overdue payment is high",
			subject:    "Просрочен платёж",
			importance: domain.ImportanceHigh,
			category:   domain.CategoryFinance,
			action:     "Проверить срок или сумму.",
		},
		{
			name:       "balance is medium",
			subject:    "Баланс карты",
			importance: domain.ImportanceMedium,
			category:   domain.CategoryFinance,
		},
		{
			name:       "tariff is medium",
			subject:    "Новый тариф",
			importance: domain.ImportanceMedium,
			category:   domain.CategoryFinance,
		},
		{
			name:       "cashback is medium",
			subject:    "Кэшбэк за ноябрь",
			importance: domain.ImportanceMedium,
			category:   domain.CategoryFinance,
		},
		{
			name:       "statement is medium",
			subject:    "Выписка по счёту",
			importance: domain.ImportanceMedium,
			category:   domain.CategoryFinance,
		},
		{
			name:       "other",
			subject:    "Просто письмо",
			body:       "Без ключевых слов",
			importance: domain.ImportanceMedium,
			category:   domain.CategoryOther,
		},
		{
			name:       "bounce wins over promo",
			subject:    "Скидка дня",
			body:       "Delivery Status Notification",
			importance: domain.ImportanceHigh,
			category:   domain.CategoryDelivery,
			action:     "Проверить адрес и отправить заново.",
		},
		{
			name:       "invitation wins over rejection",
			subject:    "Собеседование",
			body:       "К сожалению, вы не подходите",
			importance: domain.ImportanceHigh,
			category:   domain.CategoryQuestion,
			action:     "Прочитать письмо и ответить.",
		},
		{
			name:       "promo wins over finance",
			subject:    "Акция",
			body:       "Счёт и баланс",
			importance: domain.ImportanceLow,
			category:   domain.CategoryNewsletter,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			items := Local([]domain.Message{{
				Subject: testCase.subject,
				Body:    testCase.body,
			}})
			if len(items) != 1 {
				t.Fatalf("items = %d, want 1", len(items))
			}
			item := items[0]
			if item.Index != 1 {
				t.Fatalf("index = %d", item.Index)
			}
			if item.Importance != testCase.importance {
				t.Fatalf("importance = %q, want %q", item.Importance, testCase.importance)
			}
			if item.Category != testCase.category {
				t.Fatalf("category = %q, want %q", item.Category, testCase.category)
			}
			if item.Action != testCase.action {
				t.Fatalf("action = %q, want %q", item.Action, testCase.action)
			}
			if item.Summary != testCase.subject || item.Subject != testCase.subject {
				t.Fatalf("summary/subject = %q/%q", item.Summary, item.Subject)
			}
		})
	}
}

// TestLocalUnknownIsMedium proves that missing keywords no longer demote a
// letter: the prompt resolves doubt between low and medium to medium.
func TestLocalUnknownIsMedium(t *testing.T) {
	freezeNow(t, time.Date(2026, 12, 5, 15, 0, 0, 0, msk))
	items := Local([]domain.Message{{
		Subject: "Незнакомое письмо",
		Body:    "Текст без ключевых слов",
	}})
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	if items[0].Importance != domain.ImportanceMedium || items[0].Category != domain.CategoryOther {
		t.Fatalf("importance/category = %q/%q, want medium/other",
			items[0].Importance, items[0].Category)
	}
}

func TestLocalEmpty(t *testing.T) {
	if items := Local(nil); len(items) != 0 {
		t.Fatalf("items = %d, want 0", len(items))
	}
	if items := Local([]domain.Message{}); len(items) != 0 {
		t.Fatalf("items = %d, want 0", len(items))
	}
}

func TestLocalFillsMetadata(t *testing.T) {
	freezeNow(t, time.Date(2026, 12, 5, 15, 0, 0, 0, msk))
	message := domain.Message{
		UID:       "7",
		MessageID: "<m@example.com>",
		From:      "Иван <ivan@example.com>",
		Subject:   "Счёт на оплату",
		Body:      "Баланс изменился",
		Date:      time.Date(2026, 12, 5, 14, 32, 0, 0, msk),
		Link:      "https://mail.example.com/7",
	}
	items := Local([]domain.Message{message})
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	item := items[0]
	if item.Index != 1 || item.UID != "7" || item.MessageID != "<m@example.com>" {
		t.Fatalf("item = %+v", item)
	}
	if item.From != message.From || item.Subject != message.Subject || item.Link != message.Link {
		t.Fatalf("item = %+v", item)
	}
	if item.Category != domain.CategoryFinance || item.Importance != domain.ImportanceMedium {
		t.Fatalf("category/importance = %q/%q", item.Category, item.Importance)
	}
	if item.Date != "2026-12-05T14:32:00+03:00" {
		t.Fatalf("date = %q", item.Date)
	}
	if item.DateShort != "сегодня 14:32" {
		t.Fatalf("date_short = %q", item.DateShort)
	}
}

func TestLocalIndexesAndOrder(t *testing.T) {
	freezeNow(t, time.Date(2026, 12, 5, 15, 0, 0, 0, msk))
	items := Local([]domain.Message{
		{Subject: "Первое"},
		{Subject: "Второе"},
		{Subject: "Третье"},
	})
	if len(items) != 3 {
		t.Fatalf("items = %d, want 3", len(items))
	}
	for position, item := range items {
		if item.Index != position+1 {
			t.Fatalf("item %d: index = %d", position, item.Index)
		}
	}
}

func TestLocalDateShort(t *testing.T) {
	freezeNow(t, time.Date(2026, 12, 5, 15, 0, 0, 0, msk))
	cases := []struct {
		name string
		date time.Time
		want string
	}{
		{"today", time.Date(2026, 12, 5, 14, 32, 0, 0, msk), "сегодня 14:32"},
		{"yesterday", time.Date(2026, 12, 4, 9, 10, 0, 0, msk), "вчера 09:10"},
		{"two days ago", time.Date(2026, 12, 3, 11, 0, 0, 0, msk), "3 дек"},
		{"within week", time.Date(2026, 11, 29, 11, 0, 0, 0, msk), "29 ноя"},
		{"seven days", time.Date(2026, 11, 28, 11, 0, 0, 0, msk), "28 ноя"},
		{"eight days", time.Date(2026, 11, 27, 11, 0, 0, 0, msk), "27.11.2026"},
		{"previous year", time.Date(2025, 12, 4, 11, 0, 0, 0, msk), "04.12.2025"},
		{"older than week across month", time.Date(2026, 5, 31, 11, 0, 0, 0, msk), "31.05.2026"},
		{"zero date", time.Time{}, ""},
		{"utc converted to now zone", time.Date(2026, 12, 4, 22, 30, 0, 0, time.UTC), "сегодня 01:30"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			items := Local([]domain.Message{{Date: testCase.date}})
			if items[0].DateShort != testCase.want {
				t.Fatalf("date_short = %q, want %q", items[0].DateShort, testCase.want)
			}
		})
	}
}

func TestLocalDateShortAcrossYear(t *testing.T) {
	freezeNow(t, time.Date(2026, 1, 1, 10, 0, 0, 0, msk))
	items := Local([]domain.Message{{Date: time.Date(2025, 12, 31, 23, 0, 0, 0, msk)}})
	if items[0].DateShort != "вчера 23:00" {
		t.Fatalf("date_short = %q", items[0].DateShort)
	}
}

func TestLocalDateShortMonthName(t *testing.T) {
	freezeNow(t, time.Date(2026, 6, 3, 12, 0, 0, 0, msk))
	items := Local([]domain.Message{{Date: time.Date(2026, 5, 31, 11, 0, 0, 0, msk)}})
	if items[0].DateShort != "31 мая" {
		t.Fatalf("date_short = %q", items[0].DateShort)
	}
}

func TestLocalZeroDate(t *testing.T) {
	freezeNow(t, time.Date(2026, 12, 5, 15, 0, 0, 0, msk))
	items := Local([]domain.Message{{Subject: "Без даты"}})
	if items[0].Date != "" {
		t.Fatalf("date = %q, want empty", items[0].Date)
	}
	if items[0].DateShort != "" {
		t.Fatalf("date_short = %q, want empty", items[0].DateShort)
	}
}
