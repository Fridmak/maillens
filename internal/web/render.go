package web

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"
	"time"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/llmprovider"
	"github.com/Fridmak/maillens/internal/uimark"
)

// RenderDigest returns the self-contained digest page in the platform zone.
//
// Deprecated: callers that know the user's zone must use RenderDigestAt.
func RenderDigest(d domain.Digest, history []domain.HistoryEntry) string {
	return RenderDigestAt(d, history, NewPresenter(time.Local, time.Now()))
}

// RenderDigestAt returns the self-contained digest page for one presenter.
//
// The output includes the embedded stylesheet and script, so it can be written
// to output/digest.html and opened without the server. Items are rendered in
// the given order; filtering and sorting happen in the browser.
//
// A nil history falls back to d.History, which lets a caller pass the full
// journal from state.json without copying it into the digest first.
func RenderDigestAt(d domain.Digest, history []domain.HistoryEntry, p Presenter) string {
	if history == nil {
		history = d.History
	}
	mode, cutoff := splitMode(d.Mode)
	if cutoff == "" {
		cutoff = strings.TrimSpace(d.Cutoff)
	}
	cards := make([]cardView, 0, len(d.Items))
	high, medium := 0, 0
	for _, item := range d.Items {
		card := newCardViewAt(item, p)
		switch card.Level {
		case levelHigh:
			high++
		case levelMedium:
			medium++
		}
		cards = append(cards, card)
	}
	rows := make([]historyView, 0, len(history))
	for _, entry := range history {
		rows = append(rows, newHistoryViewAt(entry, p))
	}
	target := d.Target
	if target <= 0 {
		target = len(cards)
	}
	scanned := d.Scanned
	if scanned < 0 {
		scanned = 0
	}
	percent := 0
	if target > 0 {
		percent = scanned * 100 / target
		if percent > 100 {
			percent = 100
		}
	}
	hasGenerated := strings.TrimSpace(d.Generated) != ""
	note := strings.TrimSpace(d.Note)
	if !hasGenerated {
		// Without a generation timestamp there is no previous digest, so a
		// stale note about showing it must not reach the page.
		note = ""
	}
	emptyNote := note
	if !hasGenerated {
		emptyNote = "Соберём письма за последние дни и покажем, что стоит прочитать."
	} else if emptyNote == "" {
		emptyNote = "Новых писем нет."
	}
	runHint := emptyNote
	if hasGenerated && !d.Complete {
		runHint = "Последний сбор не завершён. Проверь состояние."
	} else if hasGenerated && d.Pending > 0 {
		runHint = fmt.Sprintf("Ещё %d %s %s следующего запуска.",
			d.Pending,
			pluralRU(d.Pending, "письмо", "письма", "писем"),
			pluralRU(d.Pending, "ждёт", "ждут", "ждут"))
	}
	runTitle := "Дайджест"
	if !hasGenerated {
		runTitle = "Дайджест пока пуст"
	}
	page := digestPage{
		pageHead:     newHead(uimark.Title("Дайджест почты"), digestNav(), bannerNoteCSS+accountSwitchCSS),
		AccountID:    p.AccountID,
		Generated:    formatGeneratedAt(d.Generated, p.Location),
		HasGenerated: hasGenerated,
		Mode:         strings.TrimSpace(mode),
		CountText:    fmt.Sprintf("%d %s", len(cards), pluralRU(len(cards), "письмо", "письма", "писем")),
		Cutoff:       cutoff,
		Note:         note,
		HasNote:      note != "",
		ShowProgress: !d.Complete && hasGenerated && len(cards) > 0,
		Scanned:      scanned,
		Target:       target,
		Pending:      d.Pending,
		PendingText:  pluralRU(d.Pending, "письмо", "письма", "писем"),
		Percent:      percent,
		CountAll:     len(cards),
		CountHigh:    high,
		CountMed:     medium,
		CountLow:     len(cards) - high - medium,
		HasItems:     len(cards) > 0,
		Items:        cards,
		RunFirst:     !hasGenerated,
		RunHint:      runHint,
		RunTitle:     runTitle,
		History:      rows,
		HasHistory:   len(rows) > 0,
		JS:           template.JS(runJS + "\n" + digestJS), // #nosec G203 -- trusted embedded scripts
	}
	return executePage("digest", page)
}

// RenderSettings returns the settings page.
//
// Zero config values fall back to the config defaults, so the connection form
// stays usable on first launch when the mailbox is not filled in yet.
// passwordSet and apiKeySet drive the "задан" and "не задан" labels, and
// apiKeyMasked is the display-safe form of the key. The page never receives a
// full secret value. Empty instructions still render an empty textarea; the
// caller decides whether that is an error. The contract block is read-only and
// always comes from the prompt package, never from the textarea.
func RenderSettings(cfg config.Config, instructions, contract string, passwordSet, apiKeySet bool, apiKeyMasked string) string {
	return RenderSettingsVersion(cfg, instructions, contract, passwordSet, apiKeySet, apiKeyMasked, "")
}

// RenderSettingsVersion is RenderSettings with the build version shown in the
// System panel, so an installed APK can be identified without /health.
func RenderSettingsVersion(cfg config.Config, instructions, contract string, passwordSet, apiKeySet bool, apiKeyMasked, version string) string {
	return RenderSettingsWithProblem(cfg, instructions, contract, passwordSet, apiKeySet, apiKeyMasked, "", version)
}

// RenderSettingsWithProblem is RenderSettingsVersion plus a decrypt warning.
//
// secretProblem is shown as a status line above the forms; an empty value
// hides it. The caller must pass a user-facing sentence without a secret value
// or a path.
func RenderSettingsWithProblem(cfg config.Config, instructions, contract string, passwordSet, apiKeySet bool, apiKeyMasked, secretProblem, version string) string {
	defaults := config.Default()
	normalized := cfg.Normalized()
	account, hasAccount := normalized.Active()
	imapHost := strings.TrimSpace(account.IMAPHost)
	if imapHost == "" {
		imapHost = config.DefaultIMAPHost
	}
	email := strings.TrimSpace(account.Email)
	providers := normalized.LLM.Providers
	provider, providerErr := llmprovider.Resolve(normalized.LLM.Active, providers)
	baseURL, model, providerName := "", "", ""
	maxTokens, batchSize, minIntervalSeconds := 0, 0, 0
	keyless, providerPublic := false, false
	providerNote := ""
	if providerErr == nil {
		baseURL = provider.BaseURL
		model = provider.Model
		providerName = provider.Name
		maxTokens = provider.MaxTokens
		batchSize = provider.BatchSize
		minIntervalSeconds = int(provider.MinInterval.Seconds())
		keyless = provider.Keyless
		providerPublic = provider.Public
	} else if len(providers) > 0 {
		// An invalid profile must still leave the page usable so the user can
		// fix it; validation errors appear when the form is saved.
		for _, profile := range providers {
			if profile.ID == normalized.LLM.Active || len(providers) == 1 {
				baseURL = profile.BaseURL
				model = profile.Model
				providerName = profile.Name
				maxTokens = profile.MaxTokens
				batchSize = profile.BatchSize
				minIntervalSeconds = profile.MinIntervalSeconds
				keyless = profile.Keyless
				break
			}
		}
	}
	if providerPublic {
		if preset, ok := llmprovider.MatchPreset(llmprovider.Profile{BaseURL: baseURL}); ok {
			providerNote = preset.Note
		} else {
			providerNote = "Промпт уходит на сторонний сервер без ключа. Включите приватный режим, чтобы отправлять только тему и отправителя."
		}
	}
	providerOptions := make([]settingsProviderOption, 0, len(providers))
	for _, profile := range providers {
		public, note := false, ""
		models := ""
		if resolved, resolveErr := llmprovider.Resolve(profile.ID, providers); resolveErr == nil {
			public = resolved.Public
		}
		if preset, ok := llmprovider.MatchPreset(profile); ok {
			note = preset.Note
			models = strings.Join(preset.Models, ", ")
		}
		if public && note == "" {
			note = "Промпт уходит на сторонний сервер без ключа. Включите приватный режим, чтобы отправлять только тему и отправителя."
		}
		option := settingsProviderOption{
			ID:                 profile.ID,
			Name:               profile.Name,
			BaseURL:            profile.BaseURL,
			Model:              profile.Model,
			MaxTokens:          profile.MaxTokens,
			Keyless:            profile.Keyless,
			BatchSize:          profile.BatchSize,
			MinIntervalSeconds: profile.MinIntervalSeconds,
			Active:             profile.ID == normalized.LLM.Active,
			Public:             public,
			Note:               note,
			Models:             models,
		}
		if option.Active {
			option.KeySet = apiKeySet
			option.KeyMasked = apiKeyMasked
		}
		providerOptions = append(providerOptions, option)
	}
	presetOptions := make([]settingsPresetOption, 0, len(llmprovider.Presets()))
	for _, preset := range llmprovider.Presets() {
		presetOptions = append(presetOptions, settingsPresetOption{
			ID:                 preset.ID,
			Name:               preset.Name,
			BaseURL:            preset.BaseURL,
			Model:              preset.Model,
			Models:             strings.Join(preset.Models, ", "),
			MaxTokens:          preset.MaxTokens,
			Keyless:            preset.Keyless,
			BatchSize:          preset.BatchSize,
			MinIntervalSeconds: preset.MinIntervalSeconds,
			Public:             preset.Public,
			Note:               preset.Note,
		})
	}
	privateDefault := providerErr == nil && provider.Public
	privacyWarning := false
	if privateDefault {
		for _, item := range normalized.Accounts {
			if !item.PrivateMode {
				privacyWarning = true
				break
			}
		}
	}
	privateMode := account.PrivateMode
	if !hasAccount && privateDefault {
		privateMode = true
	}
	limit := defaults.MaxEmails
	if cfg.MaxEmails > 0 {
		limit = cfg.EffectiveMaxEmails()
	}
	daysBack := cfg.DaysBack
	if daysBack <= 0 {
		daysBack = defaults.DaysBack
	}
	bodyChars := cfg.BodyChars
	if bodyChars <= 0 {
		bodyChars = defaults.BodyChars
	}
	minInterval := cfg.MinIntervalMinutes
	if minInterval < 0 {
		minInterval = defaults.MinIntervalMinutes
	}
	dailyLimit := cfg.DailyEmailLimit
	if dailyLimit <= 0 {
		dailyLimit = defaults.DailyEmailLimit
	}
	dailyTokens := cfg.DailyTokenLimit
	if dailyTokens <= 0 {
		dailyTokens = defaults.DailyTokenLimit
	}
	cutoff := strings.TrimSpace(cfg.CutoffDate)
	status := "Ограничения по дате нет."
	if cutoff != "" {
		status = "Точка отсчёта: всё раньше " + cutoff + " не попадает в дайджест."
	}
	accountOptions := make([]settingsAccountOption, 0, len(normalized.Accounts))
	for _, item := range normalized.Accounts {
		accountOptions = append(accountOptions, settingsAccountOption{
			ID:     item.ID,
			Email:  item.Email,
			Active: item.ID == normalized.ActiveAccount,
		})
	}
	page := settingsPage{
		pageHead:           newHead(uimark.Title("Настройки"), settingsNav(), settingsCSS+accountSwitchCSS),
		AccountID:          normalized.ActiveAccount,
		Keyless:            keyless,
		Accounts:           accountOptions,
		Email:              email,
		IMAPHost:           imapHost,
		BaseURL:            baseURL,
		Model:              model,
		ProviderName:       providerName,
		Providers:          providerOptions,
		Presets:            presetOptions,
		ActiveProvider:     normalized.LLM.Active,
		MaxTokens:          maxTokens,
		BatchSize:          batchSize,
		MinIntervalSeconds: minIntervalSeconds,
		ProviderPublic:     providerPublic,
		ProviderNote:       providerNote,
		PrivacyWarning:     privacyWarning,
		PrivateDefault:     privateDefault,
		DaysBack:           daysBack,
		MaxEmails:          limit,
		BodyChars:          bodyChars,
		MinIntervalMinutes: minInterval,
		DailyEmailLimit:    dailyLimit,
		DailyTokenLimit:    dailyTokens,
		PrivateMode:        privateMode,
		Cutoff:             cutoff,
		PasswordSet:        passwordSet,
		APIKeySet:          apiKeySet,
		APIKeyMasked:       apiKeyMasked,
		SecretProblem:      strings.TrimSpace(secretProblem),
		Instructions:       instructions,
		Contract:           contract,
		Status:             "",
		LimitsStatus:       status,
		RunFirst:           false,
		RunHint:            "Собери свежий дайджест. Ход сбора виден на этой странице.",
		RunTitle:           "Дайджест",
		Version:            strings.TrimSpace(version),
		JS:                 template.JS(runJS + "\n" + settingsScript), // #nosec G203 -- trusted embedded scripts
	}
	return executePage("settings", page)
}

// RenderCheck returns the self-check page.
//
// The page starts empty and runs nothing on load: the user presses "Проверить"
// or "Проверить модель", and the script posts to /api/selfcheck.
func RenderCheck() string {
	page := checkPage{
		pageHead: newHead(uimark.Title("Проверка"), checkNav(), checkCSS),
		JS:       template.JS(checkScript),
	}
	return executePage("check", page)
}

// RenderHelpPassword returns the Gmail app-password instructions.
func RenderHelpPassword() string {
	return executePage("help-password", newHead(uimark.Title("Пароль приложения"), settingsNav(), settingsCSS))
}

// newHead builds the shared page header.
func newHead(title string, nav []navLink, extraCSS string) pageHead {
	return pageHead{
		Title:    title,
		Favicon:  faviconDataURI,
		CSS:      template.CSS(digestCSS), // #nosec G203 -- trusted embedded stylesheet
		ExtraCSS: template.CSS(extraCSS),  // #nosec G203 -- trusted embedded stylesheet
		Nav:      nav,
	}
}

// Presenter carries the time zone and the reference moment used to render
// dates. Passing them explicitly keeps the page independent of time.Local,
// which Android reports as UTC even when the device is in another zone.
type Presenter struct {
	// Location is the user's time zone.
	Location *time.Location
	// Now is the moment used for "today" and "yesterday".
	Now time.Time
	// AccountID identifies the mailbox the rendered digest belongs to.
	AccountID string
}

// NewPresenter builds a presenter and fills missing values from the platform.
func NewPresenter(location *time.Location, now time.Time) Presenter {
	if location == nil {
		location = time.Local
	}
	if now.IsZero() {
		now = time.Now()
	}
	return Presenter{Location: location, Now: now}
}

// newCardViewAt is newCardView with an explicit presenter.
//
// The stored DateShort field is ignored: it freezes "today" on the day of
// classification, so the label is always recomputed from the item date.
func newCardViewAt(item domain.Item, p Presenter) cardView {
	level := levelOf(item.Importance)
	from := parseFrom(item.From)
	subject := strings.TrimSpace(item.Subject)
	if subject == "" {
		subject = "(без темы)"
	}
	action := strings.TrimSpace(item.Action)
	link := strings.TrimSpace(item.Link)
	if link == "" {
		link = "#"
	}
	return cardView{
		UID:         item.UID,
		Level:       level,
		Badge:       badgeText(item.Importance),
		Subject:     subject,
		SenderName:  from.Name,
		SenderEmail: from.Email,
		Category:    string(item.Category),
		Summary:     strings.TrimSpace(item.Summary),
		Action:      action,
		HasAction:   action != "",
		DateHuman:   shortDateAt(item.Date, p.Now),
		DateFull:    fullDateTimeAt(item.Date, p.Location),
		DateTimeISO: isoDateAt(item.Date, p.Location),
		Link:        link,
		HasUID:      strings.TrimSpace(item.UID) != "",
	}
}

// newHistoryViewAt is newHistoryView with an explicit presenter.
func newHistoryViewAt(entry domain.HistoryEntry, p Presenter) historyView {
	level := levelOf(entry.Importance)
	subject := strings.TrimSpace(entry.Subject)
	if subject == "" {
		subject = "(без темы)"
	}
	category := string(entry.Category)
	summary := strings.TrimSpace(entry.Summary)
	action := strings.TrimSpace(entry.Action)
	received := fullDateTimeAt(entry.Date, p.Location)
	processed := fullDateTimeAt(entry.Processed, p.Location)
	link := strings.TrimSpace(entry.Link)
	if link == "" {
		link = gmailLink(entry.MessageID, subject)
	}
	return historyView{
		Level:        level,
		Badge:        badgeText(entry.Importance),
		Subject:      subject,
		Category:     category,
		HasCategory:  category != "",
		DateHuman:    shortDateAt(entry.Date, p.Now),
		DateTimeISO:  isoDateAt(entry.Date, p.Location),
		Received:     received,
		HasReceived:  received != "",
		Processed:    processed,
		HasProcessed: processed != "",
		Summary:      summary,
		HasSummary:   summary != "",
		Action:       action,
		HasAction:    action != "",
		Link:         link,
	}
}

// digestNav returns the top bar links of the digest page.
func digestNav() []navLink {
	return []navLink{{Href: "/settings", Label: "Настройки"}, {Href: "/check", Label: "Проверка"}}
}

// settingsNav returns the top bar links of the settings page.
func settingsNav() []navLink {
	return []navLink{{Href: "/", Label: "Дайджест"}, {Href: "/check", Label: "Проверка"}}
}

// checkNav returns the top bar links of the self-check page.
func checkNav() []navLink {
	return []navLink{{Href: "/", Label: "Дайджест"}, {Href: "/settings", Label: "Настройки"}}
}

// executePage renders one named template into a string.
//
// Templates are compile-time constants and the data contains no channels or
// functions, so an execution error means a broken template. It panics instead
// of returning a half-written page, and the tests render every page.
func executePage(name string, data any) string {
	var buf bytes.Buffer
	if err := pageTemplates.ExecuteTemplate(&buf, name, data); err != nil {
		panic(fmt.Sprintf("web: render %s page: %v", name, err))
	}
	return strings.TrimRight(buf.String(), "\n") + "\n"
}
