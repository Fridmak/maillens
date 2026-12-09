package notify

import (
	"encoding/json"
	"testing"

	"github.com/Fridmak/maillens/internal/domain"
)

func TestParseLevel(t *testing.T) {
	cases := map[string]Level{
		"":        LevelLow,
		"off":     LevelOff,
		"HIGH":    LevelHigh,
		" medium": LevelMedium,
		"low":     LevelLow,
		"weird":   LevelLow,
	}
	for input, want := range cases {
		if got := ParseLevel(input); got != want {
			t.Errorf("ParseLevel(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestLevelAllows(t *testing.T) {
	cases := []struct {
		level      Level
		importance domain.Importance
		want       bool
	}{
		{LevelOff, domain.ImportanceHigh, false},
		{LevelOff, domain.ImportanceLow, false},
		{LevelHigh, domain.ImportanceHigh, true},
		{LevelHigh, domain.ImportanceMedium, false},
		{LevelHigh, domain.ImportanceLow, false},
		{LevelMedium, domain.ImportanceHigh, true},
		{LevelMedium, domain.ImportanceMedium, true},
		{LevelMedium, domain.ImportanceLow, false},
		{LevelLow, domain.ImportanceHigh, true},
		{LevelLow, domain.ImportanceMedium, true},
		{LevelLow, domain.ImportanceLow, true},
		// An empty importance is treated as low so a classifier gap keeps
		// the message visible.
		{LevelMedium, "", false},
		{LevelLow, "", true},
	}
	for _, tc := range cases {
		if got := tc.level.Allows(tc.importance); got != tc.want {
			t.Errorf("%q.Allows(%q) = %v, want %v", tc.level, tc.importance, got, tc.want)
		}
	}
}

func TestLevelSerializesAsString(t *testing.T) {
	payload, err := json.Marshal(struct {
		Level Level `json:"level"`
	}{LevelMedium})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(payload) != `{"level":"medium"}` {
		t.Errorf("payload = %s", payload)
	}
}

func TestLevelNormalizeKeepsKnownValues(t *testing.T) {
	for _, level := range []Level{LevelOff, LevelHigh, LevelMedium, LevelLow} {
		if got := level.Normalize(); got != level {
			t.Errorf("Normalize(%q) = %q", level, got)
		}
	}
	if got := Level("bogus").Normalize(); got != LevelLow {
		t.Errorf("Normalize(bogus) = %q", got)
	}
}
