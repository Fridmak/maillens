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
	page := RenderSettingsWithProblem(cfg, "", "", false, false, "", "", "")
	for _, want := range []string{
		`<option value="acc-one">one@example.com</option>`,
		`<option value="acc-two" selected>two@example.com</option>`,
		`value="two@example.com"`,
		`data-account="acc-two"`,
		`id="mail-form"`,
		`id="model-form"`,
		`id="limits-form"`,
		`href="/help/mail-password"`,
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
	page := RenderSettingsWithProblem(config.Default(), "", "", false, false, "", "", "")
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

func TestHelpPasswordPage(t *testing.T) {
	page := RenderHelpPassword()
	for _, want := range []string{
		"Пароль приложения",
		"myaccount.google.com/security",
		"myaccount.google.com/apppasswords",
		"двухэтапную аутентификацию",
		"16 символов",
		`href="/settings"`,
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("help page misses %q", want)
		}
	}
}

func TestDigestPageCarriesTheAccount(t *testing.T) {
	presenter := NewPresenter(time.UTC, time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC))
	presenter.AccountID = "acc-test"
	page := RenderDigestAt(sampleDigest(), nil, presenter)
	if !strings.Contains(page, `data-account="acc-test"`) {
		t.Fatal("digest page does not mark its mailbox")
	}

	hostile := `acc-"><script>alert(1)</script>`
	presenter.AccountID = hostile
	page = RenderDigestAt(sampleDigest(), nil, presenter)
	if strings.Contains(page, `<script>alert(1)</script>`) {
		t.Fatal("account id was not escaped in the page attribute")
	}
	if !strings.Contains(page, "&lt;script&gt;") {
		t.Fatal("escaped account id is missing")
	}
}

func TestPageTitlesCarryTheWindowMarker(t *testing.T) {
	presenter := NewPresenter(time.UTC, time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC))
	pages := map[string]string{
		"digest":   RenderDigestAt(sampleDigest(), nil, presenter),
		"settings": RenderSettingsWithProblem(config.Default(), "", "", false, false, "", "", ""),
		"check":    RenderCheck(),
	}
	want := uimark.TitleSuffix + "</title>"
	for name, page := range pages {
		if !strings.Contains(page, want) {
			t.Fatalf("%s page has no window marker %q", name, want)
		}
	}
}
