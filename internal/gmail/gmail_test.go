package gmail

import (
	"net/url"
	"strings"
	"testing"

	"github.com/Fridmak/maillens/internal/domain"
)

func escape(value string) string {
	return strings.ReplaceAll(url.QueryEscape(value), "+", "%20")
}

func TestSearchLink(t *testing.T) {
	if got, want := SearchLink("rfc822msgid:abc@example.com", ""), searchBase+escape("rfc822msgid:abc@example.com"); got != want {
		t.Fatalf("link = %q, want %q", got, want)
	}
	if got, want := SearchLink(SearchQuery("", "Hello world", ""), ""), searchBase+escape("subject:(\"Hello world\")"); got != want {
		t.Fatalf("subject-only link = %q, want %q", got, want)
	}
	if got, want := SearchLink(SearchQuery("", "Ваши товары уже в пункте выдачи", "\"Ozon\" <mailer@sender.ozon.ru>"), "apbatin2005@gmail.com"), accountBase+"apbatin2005%40gmail.com#search/"+escape("from:(sender.ozon.ru) subject:(\"Ваши товары уже в пункте выдачи\")"); got != want {
		t.Fatalf("ozon link = %q, want %q", got, want)
	}
}

func TestSearchQueryRejectsSyntheticMessageID(t *testing.T) {
	const broken = "6b1a9db4.18916e69.17d01e.a78dSMTPIN_ADDED_BROKEN@mx.google.com"
	got := SearchQuery(broken, "Ваши товары уже в пункте выдачи", "\"Ozon\" <mailer@sender.ozon.ru>")
	want := "from:(sender.ozon.ru) subject:(\"Ваши товары уже в пункте выдачи\")"
	if got != want {
		t.Fatalf("query = %q, want %q", got, want)
	}
}

func TestSearchQuerySkipsNoSubjectPlaceholder(t *testing.T) {
	got := SearchQuery("", domain.NoSubject, "sender@example.com")
	if want := "from:(example.com)"; got != want {
		t.Fatalf("query = %q, want %q", got, want)
	}
}

func TestDirectLink(t *testing.T) {
	if got, want := DirectLink(HexID(1278455344230334865), ""), messageBase+"11bdfc5cae0c8191"; got != want {
		t.Fatalf("direct link = %q, want %q", got, want)
	}
	if got, want := DirectLink(HexID(1278455344230334865), "apbatin2005@gmail.com"), accountBase+"apbatin2005%40gmail.com#all/11bdfc5cae0c8191"; got != want {
		t.Fatalf("direct link with authuser = %q, want %q", got, want)
	}
	if got, want := DirectLink("11BDFC5CAE0C8191", ""), messageBase+"11bdfc5cae0c8191"; got != want {
		t.Fatalf("direct link must normalize case: %q, want %q", got, want)
	}
}

func TestUsableMessageID(t *testing.T) {
	if UsableMessageID("") {
		t.Fatal("empty Message-ID must not be usable")
	}
	if UsableMessageID("abcSMTPIN_ADDED_BROKEN@mx.google.com") {
		t.Fatal("synthetic broken Message-ID must not be usable")
	}
	if UsableMessageID("message@mx.google.com") {
		t.Fatal("google-injected Message-ID must not be usable")
	}
	if !UsableMessageID("real@example.com") {
		t.Fatal("ordinary Message-ID must be usable")
	}
}
