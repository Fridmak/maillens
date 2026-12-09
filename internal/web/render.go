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

// weekdaysFull holds the Russian weekday names used in the digest heading.
var weekdaysFull = [...]string{
	"Воскресенье", "Понедельник", "Вторник", "Среда",
	"Четверг", "Пятница", "Суббота",
}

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
	groups, historyCount, historyLabel := newHistoryGroupsAt(history, p)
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
	runHint := note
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
	verdictLine, verdictNote := digestVerdict(high, medium, len(cards)-high-medium, len(cards), hasGenerated, note, d.Pending)
	verdictState := "ok"
	switch {
	case len(cards) == 0:
		verdictState = "empty"
	case high+medium == 0:
		verdictState = "empty"
	}
	head := newHead(uimark.Title("Дайджест почты"), "digest", "")
	head.AccountID = p.AccountID
	page := digestPage{
		pageHead:     head,
		DateLabel:    longDateLabel(p.Now),
		Generated:    formatGeneratedAt(d.Generated, p.Location),
		HasGenerated: hasGenerated,
		Mode:         strings.TrimSpace(mode),
		CountText:    fmt.Sprintf("%d %s", len(cards), pluralRU(len(cards), "письмо", "письма", "писем")),
		CountAll:     len(cards),
		CountHigh:    high,
		CountMed:     medium,
		CountLow:     len(cards) - high - medium,
		ReadingMin:   readingMinutes(cards),
		Cutoff:       cutoff,
		Note:         note,
		HasNote:      note != "",
		ShowProgress: !d.Complete && hasGenerated && len(cards) > 0,
		Scanned:      scanned,
		Target:       target,
		Pending:      d.Pending,
		PendingText:  pluralRU(d.Pending, "письмо", "письма", "писем"),
		Percent:      percent,
		HasItems:     len(cards) > 0,
		Items:        cards,
		VerdictLine:  verdictLine,
		VerdictNote:  verdictNote,
		VerdictState: verdictState,
		RunFirst:     !hasGenerated,
		RunHint:      runHint,
		RunTitle:     runTitle,
		History:      groups,
		HistoryCount: historyCount,
		HistoryLabel: historyLabel,
		HasHistory:   len(rows) > 0,
		JS:           template.JS(runJS + "\n" + usageJS + "\n" + digestJS), // #nosec G203 -- trusted embedded scripts
	}
	return executePage("digest", page)
}

// digestVerdict builds the three-second answer shown under the date.
//
// The line names the attention count; the note breaks it down by importance
// and never claims a sender that the data does not prove.
func digestVerdict(high, medium, low, total int, hasGenerated bool, note string, pending int) (string, string) {
	if !hasGenerated {
		return "Пока пусто", "Соберём письма за последние дни и покажем, что стоит прочитать."
	}
	if total == 0 {
		text := note
		if text == "" {
			text = "Новых писем нет."
		}
		if pending > 0 {
			text += fmt.Sprintf(" Ещё %d %s ждут следующего запуска.", pending, pluralRU(pending, "письмо", "письма", "писем"))
		}
		return "Пока пусто", text
	}
	attention := high + medium
	var line string
	switch {
	case attention == 0:
		line = "Ничего срочного"
	case attention == 1:
		line = "1 письмо требует внимания"
	default:
		line = fmt.Sprintf("%d %s требуют внимания", attention, pluralRU(attention, "письмо", "письма", "писем"))
	}
	parts := make([]string, 0, 3)
	if high == 0 {
		parts = append(parts, "Высоких нет.")
	} else {
		parts = append(parts, fmt.Sprintf("Высоких — %d.", high))
	}
	parts = append(parts, fmt.Sprintf("Средних — %d, низких — %d.", medium, low))
	text := strings.Join(parts, " ")
	if note != "" {
		text += " " + note
	}
	if pending > 0 {
		text += fmt.Sprintf(" Ещё %d %s ждут следующего запуска.", pending, pluralRU(pending, "письмо", "письма", "писем"))
	}
	return line, text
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
// sidebar and the System panel, so an installed APK can be identified without
// /health.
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
	privacyEmails := make([]string, 0, len(normalized.Accounts))
	if privateDefault {
		for _, item := range normalized.Accounts {
			if !item.PrivateMode {
				privacyEmails = append(privacyEmails, item.Email)
			}
		}
	}
	privacyWarning := len(privacyEmails) > 0
	privacyActive := false
	for _, item := range privacyEmails {
		if item == account.Email {
			privacyActive = true
			break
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
	sidebarAccounts := make([]accountLink, 0, len(normalized.Accounts))
	for _, item := range normalized.Accounts {
		sidebarAccounts = append(sidebarAccounts, accountLink{
			ID:          item.ID,
			Email:       item.Email,
			Active:      item.ID == normalized.ActiveAccount,
			PrivateMode: item.PrivateMode,
			Initials:    initialsOf(item.Email),
		})
	}
	head := newHead(uimark.Title("Настройки"), "settings", "")
	head.AccountID = normalized.ActiveAccount
	head.Accounts = sidebarAccounts
	head.Version = strings.TrimSpace(version)
	head.Sections = []sectionLink{
		{ID: "mail", Href: "#mail", Label: "Почта"},
		{ID: "model", Href: "#model", Label: "Модель"},
		{ID: "schedule", Href: "#schedule", Label: "Расписание"},
		{ID: "notify", Href: "#notify", Label: "Уведомления"},
		{ID: "prompt", Href: "#prompt", Label: "Промпт"},
		{ID: "system", Href: "#system", Label: "Система"},
	}
	page := settingsPage{
		pageHead:           head,
		Keyless:            keyless,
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
		PrivacyEmails:      strings.Join(privacyEmails, ", "),
		PrivacyActive:      privacyActive,
		PrivateDefault:     privateDefault,
		DaysBack:           daysBack,
		MaxEmails:          limit,
		BodyChars:          bodyChars,
		MinIntervalMinutes: minInterval,
		DailyEmailLimit:    dailyLimit,
		DailyTokenLimit:    dailyTokens,
		NotifyImportance:   string(normalized.NotifyImportance.Normalize()),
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
		JS:                 template.JS(runJS + "\n" + usageJS + "\n" + settingsScript), // #nosec G203 -- trusted embedded scripts
	}
	return executePage("settings", page)
}

// RenderCheck returns the self-check page.
//
// The page starts empty and runs nothing on load: the user presses "Проверить
// всё" or "Проверить модель", and the script posts to /api/selfcheck.
func RenderCheck() string {
	page := checkPage{
		pageHead: newHead(uimark.Title("Проверка"), "check", ""),
		JS:       template.JS(usageJS + "\n" + checkScript), // #nosec G203 -- trusted embedded scripts
	}
	return executePage("check", page)
}

// RenderHelpPassword returns the Gmail app-password instructions.
func RenderHelpPassword() string {
	return executePage("help-password", newHead(uimark.Title("Пароль приложения"), "help", ""))
}

// newHead builds the shared page header.
func newHead(title, page, extraCSS string) pageHead {
	return pageHead{
		Title:    title,
		Favicon:  faviconDataURI,
		CSS:      template.CSS(digestCSS), // #nosec G203 -- trusted embedded stylesheet
		ExtraCSS: template.CSS(extraCSS),  // #nosec G203 -- trusted embedded stylesheet
		Page:     page,
		Nav:      navFor(page),
		Script:   template.JS(shellJS), // #nosec G203 -- trusted embedded script
	}
}

// navFor returns the three top-level links with the current one marked.
func navFor(page string) []navLink {
	return []navLink{
		{Href: "/", Label: "Дайджест", Icon: "digest", Current: page == "digest"},
		{Href: "/check", Label: "Проверка", Icon: "check-circle", Current: page == "check"},
		{Href: "/settings", Label: "Настройки", Icon: "settings", Current: page == "settings"},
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
		link = gmailLink(item.MessageID, subject)
	}
	summary := strings.TrimSpace(item.Summary)
	domain := domainOf(from.Email)
	showDomain := domain != "" && !strings.Contains(from.Name, "@") && !strings.EqualFold(domain, from.Name)
	return cardView{
		UID:         item.UID,
		Level:       level,
		Badge:       badgeText(item.Importance),
		Subject:     subject,
		SenderName:  from.Name,
		SenderEmail: from.Email,
		Domain:      domain,
		ShowDomain:  showDomain,
		Category:    string(item.Category),
		Summary:     summary,
		Action:      action,
		HasAction:   action != "",
		TimeLabel:   timeLabelAt(item.Date, p),
		DateHuman:   shortDateAt(item.Date, p.Now),
		DateFull:    fullDateTimeAt(item.Date, p.Location),
		DateTimeISO: isoDateAt(item.Date, p.Location),
		SortTime:    sortTimeAt(item.Date, p.Location),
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
		TimeLabel:    timeLabelAt(entry.Date, p),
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

// newHistoryGroupsAt splits history rows into one group per day.
//
// The order of the journal is preserved, so the ledger reads newest first when
// the journal does. The label of a group is never empty.
func newHistoryGroupsAt(history []domain.HistoryEntry, p Presenter) ([]historyGroup, int, string) {
	groups := make([]historyGroup, 0, 4)
	index := make(map[string]int, 4)
	for _, entry := range history {
		label := historyDayLabel(entry.Date, p)
		position, ok := index[label]
		if !ok {
			position = len(groups)
			index[label] = position
			groups = append(groups, historyGroup{Label: label})
		}
		groups[position].Rows = append(groups[position].Rows, newHistoryViewAt(entry, p))
	}
	parts := make([]string, 0, 2)
	for i, group := range groups {
		if i == 2 {
			break
		}
		parts = append(parts, fmt.Sprintf("%s — %d %s",
			group.Label,
			len(group.Rows),
			pluralRU(len(group.Rows), "письмо", "письма", "писем")))
	}
	return groups, len(history), strings.Join(parts, ", ")
}

// historyDayLabel names the day of one history row.
func historyDayLabel(value string, p Presenter) string {
	moment, ok := parseTimeAt(value, p.Location)
	if !ok {
		return "Ранее"
	}
	moment = moment.In(p.Location)
	today := time.Date(p.Now.Year(), p.Now.Month(), p.Now.Day(), 0, 0, 0, 0, p.Location)
	day := time.Date(moment.Year(), moment.Month(), moment.Day(), 0, 0, 0, 0, p.Location)
	switch {
	case day.Equal(today):
		return "Сегодня"
	case day.Equal(today.AddDate(0, 0, -1)):
		return "Вчера"
	default:
		return fmt.Sprintf("%d %s", moment.Day(), monthsFull[moment.Month()-1])
	}
}

// longDateLabel formats the digest heading: "Среда, 2 декабря".
func longDateLabel(now time.Time) string {
	if now.IsZero() {
		now = time.Now()
	}
	return fmt.Sprintf("%s, %d %s", weekdaysFull[int(now.Weekday())], now.Day(), monthsFull[now.Month()-1])
}

// readingMinutes estimates how long the summaries take to read.
//
// The estimate counts the text the page actually shows, not the number of
// cards: two short notifications take less time than one long letter. A
// non-empty digest always shows at least one minute.
func readingMinutes(cards []cardView) int {
	runes := 0
	for _, card := range cards {
		runes += len([]rune(card.Summary)) + len([]rune(card.Action))
	}
	if runes == 0 {
		if len(cards) == 0 {
			return 0
		}
		return 1
	}
	const runesPerMinute = 1200
	minutes := (runes + runesPerMinute - 1) / runesPerMinute
	return max(minutes, 1)
}

// timeLabelAt is the clock time for today and a short date otherwise.
func timeLabelAt(value string, p Presenter) string {
	text := strings.TrimSpace(value)
	if text == "" {
		return ""
	}
	moment, ok := parseTimeAt(text, p.Location)
	if !ok {
		return truncateRunes(text, 5)
	}
	moment = moment.In(p.Location)
	today := time.Date(p.Now.Year(), p.Now.Month(), p.Now.Day(), 0, 0, 0, 0, p.Location)
	day := time.Date(moment.Year(), moment.Month(), moment.Day(), 0, 0, 0, 0, p.Location)
	switch {
	case day.Equal(today):
		return moment.Format("15:04")
	case moment.Year() == p.Now.Year():
		return fmt.Sprintf("%d %s", moment.Day(), monthsShort[moment.Month()-1])
	default:
		return moment.Format("02.01.2006")
	}
}

// sortTimeAt returns the RFC 3339 instant the client sorts on.
func sortTimeAt(value string, loc *time.Location) string {
	moment, ok := parseTimeAt(value, loc)
	if !ok {
		return ""
	}
	return moment.UTC().Format(time.RFC3339)
}

// domainOf returns the part after the last @ of an address.
func domainOf(email string) string {
	text := strings.TrimSpace(email)
	at := strings.LastIndexByte(text, '@')
	if at < 0 || at == len(text)-1 {
		return ""
	}
	return text[at+1:]
}

// initialsOf returns the two-letter account mark.
func initialsOf(email string) string {
	text := strings.TrimSpace(email)
	if at := strings.IndexByte(text, '@'); at >= 0 {
		text = text[:at]
	}
	runes := []rune(strings.ToLower(text))
	if len(runes) > 2 {
		runes = runes[:2]
	}
	return string(runes)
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
