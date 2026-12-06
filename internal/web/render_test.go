package web

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/llmprovider"
)

// sampleDigest builds a digest with two cards and one history row.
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
	page := RenderDigest(sampleDigest(), nil)
	markers := []string{
		"<!doctype html>",
		`<html lang="ru">`,
		"Дайджест почты",
		`class="topbar"`,
		`id="noteBanner"`,
		"Показан прошлый дайджест.",
		`id="progressBanner"`,
		`id="toolbar"`,
		`id="filters"`,
		`id="sortSelect"`,
		`class="card high" data-uid="uid-1"`,
		`class="card medium" data-uid="uid-2"`,
		"Собеседование завтра",
		"Иван Петров",
		`Открыть в Gmail`,
		`Прочитано`,
		`class="card-date"`,
		`сегодня 09:30`,
		`id="stateEmpty"`,
		`id="stateError"`,
		`id="historySection"`,
		`class="h-item"`,
		`class="h-row low"`,
		"Старое письмо",
		"прочитано",
		`id="toast"`,
		`id="countChip"`,
		`id="pendingChip"`,
		`ещё <span id="pendingCount">3</span> письма`,
		`id="readAllWrap"`,
		`id="readAll"`,
		`Прочитать все`,
		`В Gmail письма останутся непрочитанными.`,
		`data-run`,
		`id="run-start"`,
		"точка отсчёта: 2026-12-01",
		"модель test-model",
		`rel="icon" href="data:image/svg`,
	}
	for _, marker := range markers {
		if !strings.Contains(page, marker) {
			t.Errorf("digest page is missing marker %q", marker)
		}
	}
	if !strings.Contains(page, `id="progressBanner" role="status" hidden`) {
		t.Error("completed digest does not hide the progress banner")
	}
	if !strings.Contains(page, `id="stateEmpty" hidden`) {
		t.Error("digest with cards still shows the empty state")
	}
	if !strings.Contains(page, "2 письма") {
		t.Error("digest page does not contain the Russian plural count")
	}
}

func TestRenderDigestEmbedsAssets(t *testing.T) {
	page := RenderDigest(sampleDigest(), nil)
	if !strings.Contains(digestCSS, ".card {") || !strings.Contains(digestCSS, "--accent") {
		t.Fatal("embedded CSS does not look like digest.css")
	}
	if !strings.Contains(digestJS, "maillens.view") || !strings.Contains(digestJS, "/api/mark") {
		t.Fatal("embedded JS does not look like digest.js")
	}
	if !strings.Contains(runJS, "MailLensRun") || !strings.Contains(runJS, "/api/refresh") {
		t.Fatal("embedded JS does not look like run.js")
	}
	if !strings.Contains(page, digestCSS) {
		t.Error("digest page does not inline the stylesheet")
	}
	if !strings.Contains(page, runJS) || !strings.Contains(page, digestJS) {
		t.Error("digest page does not inline both scripts")
	}
	if strings.Index(page, runJS) > strings.Index(page, digestJS) {
		t.Error("run controller is not prepended to the digest script")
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
	page := RenderDigest(digest, []domain.HistoryEntry{})
	if !strings.Contains(page, "Новых писем нет") {
		t.Error("empty digest page does not say that there is no mail")
	}
	state := tagWithID(t, page, "stateEmpty")
	if strings.Contains(state, "hidden") {
		t.Errorf("empty state is hidden: %s", state)
	}
	for _, id := range []string{"toolbar", "list"} {
		if tag := tagWithID(t, page, id); !strings.Contains(tag, "hidden") {
			t.Errorf("%s is visible without items: %s", id, tag)
		}
	}
	if tag := tagWithID(t, page, "historySection"); !strings.Contains(tag, "hidden") {
		t.Errorf("empty history section is visible: %s", tag)
	}
	if !strings.Contains(page, "Пока ничего не обработано.") {
		t.Error("empty history placeholder is missing")
	}
}

func TestRenderDigestFirstRun(t *testing.T) {
	page := RenderDigest(domain.Digest{}, nil)
	if !strings.Contains(page, "Пока не собран") {
		t.Error("first run does not say that no digest was built")
	}
	if !strings.Contains(page, ">Собрать дайджест</button>") {
		t.Error("first run does not offer the first rebuild button")
	}
	if strings.Contains(page, ">Пересобрать дайджест</button>") {
		t.Error("first run offers a rebuild button before the first digest")
	}
	state := tagWithID(t, page, "stateEmpty")
	if strings.Contains(state, "hidden") {
		t.Errorf("first-run empty state is hidden: %s", state)
	}
	if !strings.Contains(page, `data-run`) || !strings.Contains(page, ">Собрать дайджест</button>") {
		t.Error("first-run empty state has no run component")
	}
	if !strings.Contains(page, `href="/settings">Настройки</a>`) {
		t.Error("first-run empty state has no settings link")
	}
	if tag := tagWithID(t, page, "progressBanner"); !strings.Contains(tag, "hidden") {
		t.Errorf("empty digest.json looks like a running digest: %s", tag)
	}
}

func TestRenderDigestEmptyRunDoesNotShowProgressBanner(t *testing.T) {
	digest := domain.Digest{
		Generated: time.Now().Format(time.RFC3339),
		Complete:  false,
		Scanned:   1,
		Target:    10,
	}
	page := RenderDigest(digest, []domain.HistoryEntry{})
	if tag := tagWithID(t, page, "progressBanner"); !strings.Contains(tag, "hidden") {
		t.Errorf("empty digest shows the top progress banner: %s", tag)
	}
	state := tagWithID(t, page, "stateEmpty")
	if strings.Contains(state, "hidden") {
		t.Errorf("empty digest hides the run card: %s", state)
	}
	if !strings.Contains(page, "data-run-progress") || !strings.Contains(page, `role="progressbar"`) {
		t.Error("run card has no progress bar")
	}
	if !strings.Contains(page, ">Пересобрать дайджест</button>") {
		t.Error("empty digest with a previous digest does not offer a rebuild button")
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
	page := RenderDigest(digest, []domain.HistoryEntry{{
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

func TestRenderDigestShowsProgress(t *testing.T) {
	digest := sampleDigest()
	digest.Complete = false
	digest.Scanned = 3
	digest.Target = 10
	digest.Note = ""
	page := RenderDigest(digest, nil)
	banner := tagWithID(t, page, "progressBanner")
	if strings.Contains(banner, "hidden") {
		t.Errorf("running digest hides the progress banner: %s", banner)
	}
	if !strings.Contains(page, "Обработано 3 из 10 писем") {
		t.Error("progress text is missing")
	}
	if !strings.Contains(page, `style="width:30%"`) {
		t.Error("progress bar width is not 30%")
	}
	note := tagWithID(t, page, "noteBanner")
	if !strings.Contains(note, "hidden") {
		t.Errorf("empty note banner is visible: %s", note)
	}
}

func TestRenderDigestUsesDigestHistoryWhenNil(t *testing.T) {
	digest := sampleDigest()
	page := RenderDigest(digest, nil)
	if !strings.Contains(page, "Старое письмо") {
		t.Error("nil history does not fall back to digest.History")
	}
}

func TestRenderSettings(t *testing.T) {
	cfg := config.Default()
	cfg.LLM.Providers[0].Model = "test-model"
	cfg.MaxEmails = 7
	cfg.CutoffDate = "2026-12-01"
	page := RenderSettingsVersion(cfg, `<script>alert("prompt")</script>`, `{"format": "<json>"}`, false, false, "", "1.2.1")
	markers := []string{
		"Настройки",
		"Почта",
		"Модель",
		"Расписание и лимиты",
		`id="model" type="hidden" value="test-model"`,
		`id="model-trigger" type="button"`,
		`id="model-sheet" hidden`,
		`id="count" type="number" min="1" max="100" step="1" value="7"`,
		`id="min-interval" type="number" min="0" max="10080" step="1" value="240"`,
		`id="daily-limit" type="number" min="1" step="1" value="120"`,
		`id="cutoff" type="date" value="2026-12-01"`,
		`id="today"`,
		`id="clear"`,
		`id="prompt"`,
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
		"Автозапуск - только на Windows.",
		"Формат ответа - только чтение",
		"Точка отсчёта: всё раньше 2026-12-01",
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

func TestRenderSettingsVersion(t *testing.T) {
	page := RenderSettingsVersion(config.Default(), "", "", false, false, "", "1.2.3")
	if !strings.Contains(page, "<dt>Версия</dt>") || !strings.Contains(page, `<dd id="app-version">1.2.3</dd>`) {
		t.Error("settings page does not show the build version")
	}
}

func TestRenderSettingsDefaults(t *testing.T) {
	page := RenderSettings(config.Config{}, "", "", false, false, "")
	if !strings.Contains(page, `value="openai-fast"`) {
		t.Error("empty config does not fall back to the default model")
	}
	if !strings.Contains(page, `value="10"`) {
		t.Error("empty config does not fall back to the default limit")
	}
	if !strings.Contains(page, "Ограничения по дате нет.") {
		t.Error("empty cutoff status is missing")
	}
	if !strings.Contains(page, `id="model" type="hidden" value="openai-fast"`) {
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
	page := RenderSettings(cfg, "", "", true, false, "")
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
	page := RenderSettings(cfg, "", "", true, true, "sk-1...ghij")
	if !strings.Contains(page, `id="api-key-masked">sk-1...ghij</code>`) {
		t.Fatal("settings page does not show the masked key")
	}
	if !strings.Contains(page, `id="api-key-state">задан</span>`) {
		t.Fatal("settings page does not mark the key as set")
	}
	if strings.Contains(page, "sk-1234567890") {
		t.Fatal("settings page contains a full key")
	}
	empty := RenderSettings(cfg, "", "", true, true, "")
	if !strings.Contains(empty, `id="api-key-current" hidden`) {
		t.Fatal("empty mask must hide the current key line")
	}

	free := RenderSettings(config.Default(), "", "", false, false, "")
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
	page := RenderSettings(cfg, "", "", false, false, "")
	if !strings.Contains(page, `id="privacy-warning"`) {
		t.Fatal("a public provider without private mode must show the privacy warning")
	}
	if strings.Contains(page, `id="privacy-warning" hidden`) {
		t.Fatal("the privacy warning is hidden while private mode is off")
	}

	cfg.Accounts[0].PrivateMode = true
	private := RenderSettings(cfg, "", "", false, false, "")
	if !strings.Contains(private, `id="privacy-warning" hidden`) {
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
	localPage := RenderSettings(local, "", "", false, false, "")
	if !strings.Contains(localPage, `id="privacy-warning" hidden`) {
		t.Fatal("a loopback keyless provider must not show the privacy warning")
	}
	if strings.Contains(localPage, `id="new-private" type="checkbox" checked`) {
		t.Fatal("a loopback keyless provider must not check private mode for a new mailbox")
	}
}

func TestRenderSettingsNewAccountPrivateDefault(t *testing.T) {
	cfg := config.Default()
	page := RenderSettings(cfg, "", "", false, false, "")
	if !strings.Contains(page, `id="new-private" type="checkbox" checked`) {
		t.Fatal("a free provider must check private mode for a new mailbox")
	}
	if !strings.Contains(page, `id="private-mode" type="checkbox" checked`) {
		t.Fatal("the first mailbox form must start in private mode for a free provider")
	}
	if !strings.Contains(page, "Бесплатный провайдер: отправляются только тема и отправитель") {
		t.Fatal("the private-mode hint about the free provider is missing")
	}

	cfg.LLM.Providers[0] = llmprovider.Profile{
		ID: "work", Name: "Работа", BaseURL: "https://api.example.com/v1", Model: "m",
	}
	cfg.LLM.Active = "work"
	paid := RenderSettings(cfg, "", "", false, false, "")
	if !strings.Contains(paid, `id="new-private" type="checkbox">`) {
		t.Fatal("a keyed provider must leave private mode off by default")
	}
}

func TestRenderSettingsModelPicker(t *testing.T) {
	cfg := config.Default()
	cfg.LLM.Providers[0].Model = "current-model"
	page := RenderSettings(cfg, "", "", false, false, "")
	markers := []string{
		`id="model" type="hidden" value="current-model"`,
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
	if strings.Contains(page, "datalist") || strings.Contains(page, `id="model" type="text"`) {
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
	modelTag := tagWithID(t, page, "model")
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
	page := RenderSettings(cfg, "", "", false, false, "")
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
		`<tbody id="results">`,
		`/api/selfcheck`,
		`method: 'POST'`,
		"Проверить модель",
		"ОШИБКА",
	}
	for _, marker := range markers {
		if !strings.Contains(page, marker) {
			t.Errorf("check page is missing marker %q", marker)
		}
	}
	if !strings.Contains(page, "<table") {
		t.Error("check page has no results table")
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
	if !strings.Contains(text, `viewBox="0 0 64 64"`) || !strings.Contains(text, "#2563eb") {
		t.Error("favicon does not look like the MailLens icon")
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
	if got := fullDateTime(today.Format(time.RFC3339)); got != wantFull {
		t.Errorf("fullDateTime(today) = %q, want %q", got, wantFull)
	}
	if got := fullDateTime("garbage value of some length"); got != "garbage value of" {
		t.Errorf("fullDateTime(invalid) = %q", got)
	}
	if got := fullDateTime(""); got != "" {
		t.Errorf("fullDateTime(empty) = %q", got)
	}
	if got := isoDate("Thu, 04 Dec 2026 09:10:00 +0300 (MSK)"); got == "" {
		t.Error("isoDate did not parse an RFC 5322 date with a zone comment")
	}
	if got := isoDate("nonsense"); got != "" {
		t.Errorf("isoDate(invalid) = %q", got)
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
		if got := pluralRU(count, "письмо", "письма", "писем"); got != want {
			t.Errorf("pluralRU(%d) = %q, want %q", count, got, want)
		}
	}
	if got := pluralRU(-1, "письмо", "письма", "писем"); got != "письмо" {
		t.Errorf("pluralRU(-1) = %q", got)
	}
}

func TestGmailLink(t *testing.T) {
	if got := gmailLink("<one@example.com>", "ignored"); got != "https://mail.google.com/mail/u/0/#search/rfc822msgid%3A%3Cone%40example.com%3E" {
		t.Errorf("gmailLink with Message-ID = %q", got)
	}
	if got := gmailLink("", "два слова"); !strings.HasSuffix(got, "%D0%B4%D0%B2%D0%B0%20%D1%81%D0%BB%D0%BE%D0%B2%D0%B0") {
		t.Errorf("gmailLink with subject = %q", got)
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
	page := RenderDigest(domain.Digest{}, nil)
	if !strings.Contains(page, "viewport-fit=cover") {
		t.Fatal("viewport does not cover the safe area")
	}
	if !strings.Contains(page, `name="theme-color"`) {
		t.Fatal("theme-color is missing")
	}
	for _, want := range []string{
		"safe-area-inset-bottom",
		"@media (hover: hover) and (pointer: fine)",
		"min-height: 44px",
		"font-size: 16px",
	} {
		if !strings.Contains(digestCSS, want) {
			t.Errorf("mobile CSS misses %q", want)
		}
	}
	if !strings.Contains(digestJS, "visibilitychange") {
		t.Fatal("digest script does not react to visibility changes")
	}
	if check := RenderCheck(); !strings.Contains(check, `class="check-scroll"`) {
		t.Fatal("check table has no horizontal scroll container")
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
