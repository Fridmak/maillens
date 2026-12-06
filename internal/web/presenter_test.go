package web

import (
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/domain"
)

func TestFormatGeneratedUsesPresenterZone(t *testing.T) {
	zone := time.FixedZone("UTC+5", 5*3600)
	got := formatGeneratedAt("2026-12-06T06:46:45Z", zone)
	if got != "06.12.2026 11:46" {
		t.Fatalf("formatGeneratedAt = %q, want 06.12.2026 11:46", got)
	}
	if utc := formatGeneratedAt("2026-12-06T06:46:45Z", time.UTC); utc != "06.12.2026 06:46" {
		t.Fatalf("UTC = %q", utc)
	}
}

func TestFormatGeneratedRejectsGarbage(t *testing.T) {
	if got := formatGeneratedAt("not a timestamp", time.UTC); got != "—" {
		t.Fatalf("garbage = %q, want an em dash", got)
	}
	if got := formatGeneratedAt("", time.UTC); got != "" {
		t.Fatalf("empty = %q", got)
	}
}

func TestShortDateAtCrossesMidnightInUserZone(t *testing.T) {
	zone := time.FixedZone("UTC+5", 5*3600)
	now := time.Date(2026, 12, 6, 0, 30, 0, 0, zone)
	// 2026-12-05T19:50Z is 00:50 on December 6 in +05.
	got := shortDateAt("2026-12-05T19:50:00Z", now)
	if got != "сегодня 00:50" {
		t.Fatalf("shortDateAt = %q, want сегодня 00:50", got)
	}
}

func TestCardIgnoresStaleDateShort(t *testing.T) {
	zone := time.FixedZone("UTC+5", 5*3600)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, zone)
	item := domain.Item{
		UID:       "1",
		Date:      "Sat, 05 Dec 2026 09:00:00 +0500",
		DateShort: "сегодня 09:00",
	}
	card := newCardViewAt(item, NewPresenter(zone, now))
	if card.DateHuman != "вчера 09:00" {
		t.Fatalf("DateHuman = %q, want вчера 09:00", card.DateHuman)
	}
}
