package uimark

import "testing"

func TestTitle(t *testing.T) {
	cases := []struct {
		page string
		want string
	}{
		{"Дайджест почты", "Дайджест почты — MailLens"},
		{"Настройки", "Настройки — MailLens"},
		{"  Проверка  ", "Проверка — MailLens"},
		{"", "MailLens"},
		{"   ", "MailLens"},
		{"Проверка — MailLens", "Проверка — MailLens"},
		{"Проверка — MailLens   ", "Проверка — MailLens"},
		{"Дайджест — MailLens внутри", "Дайджест — MailLens внутри — MailLens"},
	}
	for _, tc := range cases {
		if got := Title(tc.page); got != tc.want {
			t.Errorf("Title(%q) = %q, want %q", tc.page, got, tc.want)
		}
	}
}

func TestTitleIsIdempotentForNonEmptyPages(t *testing.T) {
	pages := []string{"Дайджест почты", "Настройки", "Почта — итоги", "x"}
	for _, page := range pages {
		once := Title(page)
		if twice := Title(once); twice != once {
			t.Errorf("Title(Title(%q)) = %q, want %q", page, twice, once)
		}
	}
}

func TestTitleProducesMatchingWindowTitles(t *testing.T) {
	pages := []string{"Дайджест почты", "Настройки", "Проверка", "Почта — итоги"}
	for _, page := range pages {
		title := Title(page)
		if !Matches(title) {
			t.Errorf("Matches(Title(%q)) = false for %q", page, title)
		}
	}
}

func TestMatches(t *testing.T) {
	app := Title("Дайджест почты")
	cases := []struct {
		name  string
		title string
		want  bool
	}{
		{"app window", app, true},
		{"trailing spaces", app + "   ", true},
		{"suffix only", TitleSuffix, true},
		{"suffix only with spaces", "  " + TitleSuffix + "  ", true},
		{"browser tab", app + " — Личный: Microsoft Edge", false},
		{"empty", "", false},
		{"bare app name", "MailLens", false},
		{"suffix without separator space", "— MailLens", false},
		{"hyphen separator", "Дайджест почты - MailLens", false},
		{"lowercase marker", "Дайджест почты — maillens", false},
		{"marker in the middle", "MailLens — Дайджест почты", false},
		{"unrelated window", "Notepad", false},
	}
	for _, tc := range cases {
		if got := Matches(tc.title); got != tc.want {
			t.Errorf("%s: Matches(%q) = %v, want %v", tc.name, tc.title, got, tc.want)
		}
	}
}

func TestMatchesSuffixRejectsEmptySuffix(t *testing.T) {
	if MatchesSuffix("Дайджест почты — MailLens", "") {
		t.Error("an empty suffix matched a window title")
	}
}
