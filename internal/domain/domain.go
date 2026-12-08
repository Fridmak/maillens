// Package domain contains the shared types of MailLens.
//
// The types mirror the JSON files used by the Python version, so the Go port
// can read an existing config, state and digest without a migration step.
package domain

import (
	"strings"
	"time"
)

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
	CategoryPersonal   Category = "личное"
	CategoryImportant  Category = "важное"
	CategoryQuestion   Category = "вопрос"
	CategoryFinance    Category = "финансы"
	CategorySecurity   Category = "безопасность"
	CategoryDelivery   Category = "доставка"
	CategoryNotice     Category = "уведомление"
	CategoryNewsletter Category = "рассылка"
	CategorySpam       Category = "спам"
	CategoryOther      Category = "другое"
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
	Processed  string     `json:"processed"`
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
	AccountID   string         `json:"account_id,omitempty"`
	Generated   string         `json:"generated"`
	Updated     string         `json:"updated,omitempty"`
	Revision    int            `json:"revision"`
	Complete    bool           `json:"complete"`
	Scanned     int            `json:"scanned"`
	Target      int            `json:"target"`
	Pending     int            `json:"pending,omitempty"`
	Total       int            `json:"total"`
	Mode        string         `json:"mode"`
	Source      string         `json:"source"`
	Cutoff      string         `json:"cutoff"`
	Note        string         `json:"note"`
	History     []HistoryEntry `json:"history"`
	UIDValidity string         `json:"uidvalidity"`
	Items       []Item         `json:"items"`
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
		Processed:  processed.Format(time.RFC3339),
	}
}
