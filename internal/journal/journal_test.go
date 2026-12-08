package journal

import "testing"

func TestNormalizeMessageID(t *testing.T) {
	cases := map[string]string{
		"<id@example.com>":       "id@example.com",
		" id@example.com ":       "id@example.com",
		"< id@example.com >":     "id@example.com",
		"\t<id@example.com>\r\n": "id@example.com",
		"id@example.com":         "id@example.com",
		"<<id@example.com>>":     "id@example.com",
		"<>":                     "",
		"   ":                    "",
	}
	for input, want := range cases {
		if got := NormalizeMessageID(input); got != want {
			t.Errorf("NormalizeMessageID(%q) = %q, want %q", input, got, want)
		}
		if again := NormalizeMessageID(want); again != want {
			t.Errorf("NormalizeMessageID is not idempotent: %q -> %q", want, again)
		}
	}
}
