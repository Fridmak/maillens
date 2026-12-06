package web

import (
	"strings"
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/uimark"
)

func TestSettingsPageRendersAccountOptions(t *testing.T) {
	cfg := config.Default()
	cfg.Accounts = []config.Account{
		{ID: "acc-one", Email: "one@example.com", Enabled: true},
		{ID: "acc-two", Email: "two@example.com", Enabled: true},
	}
	cfg.ActiveAccount = "acc-two"
	page := RenderSettingsVersion(cfg, "", "", false, false, "", "")
	for _, want := range []string{
		`<option value="acc-one">one@example.com</option>`,
		`<option value="acc-two" selected>two@example.com</option>`,
		`value="two@example.com"`,
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("settings page misses %q", want)
		}
	}
	if strings.Contains(page, "loadAccounts") {
		t.Fatal("settings page still fills the account selector with a script")
	}
}

func TestDailyTokenInputAcceptsTheDefault(t *testing.T) {
	page := RenderSettingsVersion(config.Default(), "", "", false, false, "", "")
	start := strings.Index(page, `id="daily-token-limit"`)
	if start < 0 {
		t.Fatal("settings page has no token limit input")
	}
	end := strings.Index(page[start:], ">")
	if end < 0 {
		t.Fatal("token limit input is not closed")
	}
	tag := page[start : start+end]
	if !strings.Contains(tag, `step="1"`) {
		t.Fatalf("token limit input rejects the default: %s", tag)
	}
}

func TestAccountSwitcherReusesTheSharedSelect(t *testing.T) {
	if !strings.Contains(runJS, "select-wrap account-switch") {
		t.Fatal("account switcher does not use the shared select wrapper")
	}
	if !strings.Contains(runJS, "'Почта'") {
		t.Fatal("account switcher lost its accessible label")
	}
	if strings.Contains(runJS, "?????") {
		t.Fatal("account switcher label is not readable text")
	}
}

func TestPageTitlesCarryTheWindowMarker(t *testing.T) {
	presenter := NewPresenter(time.UTC, time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC))
	pages := map[string]string{
		"digest":   RenderDigestAt(sampleDigest(), nil, presenter),
		"settings": RenderSettingsVersion(config.Default(), "", "", false, false, "", ""),
		"check":    RenderCheck(),
	}
	want := uimark.TitleSuffix + "</title>"
	for name, page := range pages {
		if !strings.Contains(page, want) {
			t.Fatalf("%s page has no window marker %q", name, want)
		}
	}
}
