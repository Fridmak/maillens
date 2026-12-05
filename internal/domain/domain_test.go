package domain

import (
	"testing"
	"time"
)

func TestImportanceValidAndParse(t *testing.T) {
	valid := []Importance{ImportanceHigh, ImportanceMedium, ImportanceLow}
	for _, value := range valid {
		if !value.Valid() {
			t.Fatalf("%q must be valid", value)
		}
	}
	if Importance("urgent").Valid() {
		t.Fatal("unknown importance accepted")
	}

	cases := map[string]Importance{
		"high":     ImportanceHigh,
		"critical": ImportanceHigh,
		" urgent ": ImportanceHigh,
		"важное":   ImportanceHigh,
		"medium":   ImportanceMedium,
		"высокая":  ImportanceHigh,
		"средняя":  ImportanceMedium,
		"низкая":   ImportanceLow,
		"normal":   ImportanceMedium,
		"low":      ImportanceLow,
		"unknown":  ImportanceLow,
		"":         ImportanceLow,
	}
	for input, want := range cases {
		if got := ParseImportance(input); got != want {
			t.Fatalf("ParseImportance(%q)=%q, want %q", input, got, want)
		}
	}
}

func TestCategoryValidAndParse(t *testing.T) {
	for _, value := range []Category{
		CategoryPersonal, CategoryImportant, CategoryQuestion, CategoryFinance,
		CategorySecurity, CategoryDelivery, CategoryNotice, CategoryNewsletter,
		CategorySpam, CategoryOther,
	} {
		if !value.Valid() {
			t.Fatalf("%q must be valid", value)
		}
	}
	if Category("нечто").Valid() {
		t.Fatal("unknown category accepted")
	}

	cases := map[string]Category{
		"приглашение":    CategoryQuestion,
		"Собеседование":  CategoryQuestion,
		"вопрос HR":      CategoryQuestion,
		"оффер":          CategoryImportant,
		"отказ":          CategoryNotice,
		"статус отклика": CategoryNotice,
		"сервис":         CategoryNotice,
		"финансы":        CategoryFinance,
		"unknown":        CategoryOther,
		"":               CategoryOther,
	}
	for input, want := range cases {
		if got := ParseCategory(input); got != want {
			t.Fatalf("ParseCategory(%q)=%q, want %q", input, got, want)
		}
	}
}

func TestItemToHistory(t *testing.T) {
	item := Item{
		UID: "42", MessageID: "<m@x>", Subject: "Тема", Date: "Fri, 05 Dec 2026 10:00:00 +0500",
		Importance: ImportanceHigh, Category: CategoryQuestion, Summary: "суть",
		Action: "ответить", Link: "https://mail.google.com/x",
	}
	processed := time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC)
	entry := item.ToHistory(processed)
	if entry.UID != "42" || entry.MessageID != "<m@x>" || entry.Subject != "Тема" {
		t.Fatalf("identity mismatch: %+v", entry)
	}
	if entry.Importance != ImportanceHigh || entry.Category != CategoryQuestion {
		t.Fatalf("classification mismatch: %+v", entry)
	}
	if entry.Summary != "суть" || entry.Action != "ответить" || entry.Link == "" {
		t.Fatalf("content mismatch: %+v", entry)
	}
	if entry.Processed != "2026-12-05T20:00:00Z" {
		t.Fatalf("processed=%q", entry.Processed)
	}
}
