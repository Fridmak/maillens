package maildate

import (
	"testing"
	"time"
)

func TestParseKeepsExplicitZones(t *testing.T) {
	cases := []struct {
		name  string
		value string
		want  time.Time
	}{
		{
			name:  "rfc3339 utc",
			value: "2026-12-06T06:46:45Z",
			want:  time.Date(2026, 12, 6, 6, 46, 45, 0, time.UTC),
		},
		{
			name:  "rfc3339 offset",
			value: "2026-12-06T11:46:45+05:00",
			want:  time.Date(2026, 12, 6, 6, 46, 45, 0, time.UTC),
		},
		{
			name:  "rfc5322 with gmail comment",
			value: "Thu, 04 Dec 2026 09:10:00 +0300 (MSK)",
			want:  time.Date(2026, 12, 4, 6, 10, 0, 0, time.UTC),
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, ok := Parse(test.value, time.UTC)
			if !ok {
				t.Fatalf("Parse(%q) failed", test.value)
			}
			if !got.Equal(test.want) {
				t.Fatalf("Parse(%q) = %s, want %s", test.value, got.UTC(), test.want.UTC())
			}
		})
	}
}

func TestParseUsesFallbackForWallClock(t *testing.T) {
	zone := time.FixedZone("UTC+5", 5*3600)
	got, ok := Parse("2026-12-06 11:46:45", zone)
	if !ok {
		t.Fatal("Parse failed")
	}
	want := time.Date(2026, 12, 6, 11, 46, 45, 0, zone)
	if !got.Equal(want) {
		t.Fatalf("Parse = %s, want %s", got, want)
	}
}

func TestParseRejectsGarbage(t *testing.T) {
	if _, ok := Parse("not a date", time.UTC); ok {
		t.Fatal("garbage parsed as a date")
	}
	if _, ok := Parse("  ", time.UTC); ok {
		t.Fatal("empty value parsed as a date")
	}
}

func TestParseDateOnlyIsMidnightInFallback(t *testing.T) {
	zone := time.FixedZone("UTC+5", 5*3600)
	got, ok := Parse("2026-12-06", zone)
	if !ok {
		t.Fatal("Parse failed")
	}
	if got.Hour() != 0 || got.Minute() != 0 {
		t.Fatalf("date-only value = %s, want local midnight", got)
	}
	if _, offset := got.Zone(); offset != 5*3600 {
		t.Fatalf("offset = %d, want %d", offset, 5*3600)
	}
}
