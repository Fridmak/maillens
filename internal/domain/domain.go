// Package domain contains the shared types of MailLens.
//
// The types mirror the JSON files used by the Python version, so the Go port
// can read an existing config, state and digest without a migration step.
package domain

import (
	"strings"
	"time"
)

// NoSubject is the display text stored when a message carries no Subject
// header. It is not a real subject, so a Gmail search must not use it.
const NoSubject = "(без темы)"

// Importance is the priority of a message.
type Importance string

const (
	// ImportanceHigh means the user has to act or decide.
	ImportanceHigh Importance = "высокая"
	// ImportanceMedium is useful information without an action today.
	ImportanceMedium Importance = "средняя"
	// ImportanceLow covers digests, promo and spam.
	ImportanceLow Importance = "низкая"
)

// Valid reports whether the value is one of the documented priorities.
func (i Importance) Valid() bool {
	switch i {
	case ImportanceHigh, ImportanceMedium, ImportanceLow:
		return true
	default:
		return false
	}
}

// ParseImportance maps English and Russian aliases to a canonical value.
// Unknown values fall back to ImportanceLow so one bad answer never hides mail.
func ParseImportance(value string) Importance {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "high", "critical", "urgent", "важное", "важно", "высокая":
		return ImportanceHigh
	case "medium", "normal", "средне", "средняя":
		return ImportanceMedium
	case "low", "низкая", "низко":
		return ImportanceLow
	default:
		return ImportanceLow
	}
}

// Category is the kind of message shown on the card.
type Category string

const (
	// CategoryPersonal is mail from a person the user knows.
	CategoryPersonal Category = "личное"
	// CategoryImportant needs a decision or an action.
	CategoryImportant Category = "важное"
	// CategoryQuestion is a question addressed to the user.
	CategoryQuestion Category = "вопрос"
	// CategoryFinance covers money, bills and payments.
	CategoryFinance Category = "финансы"
	// CategorySecurity covers account and sign-in alerts.
	CategorySecurity Category = "безопасность"
	// CategoryDelivery covers shipments and pickups.
	CategoryDelivery Category = "доставка"
	// CategoryNotice is an informational notice without an action.
	CategoryNotice Category = "уведомление"
	// CategoryNewsletter is bulk subscription mail.
	CategoryNewsletter Category = "рассылка"
	// CategorySpam is junk and obvious phishing.
	CategorySpam Category = "спам"
	// CategoryOther is the catch-all for unclassified mail.
	CategoryOther Category = "другое"
)

// Valid reports whether the category belongs to the documented list.
func (c Category) Valid() bool {
	switch c {
	case CategoryPersonal, CategoryImportant, CategoryQuestion, CategoryFinance,
		CategorySecurity, CategoryDelivery, CategoryNotice, CategoryNewsletter,
		CategorySpam, CategoryOther:
		return true
	default:
		return false
	}
}

// PluralRU returns the Russian plural form for count.
//
// The count is treated as non-negative, so a negative value selects many.
func PluralRU(count int, one, few, many string) string {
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

// ParseCategory maps legacy and unknown values to a known category.
func ParseCategory(value string) Category {
	text := strings.TrimSpace(value)
	aliases := map[string]Category{
		"приглашение":    CategoryQuestion,
		"собеседование":  CategoryQuestion,
		"вопрос hr":      CategoryQuestion,
		"оффер":          CategoryImportant,
		"отказ":          CategoryNotice,
		"статус отклика": CategoryNotice,
		"сервис":         CategoryNotice,
	}
	if mapped, ok := aliases[strings.ToLower(text)]; ok {
		return mapped
	}
	category := Category(text)
	if category.Valid() {
		return category
	}
	return CategoryOther
}

// Message is one mail fetched over IMAP before classification.
type Message struct {
	UID       string    `json:"uid"`
	MessageID string    `json:"message_id"`
	From      string    `json:"from"`
	Subject   string    `json:"subject"`
	Date      time.Time `json:"date"`
	DateRaw   string    `json:"date_raw"`
	Body      string    `json:"body"`
	Link      string    `json:"link"`
	// GmailID is the lower-case hexadecimal X-GM-MSGID. It is empty when the
	// server did not expose one, and the Link then falls back to a search.
	GmailID string `json:"gmail_id,omitempty"`
}

// Item is one classified message shown as a card.
type Item struct {
	Index      int        `json:"index"`
	UID        string     `json:"uid,omitempty"`
	MessageID  string     `json:"message_id,omitempty"`
	Category   Category   `json:"category"`
	Importance Importance `json:"importance"`
	Summary    string     `json:"summary"`
	Action     string     `json:"action"`
	From       string     `json:"from"`
	Subject    string     `json:"subject"`
	Date       string     `json:"date"`
	DateShort  string     `json:"date_short,omitempty"`
	Link       string     `json:"link"`
	// GmailID is the lower-case hexadecimal X-GM-MSGID used by the direct link.
	GmailID string `json:"gmail_id,omitempty"`
	// Search is the full Gmail search query that finds the message when a
	// direct link cannot be opened, such as in the mobile Gmail app.
	Search string `json:"search,omitempty"`
}

// HistoryEntry is a processed message shown in the history block.
type HistoryEntry struct {
	UID        string     `json:"uid"`
	MessageID  string     `json:"message_id,omitempty"`
	Subject    string     `json:"subject"`
	From       string     `json:"from,omitempty"`
	Date       string     `json:"date"`
	Importance Importance `json:"importance"`
	Category   Category   `json:"category"`
	Summary    string     `json:"summary,omitempty"`
	Action     string     `json:"action,omitempty"`
	Link       string     `json:"link,omitempty"`
	// GmailID is the lower-case hexadecimal X-GM-MSGID used by the direct link.
	GmailID string `json:"gmail_id,omitempty"`
	// Search is the full Gmail search query that finds the message when a
	// direct link cannot be opened, such as in the mobile Gmail app.
	Search    string `json:"search,omitempty"`
	Processed string `json:"processed"`
}

// State is the processed-message journal stored in state.json.
type State struct {
	UIDValidity string         `json:"uidvalidity"`
	Seen        []HistoryEntry `json:"seen"`
}

// Digest is the content of digest.json consumed by the page.
type Digest struct {
	// AccountID names the mailbox the digest was served for. The application
	// attaches it to the returned copy; digest.json does not store it.
	AccountID string `json:"account_id,omitempty"`
	// AccountEmail is the mailbox address of AccountID, attached the same
	// way. Link fallbacks rebuilt on read use it for authuser; digest.json
	// does not store it either.
	AccountEmail string         `json:"-"`
	Generated    string         `json:"generated"`
	Updated      string         `json:"updated,omitempty"`
	Revision     int            `json:"revision"`
	Complete     bool           `json:"complete"`
	Scanned      int            `json:"scanned"`
	Target       int            `json:"target"`
	Pending      int            `json:"pending,omitempty"`
	Total        int            `json:"total"`
	Mode         string         `json:"mode"`
	Source       string         `json:"source"`
	Cutoff       string         `json:"cutoff"`
	Note         string         `json:"note"`
	History      []HistoryEntry `json:"history"`
	UIDValidity  string         `json:"uidvalidity"`
	Items        []Item         `json:"items"`
}

// ToHistory converts a card into a history record.
func (i Item) ToHistory(processed time.Time) HistoryEntry {
	return HistoryEntry{
		UID:        i.UID,
		MessageID:  i.MessageID,
		Subject:    i.Subject,
		From:       i.From,
		Date:       i.Date,
		Importance: i.Importance,
		Category:   i.Category,
		Summary:    i.Summary,
		Action:     i.Action,
		Link:       i.Link,
		GmailID:    i.GmailID,
		Search:     i.Search,
		Processed:  processed.Format(time.RFC3339),
	}
}
