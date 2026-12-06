package timewindow

import (
	"testing"
	"time"
)

func fixedZone(seconds int) *time.Location {
	return time.FixedZone("test", seconds)
}

func TestResolveCutoffUsesLocalMidnight(t *testing.T) {
	zone := fixedZone(5 * 3600)
	now := time.Date(2026, 12, 6, 15, 0, 0, 0, zone)

	got, err := Resolve(now, zone, "2026-12-06", 7)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	want := time.Date(2026, 12, 6, 0, 0, 0, 0, zone)
	if !got.From.Equal(want) {
		t.Fatalf("From = %s, want %s", got.From, want)
	}
	if got.Mode != ModeCutoff || got.DisplayCutoff() != "2026-12-06" {
		t.Fatalf("mode=%v cutoff=%q", got.Mode, got.DisplayCutoff())
	}
	if !got.FiltersDisplay() {
		t.Fatal("cutoff must filter the displayed cards")
	}
}

func TestResolveCutoffDiffersByNameZone(t *testing.T) {
	utc, err := Resolve(time.Now(), time.UTC, "2026-12-06", 7)
	if err != nil {
		t.Fatal(err)
	}
	plusFive, err := Resolve(time.Now(), fixedZone(5*3600), "2026-12-06", 7)
	if err != nil {
		t.Fatal(err)
	}
	if utc.From.Sub(plusFive.From) != 5*time.Hour {
		t.Fatalf("offset between windows = %s, want 5h", utc.From.Sub(plusFive.From))
	}
}

func TestResolveDaysBackStartsAtLocalMidnight(t *testing.T) {
	zone := fixedZone(5 * 3600)
	now := time.Date(2026, 12, 6, 15, 0, 0, 0, zone)

	got, err := Resolve(now, zone, "", 7)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	want := time.Date(2026, 11, 29, 0, 0, 0, 0, zone)
	if !got.From.Equal(want) {
		t.Fatalf("From = %s, want %s", got.From, want)
	}
	if got.FiltersDisplay() {
		t.Fatal("a rolling lookback must not hide stored cards")
	}
}

func TestContainsBoundary(t *testing.T) {
	zone := fixedZone(5 * 3600)
	window, err := Resolve(time.Now(), zone, "2026-12-06", 7)
	if err != nil {
		t.Fatal(err)
	}
	before := time.Date(2026, 12, 5, 23, 59, 59, 999, zone)
	exact := time.Date(2026, 12, 6, 0, 0, 0, 0, zone)
	after := time.Date(2026, 12, 6, 0, 0, 0, 1, zone)

	if window.Contains(before) {
		t.Fatal("mail before midnight must be hidden")
	}
	if !window.Contains(exact) {
		t.Fatal("mail at midnight must be visible")
	}
	if !window.Contains(after) {
		t.Fatal("mail after midnight must be visible")
	}
	if !window.Contains(time.Time{}) {
		t.Fatal("an unknown date must be kept")
	}
}

func TestSearchFromIsOneDayEarlier(t *testing.T) {
	zone := fixedZone(5 * 3600)
	window, err := Resolve(time.Now(), zone, "2026-12-06", 7)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 5, 0, 0, 0, 0, zone)
	if !window.SearchFrom().Equal(want) {
		t.Fatalf("SearchFrom = %s, want %s", window.SearchFrom(), want)
	}
	if stamp := window.SearchFrom().Format("02-Jan-2006"); stamp != "05-Dec-2026" {
		t.Fatalf("IMAP date = %q, want 05-Dec-2026", stamp)
	}
}

func TestResolveRejectsInvalidInput(t *testing.T) {
	if _, err := Resolve(time.Now(), nil, "2026-12-06", 7); err == nil {
		t.Fatal("nil location accepted")
	}
	if _, err := Resolve(time.Now(), time.UTC, "2026-13-01", 7); err == nil {
		t.Fatal("invalid date accepted")
	}
	if _, err := Resolve(time.Now(), time.UTC, "", 0); err == nil {
		t.Fatal("zero days accepted")
	}
	if _, err := Resolve(time.Now(), time.UTC, "", -1); err == nil {
		t.Fatal("negative days accepted")
	}
}

func TestZoneLabel(t *testing.T) {
	window := Window{Location: fixedZone(5 * 3600)}
	label := window.ZoneLabel()
	if label != "test (UTC+05:00)" {
		t.Fatalf("label = %q", label)
	}
}
