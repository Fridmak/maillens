package web

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/domain"
)

// RenderDigest returns the self-contained digest page.
//
// The output includes the embedded stylesheet and script, so it can be written
// to output/digest.html and opened without the server. Items are rendered in
// the given order; filtering and sorting happen in the browser.
//
// A nil history falls back to d.History, which lets a caller pass the full
// journal from state.json without copying it into the digest first.
func RenderDigest(d domain.Digest, history []domain.HistoryEntry) string {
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
		card := newCardView(item)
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
		rows = append(rows, newHistoryView(entry))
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
		pageHead:     newHead("Дайджест почты - MailLens", digestNav(), bannerNoteCSS),
		Generated:    formatGenerated(d.Generated),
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
	defaults := config.Default()
	imapHost := strings.TrimSpace(cfg.IMAPHost)
	if imapHost == "" {
		imapHost = defaults.IMAPHost
	}
	baseURL := strings.TrimSpace(cfg.LLM.BaseURL)
	if baseURL == "" {
		baseURL = defaults.LLM.BaseURL
	}
	model := strings.TrimSpace(cfg.LLM.Model)
	if model == "" {
		model = defaults.LLM.Model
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
	cutoff := strings.TrimSpace(cfg.CutoffDate)
	status := "Ограничения по дате нет."
	if cutoff != "" {
		status = "Точка отсчёта: всё раньше " + cutoff + " не попадает в дайджест."
	}
	page := settingsPage{
		pageHead:           newHead("Настройки - MailLens", settingsNav(), settingsCSS),
		Email:              strings.TrimSpace(cfg.Email),
		IMAPHost:           imapHost,
		BaseURL:            baseURL,
		Model:              model,
		DaysBack:           daysBack,
		MaxEmails:          limit,
		BodyChars:          bodyChars,
		MinIntervalMinutes: minInterval,
		DailyEmailLimit:    dailyLimit,
		Cutoff:             cutoff,
		PasswordSet:        passwordSet,
		APIKeySet:          apiKeySet,
		APIKeyMasked:       apiKeyMasked,
		Instructions:       instructions,
		Contract:           contract,
		Status:             "",
		ConnectionStatus:   status,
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
		pageHead: newHead("Проверка — MailLens", checkNav(), checkCSS),
		JS:       template.JS(checkScript),
	}
	return executePage("check", page)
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

// newCardView converts one digest item into template fields.
func newCardView(item domain.Item) cardView {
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
	dateHuman := strings.TrimSpace(item.DateShort)
	if dateHuman == "" {
		dateHuman = shortDate(item.Date)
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
		DateHuman:   dateHuman,
		DateFull:    fullDateTime(item.Date),
		DateTimeISO: isoDate(item.Date),
		Link:        link,
		HasUID:      strings.TrimSpace(item.UID) != "",
	}
}

// newHistoryView converts one processed message into template fields.
func newHistoryView(entry domain.HistoryEntry) historyView {
	level := levelOf(entry.Importance)
	subject := strings.TrimSpace(entry.Subject)
	if subject == "" {
		subject = "(без темы)"
	}
	category := string(entry.Category)
	summary := strings.TrimSpace(entry.Summary)
	action := strings.TrimSpace(entry.Action)
	received := fullDateTime(entry.Date)
	processed := fullDateTime(entry.Processed)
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
		DateHuman:    shortDate(entry.Date),
		DateTimeISO:  isoDate(entry.Date),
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
