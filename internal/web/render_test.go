package web

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/llmprovider"
	"github.com/Fridmak/maillens/internal/notify"
)

// renderDigest renders with the platform zone for tests that do not care
// about the presenter.
func renderDigest(d domain.Digest, history []domain.HistoryEntry) string {
	return RenderDigestAt(d, history, NewPresenter(time.Local, time.Now()))
}

// renderSettings renders the settings page without a version or a secret
// warning.
func renderSettings(cfg config.Config, instructions, contract string, passwordSet, apiKeySet bool, apiKeyMasked string) string {
	return RenderSettingsWithProblem(cfg, instructions, contract, passwordSet, apiKeySet, apiKeyMasked, "", "")
}

// sampleDigest builds a digest with two entries and one history row.
func sampleDigest() domain.Digest {
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 9, 30, 0, 0, now.Location())
	yesterday := today.AddDate(0, 0, -1)
	return domain.Digest{
		Generated: today.Format(time.RFC3339),
		Revision:  4,
		Complete:  true,
		Scanned:   2,
		Target:    2,
		Pending:   3,
		Total:     2,
		Mode:      "модель test-model · неактуально до 2026-12-01",
		Source:    "llm",
		Cutoff:    "2026-12-01",
		Note:      "Показан прошлый дайджест.",
		Items: []domain.Item{
			{
				Index:      1,
				UID:        "uid-1",
				MessageID:  "<one@example.com>",
				Category:   domain.CategoryQuestion,
				Importance: domain.ImportanceHigh,
				Summary:    "Приглашение на собеседование.",
				Action:     "Ответить в течение дня.",
				From:       `"Иван Петров" <ivan@example.com>`,
				Subject:    "Собеседование завтра",
				Date:       today.Format(time.RFC3339),
				DateShort:  "сегодня 09:30",
				Link:       "https://mail.google.com/mail/u/0/#search/rfc822msgid:one",
			},
			{
				Index:      2,
				UID:        "uid-2",
				Category:   domain.CategoryNewsletter,
				Importance: domain.ImportanceMedium,
				Summary:    "Дайджест новостей.",
				From:       "news@example.com",
				Subject:    "Новости недели",
				Date:       yesterday.Format(time.RFC3339),
				Link:       "https://mail.google.com/mail/u/0/#search/news",
			},
		},
		History: []domain.HistoryEntry{
			{
				UID:        "uid-old",
				Subject:    "Старое письмо",
				Date:       yesterday.Format(time.RFC3339),
				Importance: domain.ImportanceLow,
				Category:   domain.CategoryNotice,
				Summary:    "Краткое содержание.",
				Action:     "Ничего не делать.",
				Processed:  today.Format(time.RFC3339),
			},
		},
	}
}

func TestRenderDigestContainsPageParts(t *testing.T) {
	page := renderDigest(sampleDigest(), nil)
	markers := []string{
		"<!doctype html>",
		`<html lang="ru" data-theme="dark">`,
		"Дайджест почты",
		`class="sidebar"`,
		`id="side-accounts"`,
		`class="tabbar"`,
		`class="mobile-bar"`,
		`id="verdict"`,
		`id="verdictLine"`,
		`2 письма требуют внимания`,
		`Высоких — 1.`,
		`id="filters"`,
		`id="sortSelect"`,
		`id="digest-search"`,
		`id="view-toggle"`,
		`class="entry" data-priority="high"`,
		`class="entry" data-priority="medium"`,
		`class="entry-when"`,
		`class="entry-cat"`,
		`>сегодня 09:30</time>`,
		`>вчера 09:30</time>`,
		`class="entry-domain" title="ivan@example.com">example.com`,
		`Собеседование завтра`,
		`Иван Петров`,
		`aria-label="Открыть в Gmail: Собеседование завтра"`,
		`class="entry-read"`,
		`id="stateEmpty"`,
		`id="stateError"`,
		`id="historySection"`,
		`class="ledger-row"`,
		`class="ledger-item"`,
		"Старое письмо",
		`прочитано`,
		`id="toast"`,
		`id="digestMode"`,
		"модель test-model",
		`data-run`,
		`id="run-start"`,
		`data-usage="last-run-time"`,
		`href="/assets/fonts/manrope-cyr.woff2"`,
		`rel="icon" href="data:image/svg`,
	}
	for _, marker := range markers {
		if !strings.Contains(page, marker) {
			t.Errorf("digest page is missing marker %q", marker)
		}
	}
	if !strings.Contains(page, `id="verdictBar" hidden`) {
		t.Error("completed digest does not hide the verdict progress bar")
	}
	if !strings.Contains(page, `id="stateEmpty" hidden`) {
		t.Error("digest with entries still shows the empty state")
	}
	if !strings.Contains(page, "2 письма") {
		t.Error("digest page does not contain the Russian plural count")
	}
}

func TestRenderDigestEmbedsAssets(t *testing.T) {
	page := renderDigest(sampleDigest(), nil)
	if !strings.Contains(digestCSS, ".entry {") || !strings.Contains(digestCSS, "--accent") {
		t.Fatal("embedded CSS does not look like digest.css")
	}
	if !strings.Contains(digestCSS, "@font-face") {
		t.Fatal("embedded CSS does not declare the local fonts")
	}
	if !strings.Contains(digestJS, "entry-read") || !strings.Contains(digestJS, "/api/mark-all") {
		t.Fatal("embedded JS does not look like digest.js")
	}
	if !strings.Contains(runJS, "MailLensRun") || !strings.Contains(runJS, "/api/refresh") {
		t.Fatal("embedded JS does not look like run.js")
	}
	if !strings.Contains(usageJS, "/api/usage") {
		t.Fatal("embedded JS does not look like usage.js")
	}
	if !strings.Contains(shellJS, "mailLens.theme") || !strings.Contains(shellJS, "mailLens.view") {
		t.Fatal("embedded JS does not look like shell.js")
	}
	if !strings.Contains(page, digestCSS) {
		t.Error("digest page does not inline the stylesheet")
	}
	for _, script := range []string{runJS, usageJS, digestJS, shellJS} {
		if !strings.Contains(page, script) {
			t.Error("digest page does not inline a shared script")
		}
	}
	if strings.Index(page, runJS) > strings.Index(page, usageJS) ||
		strings.Index(page, usageJS) > strings.Index(page, digestJS) {
		t.Error("scripts are not ordered run, usage, digest")
	}
	if CSS() != digestCSS {
		t.Error("CSS() does not return the embedded stylesheet")
	}
	if JS() != digestJS {
		t.Error("JS() does not return the embedded script")
	}
}

func TestRenderDigestEmptyState(t *testing.T) {
	digest := domain.Digest{
		Generated: time.Now().Format(time.RFC3339),
		Complete:  true,
		Note:      "Новых писем нет.",
	}
	page := renderDigest(digest, []domain.HistoryEntry{})
	if !strings.Contains(page, "Новых писем нет") {
		t.Error("empty digest page does not say that there is no mail")
	}
	if !strings.Contains(page, "Пока пусто") {
		t.Error("empty digest has no verdict")
	}
	state := tagWithID(t, page, "stateEmpty")
	if strings.Contains(state, "hidden") {
		t.Errorf("empty state is hidden: %s", state)
	}
	if tag := tagWithID(t, page, "list"); !strings.Contains(tag, "hidden") {
		t.Errorf("list is visible without items: %s", tag)
	}
	if tag := tagWithID(t, page, "readAllWrap"); !strings.Contains(tag, "hidden") {
		t.Errorf("read-all row is visible without items: %s", tag)
	}
	if tag := tagWithID(t, page, "historySection"); !strings.Contains(tag, "hidden") {
		t.Errorf("empty history section is visible: %s", tag)
	}
	if !strings.Contains(page, "Пока ничего не обработано.") {
		t.Error("empty history placeholder is missing")
	}
	// The toolbar stays visible: it holds the only rebuild button.
	if tag := tagWithID(t, page, "toolbar"); strings.Contains(tag, "hidden") {
		t.Errorf("toolbar is hidden without items: %s", tag)
	}
}

func TestRenderDigestFirstRun(t *testing.T) {
	page := renderDigest(domain.Digest{}, nil)
	if !strings.Contains(page, "Пока пусто") {
		t.Error("first run does not say that no digest was built")
	}
	if !strings.Contains(page, ">Собрать дайджест</span>") {
		t.Error("first run does not offer the first run button")
	}
	state := tagWithID(t, page, "stateEmpty")
	if strings.Contains(state, "hidden") {
		t.Errorf("first-run empty state is hidden: %s", state)
	}
	if !strings.Contains(page, `data-run`) || !strings.Contains(page, `id="run-start"`) {
		t.Error("first-run page has no run component")
	}
	if !strings.Contains(page, `class="btn btn-quiet" href="/settings">Настроить почту</a>`) {
		t.Error("first-run empty state has no settings link")
	}
	if tag := tagWithID(t, page, "verdictBar"); !strings.Contains(tag, "hidden") {
		t.Errorf("empty digest shows the progress bar: %s", tag)
	}
}

func TestRenderDigestShowsProgress(t *testing.T) {
	digest := sampleDigest()
	digest.Complete = false
	digest.Scanned = 3
	digest.Target = 10
	page := renderDigest(digest, nil)
	banner := tagWithID(t, page, "verdictBar")
	if strings.Contains(banner, "hidden") {
		t.Errorf("running digest hides the verdict bar: %s", banner)
	}
	if !strings.Contains(page, `id="verdictFill" style="transform:scaleX(0.3)"`) {
		t.Error("progress bar is not scaled to 30%")
	}
	if !strings.Contains(page, `id="verdictNote"`) {
		t.Error("progress state has no verdict note")
	}
}

func TestRenderDigestUsesDigestHistoryWhenNil(t *testing.T) {
	digest := sampleDigest()
	page := renderDigest(digest, nil)
	if !strings.Contains(page, "Старое письмо") {
		t.Error("nil history does not fall back to digest.History")
	}
}

func TestRenderDigestEscapesUserData(t *testing.T) {
	digest := domain.Digest{
		Generated: time.Now().Format(time.RFC3339),
		Complete:  true,
		Note:      `<script>alert("note")</script>`,
		Mode:      `<b>mode</b>`,
		Cutoff:    `"><script>alert(3)</script>`,
		Items: []domain.Item{
			{
				UID:        `uid"><script>alert("uid")</script>`,
				Category:   domain.Category(`<script>alert("category")</script>`),
				Importance: domain.ImportanceHigh,
				Summary:    `<img src=x onerror=alert("summary")>`,
				Action:     `'><script>alert("action")</script>`,
				From:       `Evil" onmouseover="alert("from") <evil@example.com>`,
				Subject:    `<script>alert("subject")</script>`,
				Date:       time.Now().Format(time.RFC3339),
				Link:       `javascript:alert("link")`,
			},
		},
	}
	page := renderDigest(digest, []domain.HistoryEntry{{
		Subject:    `<script>alert("history")</script>`,
		Importance: domain.ImportanceLow,
		Category:   domain.Category(`<b>cat</b>`),
		Link:       `javascript:alert("history-link")`,
		Summary:    `<svg onload=alert("history-summary")>`,
		Processed:  time.Now().Format(time.RFC3339),
	}})
	rawPayloads := []string{
		`<script>alert("subject")</script>`,
		`<img src=x onerror=alert("summary")>`,
		`<script>alert("action")</script>`,
		`<script>alert("history")</script>`,
		`<svg onload=alert("history-summary")>`,
		`javascript:alert`,
		`onmouseover="alert`,
		`<b>mode</b>`,
	}
	for _, raw := range rawPayloads {
		if strings.Contains(page, raw) {
			t.Errorf("unescaped payload %q leaked into the page", raw)
		}
	}
	escaped := []string{
		`&lt;script&gt;alert(&#34;subject&#34;)&lt;/script&gt;`,
		`&lt;img src=x onerror=alert(&#34;summary&#34;)&gt;`,
		`#ZgotmplZ`,
		`Evil&#34; onmouseover=&#34;alert(&#34;from&#34;)`,
	}
	for _, marker := range escaped {
		if !strings.Contains(page, marker) {
			t.Errorf("escaped marker %q is absent", marker)
		}
	}
}

func TestRenderSettingsPage(t *testing.T) {
	cfg := config.Default()
	cfg.LLM.Providers[0].Model = "test-model"
	cfg.MaxEmails = 7
	cfg.CutoffDate = "2026-12-01"
	page := RenderSettingsWithProblem(cfg, `<script>alert("prompt")</script>`, `{"format": "<json>"}`, false, false, "", "", "1.2.1")
	markers := []string{
		"Настройки",
		`id="mail"`,
		`id="model-title">Модель</h2>`,
		`id="schedule"`,
		`id="prompt"`,
		`id="system"`,
		`id="model-selected" type="hidden" value="test-model"`,
		`id="model-trigger" type="button"`,
		`id="model-sheet" hidden`,
		`id="count" type="number" min="1" max="100" step="1" value="7"`,
		`id="min-interval" type="number"`,
		`id="daily-limit" type="number"`,
		`id="cutoff" type="date" value="2026-12-01"`,
		`id="today"`,
		`id="clear"`,
		`id="prompt-text"`,
		`id="contract"`,
		`id="save"`,
		`id="save-mail"`,
		`id="save-model"`,
		`id="save-limits"`,
		`id="mail-status"`,
		`id="model-status"`,
		`id="limits-status"`,
		`id="check-update"`,
		`id="release-link"`,
		`id="update-status"`,
		`id="app-version"`,
		`href="/help/mail-password"`,
		`data-run`,
		`id="run-start"`,
		`id="status"`,
		`id="model-list" role="listbox"`,
		`id="model-search" type="search" placeholder="Найти или вписать модель"`,
		`id="model-refresh" type="button">Обновить список</button>`,
		`id="model-close" type="button"`,
		"Выбор модели",
		"Система",
		"Автозапуск — только на Windows",
		"Контракт ответа — только чтение",
		"Точка отсчёта: всё раньше 2026-12-01",
		`data-section-link="mail"`,
		`aria-labelledby="model-title"`,
		`data-usage="tokens"`,
		`data-usage="token-percent"`,
		`data-quota-requests`,
		`id="notify-importance"`,
		`id="notify-form"`,
		`id="notify-status"`,
		`notifySelect.addEventListener('change', saveNotify)`,
		"/api/settings",
		"/api/prompt",
		"/api/refresh",
		"/api/models",
	}
	for _, marker := range markers {
		if !strings.Contains(page, marker) {
			t.Errorf("settings page is missing marker %q", marker)
		}
	}
	if strings.Contains(page, `<script>alert("prompt")</script>`) {
		t.Error("instructions are not escaped")
	}
	if !strings.Contains(page, `&lt;script&gt;alert(&#34;prompt&#34;)&lt;/script&gt;`) {
		t.Error("escaped instructions are absent")
	}
	if !strings.Contains(page, "&lt;json&gt;") || strings.Contains(page, "<json>") {
		t.Error("contract block is not escaped")
	}
}

func TestRenderSettingsNotifyLevel(t *testing.T) {
	cfg := config.Default()
	cfg.NotifyImportance = notify.LevelHigh
	page := renderSettings(cfg, "", "", false, false, "")
	if !strings.Contains(page, `<option value="high" selected>`) {
		t.Error("settings page does not preselect the stored notification level")
	}
	for _, other := range []string{`value="off" selected`, `value="medium" selected`, `value="low" selected`} {
		if strings.Contains(page, other) {
			t.Errorf("settings page selects %q as well", other)
		}
	}
}

func TestSettingsVersionShown(t *testing.T) {
	page := RenderSettingsWithProblem(config.Default(), "", "", false, false, "", "", "1.2.3")
	if !strings.Contains(page, `id="app-version" type="text" value="1.2.3"`) {
		t.Error("settings page does not show the build version")
	}
	if !strings.Contains(page, `<span class="brand-tail">v1.2.3</span>`) {
		t.Error("sidebar does not show the build version")
	}
}

func TestRenderSettingsDefaults(t *testing.T) {
	page := renderSettings(config.Config{}, "", "", false, false, "")
	if !strings.Contains(page, `value="openai-fast"`) {
		t.Error("empty config does not fall back to the default model")
	}
	if !strings.Contains(page, "Ограничения по дате нет.") {
		t.Error("empty cutoff status is missing")
	}
	if !strings.Contains(page, `id="model-selected" type="hidden" value="openai-fast"`) {
		t.Error("model input is not rendered")
	}
	if !strings.Contains(page, `id="model-current">openai-fast</span>`) {
		t.Error("model trigger does not show the current model")
	}
	if !strings.Contains(page, `value="imap.gmail.com"`) {
		t.Error("empty config does not fall back to the default IMAP host")
	}
	if !strings.Contains(page, `id="email" type="email" required placeholder="you@gmail.com" value=""`) {
		t.Error("empty email is not rendered as an empty required field")
	}
	if !strings.Contains(page, `value="https://text.pollinations.ai/v1"`) {
		t.Error("empty config does not fall back to the default API address")
	}
}

func TestRenderSettingsConnectionPanel(t *testing.T) {
	cfg := config.Default()
	cfg.Email = "user@example.com"
	cfg.IMAPHost = "imap.example.com"
	cfg.DaysBack = 14
	cfg.BodyChars = 2000
	cfg.LLM.Providers[0].BaseURL = "https://api.example.com/v1"
	cfg.LLM.Providers[0].Model = "test-model"
	cfg.LLM.Providers[0].Keyless = false
	cfg.LLM.Providers[0].MinIntervalSeconds = 0
	cfg.PasswordFile = `C:\private\gmail.password`
	cfg.LLM.Providers[0].APIKeyFile = `C:\private\api.key`
	cfg.LLM.Providers[0].APIKeyEnv = "MAILLENS_SECRET_ENV"
	page := renderSettings(cfg, "", "", true, false, "")
	markers := []string{
		`id="email" type="email" required`,
		`value="user@example.com"`,
		`id="imap-host" type="text" placeholder="imap.gmail.com" value="imap.example.com"`,
		`id="password" type="password" autocomplete="new-password" placeholder="оставьте пустым, чтобы не менять"`,
		`id="base-url" type="url"`,
		`value="https://api.example.com/v1"`,
		`id="api-key" type="password" autocomplete="new-password" placeholder="оставьте пустым, чтобы не менять"`,
		`id="password-state">задан</span>`,
		`id="api-key-state">не задан</span>`,
		`id="days-back" type="number" min="1" step="1" value="14"`,
		`id="body-chars" type="number" min="200" step="1" value="2000"`,
		`id="provider-select"`,
		`id="provider-add-open" type="button"`,
		`id="provider-test" type="button"`,
		`id="provider-name"`,
		`id="max-tokens" type="number" min="64" max="32000"`,
		`id="batch-size" type="number" min="1" max="20"`,
		`id="provider-interval" type="number" min="0" max="3600"`,
		`for="provider-interval"`,
		`id="provider-keyless" type="checkbox"`,
		`id="provider-preset"`,
		`id="new-private" type="checkbox"`,
	}
	for _, marker := range markers {
		if !strings.Contains(page, marker) {
			t.Errorf("settings page is missing marker %q", marker)
		}
	}
	if got := strings.Count(page, `type="password"`); got != 4 {
		t.Errorf("settings page has %d password inputs, want 4", got)
	}
	for _, secret := range []string{cfg.PasswordFile, cfg.LLM.Providers[0].APIKeyFile, cfg.LLM.Providers[0].APIKeyEnv, "gmail.password", "api.key"} {
		if strings.Contains(page, secret) {
			t.Errorf("settings page leaks secret reference %q", secret)
		}
	}
	for _, id := range []string{"password", "api-key"} {
		tag := tagWithID(t, page, id)
		if strings.Contains(tag, "value=") {
			t.Errorf("secret input %q carries a value attribute: %s", id, tag)
		}
	}
}

func TestRenderSettingsMaskedKey(t *testing.T) {
	cfg := config.Default()
	cfg.LLM.Providers[0] = llmprovider.Profile{
		ID: "work", Name: "Работа", BaseURL: "https://api.example.com/v1",
		Model: "m", MaxTokens: 4000,
	}
	cfg.LLM.Active = "work"
	page := renderSettings(cfg, "", "", true, true, "sk-1...ghij")
	if !strings.Contains(page, `id="api-key-masked">sk-1...ghij</code>`) {
		t.Fatal("settings page does not show the masked key")
	}
	if !strings.Contains(page, `id="api-key-state">задан</span>`) {
		t.Fatal("settings page does not mark the key as set")
	}
	if strings.Contains(page, "sk-1234567890") {
		t.Fatal("settings page contains a full key")
	}
	empty := renderSettings(cfg, "", "", true, true, "")
	if !strings.Contains(empty, `id="api-key-current" hidden`) {
		t.Fatal("empty mask must hide the current key line")
	}

	free := renderSettings(config.Default(), "", "", false, false, "")
	if !strings.Contains(free, `id="api-key-state">не требуется</span>`) {
		t.Fatal("a keyless profile must report that no key is required")
	}
	if !strings.Contains(free, `id="provider-warning"`) || !strings.Contains(free, "Публичный сервис") {
		t.Fatal("the free profile warning is missing")
	}
}

func TestRenderSettingsPrivacyWarning(t *testing.T) {
	cfg := config.Default()
	cfg.Accounts = []config.Account{{
		ID: "acc-test", Email: "user@example.com", IMAPHost: "imap.gmail.com", Enabled: true,
	}}
	cfg.ActiveAccount = "acc-test"
	page := renderSettings(cfg, "", "", false, false, "")
	if !strings.Contains(page, `id="privacy-warning"`) {
		t.Fatal("a public provider without private mode must show the privacy warning")
	}
	if strings.Contains(page, `id="privacy-warning" role="note" hidden`) {
		t.Fatal("the privacy warning is hidden while private mode is off")
	}
	if !strings.Contains(page, "Включить приватный режим") {
		t.Fatal("the privacy notice has no action")
	}

	// A second mailbox without private mode must be named in the notice, and
	// the action must disappear because the visible mailbox is already private.
	cfg.Accounts[0].PrivateMode = true
	cfg.Accounts = append(cfg.Accounts, config.Account{
		ID: "acc-two", Email: "second@example.com", IMAPHost: "imap.gmail.com", Enabled: true,
	})
	mixed := renderSettings(cfg, "", "", false, false, "")
	if !strings.Contains(mixed, "second@example.com") {
		t.Fatal("the privacy notice must name the mailbox without private mode")
	}
	if strings.Contains(mixed, ">user@example.com — приватный режим выключен") {
		t.Fatal("the privacy notice blames the active mailbox that is already private")
	}
	if !strings.Contains(mixed, `class="notice-actions" hidden`) {
		t.Fatal("the privacy action must be hidden when the active mailbox is private")
	}

	cfg.Accounts = cfg.Accounts[:1]
	private := renderSettings(cfg, "", "", false, false, "")
	if !strings.Contains(private, `id="privacy-warning" role="note" hidden`) {
		t.Fatal("the privacy warning must be hidden when every mailbox is private")
	}

	local := config.Default()
	local.LLM.Providers[0] = llmprovider.Profile{
		ID: "local", Name: "Local Ollama", BaseURL: "http://127.0.0.1:11434/v1",
		Model: "llama3.2:3b", Keyless: true,
	}
	local.LLM.Active = "local"
	local.Accounts = []config.Account{{
		ID: "acc-test", Email: "user@example.com", IMAPHost: "imap.gmail.com", Enabled: true,
	}}
	local.ActiveAccount = "acc-test"
	localPage := renderSettings(local, "", "", false, false, "")
	if !strings.Contains(localPage, `id="privacy-warning" role="note" hidden`) {
		t.Fatal("a loopback keyless provider must not show the privacy warning")
	}
	if strings.Contains(localPage, `id="new-private" type="checkbox" role="switch" checked`) {
		t.Fatal("a loopback keyless provider must not check private mode for a new mailbox")
	}
}

func TestRenderSettingsNewAccountPrivateDefault(t *testing.T) {
	cfg := config.Default()
	page := renderSettings(cfg, "", "", false, false, "")
	if !strings.Contains(page, `id="new-private" type="checkbox" role="switch" checked`) {
		t.Fatal("a free provider must check private mode for a new mailbox")
	}
	if !strings.Contains(page, `id="private-mode" type="checkbox" role="switch" checked`) {
		t.Fatal("the first mailbox form must start in private mode for a free provider")
	}
	if !strings.Contains(page, "Публичный провайдер: отправляются только тема, отправитель и дата") {
		t.Fatal("the private-mode hint about the free provider is missing")
	}

	cfg.LLM.Providers[0] = llmprovider.Profile{
		ID: "work", Name: "Работа", BaseURL: "https://api.example.com/v1", Model: "m",
	}
	cfg.LLM.Active = "work"
	paid := renderSettings(cfg, "", "", false, false, "")
	if !strings.Contains(paid, `id="new-private" type="checkbox" role="switch">`) {
		t.Fatal("a keyed provider must leave private mode off by default")
	}
}

func TestRenderSettingsModelPicker(t *testing.T) {
	cfg := config.Default()
	cfg.LLM.Providers[0].Model = "current-model"
	page := renderSettings(cfg, "", "", false, false, "")
	markers := []string{
		`id="model-selected" type="hidden" value="current-model"`,
		`id="model-trigger" type="button" aria-haspopup="dialog" aria-expanded="false" aria-controls="model-sheet"`,
		`id="model-current">current-model</span>`,
		`id="model-sheet" hidden`,
		`id="model-panel" role="dialog" aria-modal="true" aria-labelledby="model-sheet-title" aria-describedby="model-sheet-hint"`,
		`id="model-sheet-title">Выбор модели</h2>`,
		`id="model-sheet-hint"`,
		`id="model-search" type="search" placeholder="Найти или вписать модель"`,
		`id="model-count"`,
		`id="model-note" role="status"`,
		`id="model-list" role="listbox"`,
		`id="model-refresh" type="button">Обновить список</button>`,
		`id="model-close" type="button"`,
		`id="model-key" type="button" hidden`,
		`id="model-message" hidden`,
		"/api/models",
	}
	for _, marker := range markers {
		if !strings.Contains(page, marker) {
			t.Errorf("settings page is missing marker %q", marker)
		}
	}
	if strings.Contains(page, `list="model-options"`) || strings.Contains(page, `id="model" type="text"`) {
		t.Error("settings page still uses the datalist model input")
	}
	if strings.Contains(page, `id="rebuild"`) {
		t.Error("settings page still has the old bottom rebuild row")
	}
	if !strings.Contains(page, runJS) || strings.Index(page, runJS) > strings.Index(page, settingsScript) {
		t.Error("run controller is not prepended to the settings script")
	}
	if !strings.Contains(page, "MailLensRun.sync") {
		t.Error("settings save does not sync the run controller")
	}
	modelTag := tagWithID(t, page, "model-selected")
	if !strings.Contains(modelTag, `type="hidden"`) || !strings.Contains(modelTag, `value="current-model"`) {
		t.Errorf("model input no longer carries the current value: %s", modelTag)
	}
	if !strings.Contains(page, "prefers-reduced-motion") {
		t.Error("model sheet has no reduced-motion rule")
	}
}

func TestSettingsScriptReadsProviderInterval(t *testing.T) {
	if !strings.Contains(settingsScript, `min_interval_seconds: Number(field('provider-interval').value)`) {
		t.Fatal("the provider form must read the provider-interval field")
	}
	if !strings.Contains(settingsScript, `min_interval_minutes: Number(field('min-interval').value)`) {
		t.Fatal("the limits form must keep reading the min-interval field")
	}
	if strings.Contains(settingsScript, `min_interval_seconds: Number(field('min-interval').value)`) {
		t.Fatal("the provider form still reads the background interval")
	}
}

func TestSettingsScriptShowsProviderPause(t *testing.T) {
	if !strings.Contains(settingsScript, "quota.blocked") {
		t.Fatal("the settings script does not read the provider pause")
	}
	if !strings.Contains(settingsScript, "Поставщик временно ограничил запросы") {
		t.Fatal("the settings script has no honest provider-pause text")
	}
	if strings.Contains(settingsScript, "Письма разбирает локальный классификатор до следующего дня") &&
		!strings.Contains(settingsScript, "quota.exhausted") {
		t.Fatal("the daily-limit text must stay tied to the exhausted state")
	}
}

func TestRenderSettingsEscapesEmail(t *testing.T) {
	cfg := config.Default()
	cfg.Email = `"><script>alert("email")</script>`
	page := renderSettings(cfg, "", "", false, false, "")
	if strings.Contains(page, `<script>alert("email")</script>`) {
		t.Error("email is not escaped")
	}
	if !strings.Contains(page, `&lt;script&gt;alert(&#34;email&#34;)&lt;/script&gt;`) {
		t.Error("escaped email is absent")
	}
}

func TestRenderCheck(t *testing.T) {
	page := RenderCheck()
	markers := []string{
		"Проверка",
		`id="run"`,
		`id="run-llm"`,
		`id="summary"`,
		`id="checks"`,
		`id="show-errors"`,
		`id="verdict-line"`,
		`data-usage="last-run-model"`,
		`/api/selfcheck`,
		`method: 'POST'`,
		"Проверить всё",
		"Показать ошибки",
		"Ошибка",
	}
	for _, marker := range markers {
		if !strings.Contains(page, marker) {
			t.Errorf("check page is missing marker %q", marker)
		}
	}
	if strings.Contains(page, "<table") {
		t.Error("check page still renders the old results table")
	}
	if strings.Contains(page, "Сохранить отчёт") {
		t.Error("check page still offers the removed report save")
	}
}

func TestFaviconSVG(t *testing.T) {
	svg := FaviconSVG()
	if len(svg) == 0 {
		t.Fatal("favicon is empty")
	}
	text := string(svg)
	if !strings.HasPrefix(text, "<svg") {
		t.Errorf("favicon does not start with <svg: %q", text[:20])
	}
	if !strings.Contains(text, `viewBox="0 0 64 64"`) || !strings.Contains(text, "#c6a15b") {
		t.Error("favicon does not look like the MailLens mark")
	}
	svg[0] = 'X'
	if FaviconSVG()[0] == 'X' {
		t.Error("FaviconSVG does not return a copy")
	}
}

func TestFormatHelpers(t *testing.T) {
	now := time.Date(2026, 12, 5, 18, 0, 0, 0, time.Local)
	today := time.Date(2026, 12, 5, 14, 32, 0, 0, time.Local)
	if got := shortDateAt(today.Format(time.RFC3339), now); got != "сегодня 14:32" {
		t.Errorf("shortDateAt(today) = %q", got)
	}
	if got := shortDateAt(today.AddDate(0, 0, -1).Format(time.RFC3339), now); got != "вчера 14:32" {
		t.Errorf("shortDateAt(yesterday) = %q", got)
	}
	earlier := time.Date(2026, 11, 4, 9, 10, 0, 0, time.Local)
	if got := shortDateAt(earlier.Format(time.RFC3339), now); got != "4 ноя" {
		t.Errorf("shortDateAt(earlier this year) = %q", got)
	}
	old := time.Date(2025, 12, 4, 9, 10, 0, 0, time.Local)
	if got := shortDateAt(old.Format(time.RFC3339), now); got != "04.12.2025" {
		t.Errorf("shortDateAt(old) = %q", got)
	}
	if got := shortDateAt("not a date at all, really", now); got != "not a date at al" {
		t.Errorf("shortDateAt(invalid) = %q", got)
	}
	if got := shortDateAt("", now); got != "" {
		t.Errorf("shortDateAt(empty) = %q", got)
	}
	wantFull := today.Format("2 ") + monthsFull[today.Month()-1] + today.Format(" 2006, 15:04")
	if got := fullDateTimeAt(today.Format(time.RFC3339), time.Local); got != wantFull {
		t.Errorf("fullDateTimeAt(today, time.Local) = %q, want %q", got, wantFull)
	}
	if got := fullDateTimeAt("garbage value of some length", time.Local); got != "garbage value of" {
		t.Errorf("fullDateTimeAt(invalid, time.Local) = %q", got)
	}
	if got := fullDateTimeAt("", time.Local); got != "" {
		t.Errorf("fullDateTimeAt(empty, time.Local) = %q", got)
	}
	if got := isoDateAt("Thu, 04 Dec 2026 09:10:00 +0300 (MSK)", time.Local); got == "" {
		t.Error("isoDate did not parse an RFC 5322 date with a zone comment")
	}
	if got := isoDateAt("nonsense", time.Local); got != "" {
		t.Errorf("isoDateAt(invalid, time.Local) = %q", got)
	}
}

func TestTimeLabelAndDomain(t *testing.T) {
	zone := time.FixedZone("UTC+5", 5*3600)
	now := time.Date(2026, 12, 5, 18, 0, 0, 0, zone)
	presenter := NewPresenter(zone, now)
	if got := timeLabelAt("2026-12-05T14:32:00+05:00", presenter); got != "14:32" {
		t.Errorf("timeLabelAt(today) = %q", got)
	}
	if got := timeLabelAt("2026-11-04T09:10:00+05:00", presenter); got != "4 ноя" {
		t.Errorf("timeLabelAt(earlier) = %q", got)
	}
	if got := timeLabelAt("2025-12-04T09:10:00+05:00", presenter); got != "04.12.2025" {
		t.Errorf("timeLabelAt(old) = %q", got)
	}
	if got := domainOf("ivan@example.com"); got != "example.com" {
		t.Errorf("domainOf = %q", got)
	}
	if got := domainOf("ivan"); got != "" {
		t.Errorf("domainOf(bare) = %q", got)
	}
	if got := initialsOf("Ivan@example.com"); got != "iv" {
		t.Errorf("initialsOf = %q", got)
	}
	if got := longDateLabel(now); got != "Суббота, 5 декабря" {
		t.Errorf("longDateLabel = %q", got)
	}
	if got := readingMinutes(nil); got != 0 {
		t.Errorf("readingMinutes(nil) = %d", got)
	}
	if got := readingMinutes([]cardView{{Summary: "Коротко"}}); got != 1 {
		t.Errorf("short summary = %d, want 1", got)
	}
	long := strings.Repeat("я", 2400)
	if got := readingMinutes([]cardView{{Summary: long}}); got != 2 {
		t.Errorf("long summary = %d, want 2", got)
	}
}

func TestParseFrom(t *testing.T) {
	cases := []struct {
		raw   string
		name  string
		email string
	}{
		{`"Иван Петров" <ivan@example.com>`, "Иван Петров", "ivan@example.com"},
		{`<ivan@example.com>`, "ivan", "ivan@example.com"},
		{`ivan@example.com`, "ivan@example.com", ""},
		{`  Просто имя  `, "Просто имя", ""},
		{``, "", ""},
	}
	for _, test := range cases {
		got := parseFrom(test.raw)
		if got.Name != test.name || got.Email != test.email {
			t.Errorf("parseFrom(%q) = %+v, want name %q email %q", test.raw, got, test.name, test.email)
		}
	}
}

func TestPluralRU(t *testing.T) {
	cases := map[int]string{
		0:   "писем",
		1:   "письмо",
		2:   "письма",
		4:   "письма",
		5:   "писем",
		11:  "писем",
		12:  "писем",
		21:  "письмо",
		22:  "письма",
		25:  "писем",
		111: "писем",
	}
	for count, want := range cases {
		if got := domain.PluralRU(count, "письмо", "письма", "писем"); got != want {
			t.Errorf("domain.PluralRU(%d) = %q, want %q", count, got, want)
		}
	}
	if got := domain.PluralRU(-1, "письмо", "письма", "писем"); got != "письмо" {
		t.Errorf("domain.PluralRU(-1) = %q", got)
	}
}

func TestGmailLink(t *testing.T) {
	if got := gmailLink("<one@example.com>", "ignored", ""); got != "https://mail.google.com/mail/u/0/#search/rfc822msgid%3A%3Cone%40example.com%3E" {
		t.Errorf("gmailLink with Message-ID = %q", got)
	}
	if got := gmailLink("", "два слова", ""); !strings.Contains(got, "%D0%B4%D0%B2%D0%B0%20%D1%81%D0%BB%D0%BE%D0%B2%D0%B0") {
		t.Errorf("gmailLink with subject = %q", got)
	}
	if got := gmailLink("", "два слова", "Sender <sender@example.com>"); !strings.Contains(got, "from%3A%28example.com%29") {
		t.Errorf("gmailLink must use the sender domain = %q", got)
	}
}

func TestSplitMode(t *testing.T) {
	label, cutoff := splitMode("модель X · неактуально до 2026-12-01")
	if label != "модель X" || cutoff != "2026-12-01" {
		t.Errorf("splitMode = %q, %q", label, cutoff)
	}
	label, cutoff = splitMode("локальный режим, без модели")
	if label != "локальный режим, без модели" || cutoff != "" {
		t.Errorf("splitMode without cutoff = %q, %q", label, cutoff)
	}
}

func TestLevelHelpers(t *testing.T) {
	if got := levelOf(domain.ImportanceHigh); got != levelHigh {
		t.Errorf("levelOf(high) = %q", got)
	}
	if got := levelOf(domain.ImportanceMedium); got != levelMedium {
		t.Errorf("levelOf(medium) = %q", got)
	}
	if got := levelOf(domain.ImportanceLow); got != levelLow {
		t.Errorf("levelOf(low) = %q", got)
	}
	if got := levelOf("unknown"); got != levelLow {
		t.Errorf("levelOf(unknown) = %q", got)
	}
	if got := levelLabel(levelHigh); got != "высокая" {
		t.Errorf("levelLabel(high) = %q", got)
	}
	if got := levelLabel(levelMedium); got != "средняя" {
		t.Errorf("levelLabel(medium) = %q", got)
	}
	if got := levelLabel("other"); got != "низкая" {
		t.Errorf("levelLabel(other) = %q", got)
	}
	if got := badgeText(""); got != "низкая" {
		t.Errorf("badgeText(empty) = %q", got)
	}
	if got := badgeText(domain.ImportanceHigh); got != "высокая" {
		t.Errorf("badgeText(high) = %q", got)
	}
}

func TestMobilePageContract(t *testing.T) {
	page := renderDigest(domain.Digest{}, nil)
	if !strings.Contains(page, "viewport-fit=cover") {
		t.Fatal("viewport does not cover the safe area")
	}
	if !strings.Contains(page, `name="theme-color"`) {
		t.Fatal("theme-color is missing")
	}
	for _, want := range []string{
		"safe-area-inset-bottom",
		"@media (max-width: 900px)",
		"min-height: 40px",
		"font-size: 16px",
		"grid-template-columns: repeat(2, minmax(0, 1fr))",
	} {
		if !strings.Contains(digestCSS, want) {
			t.Errorf("mobile CSS misses %q", want)
		}
	}
	if !strings.Contains(digestJS, "visibilitychange") {
		t.Fatal("digest script does not react to visibility changes")
	}
	if check := RenderCheck(); !strings.Contains(check, `id="checks"`) {
		t.Fatal("check page has no rows container")
	}
	if strings.Contains(digestCSS, "color-mix(") || strings.Contains(digestCSS, "backdrop-filter") {
		t.Fatal("CSS depends on color-mix or backdrop-filter without a fallback")
	}
}

// TestPagesHaveUniqueIDs protects getElementById lookups: an anchor and an
// input can no longer share an id.
func TestPagesHaveUniqueIDs(t *testing.T) {
	presenter := NewPresenter(time.UTC, time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC))
	pages := map[string]string{
		"digest":   RenderDigestAt(sampleDigest(), nil, presenter),
		"settings": renderSettings(config.Default(), "", "", false, false, ""),
		"check":    RenderCheck(),
		"help":     RenderHelpPassword(),
	}
	idPattern := regexp.MustCompile(`\bid="([^"]+)"`)
	for name, page := range pages {
		seen := make(map[string]bool)
		for _, match := range idPattern.FindAllStringSubmatch(page, -1) {
			if seen[match[1]] {
				t.Errorf("%s page repeats id %q", name, match[1])
			}
			seen[match[1]] = true
		}
	}
}

// tagWithID returns the opening tag that carries the given id.
func tagWithID(t *testing.T, page, id string) string {
	t.Helper()
	pattern := regexp.MustCompile(`<[^>]*\bid="` + regexp.QuoteMeta(id) + `"[^>]*>`)
	match := pattern.FindString(page)
	if match == "" {
		t.Fatalf("page has no element with id %q", id)
	}
	return match
}
