package web

import "html/template"

// navLink is one link in the sidebar, the tab bar and the mobile chrome.
type navLink struct {
	Href  string
	Label string
	// Icon is the name passed to the icon helper.
	Icon string
	// Current marks the page the user is on.
	Current bool
	// Count is the number of digest entries; HasCount hides a zero badge.
	Count    int
	HasCount bool
}

// accountLink is one mailbox in the sidebar.
type accountLink struct {
	ID          string
	Email       string
	Active      bool
	PrivateMode bool
	// Initials is the two-letter mark shown before the address.
	Initials string
}

// sectionLink is one anchor in the settings sidebar.
type sectionLink struct {
	ID    string
	Href  string
	Label string
}

// pageHead is the common part of every page.
type pageHead struct {
	Title    string
	Favicon  template.URL
	CSS      template.CSS
	ExtraCSS template.CSS
	Nav      []navLink
	// Page names the current page: "digest", "settings" or "check".
	Page string
	// Script is the shared shell script inlined before the page script.
	Script    template.JS
	AccountID string
	Accounts  []accountLink
	Sections  []sectionLink
	Version   string
}

// cardView is one digest entry prepared for the template.
type cardView struct {
	UID         string
	Level       string
	Badge       string
	Subject     string
	SenderName  string
	SenderEmail string
	Domain      string
	// ShowDomain hides a domain that repeats the sender name or is already
	// contained in an email-shaped display name.
	ShowDomain bool
	Category   string
	Summary    string
	Action     string
	HasAction  bool
	// TimeLabel is the clock time for today and a short date otherwise.
	TimeLabel   string
	DateHuman   string
	DateFull    string
	DateTimeISO string
	// SortTime is the RFC 3339 instant used by the client-side sort.
	SortTime string
	Link     string
	// Search is the full Gmail query copied on a phone.
	Search string
	HasUID bool
}

// historyView is one processed message prepared for the ledger.
type historyView struct {
	Level        string
	Badge        string
	Subject      string
	Category     string
	HasCategory  bool
	TimeLabel    string
	DateHuman    string
	DateTimeISO  string
	Received     string
	HasReceived  bool
	Processed    string
	HasProcessed bool
	Summary      string
	HasSummary   bool
	Action       string
	HasAction    bool
	Link         string
	// Search is the full Gmail query copied on a phone.
	Search string
}

// PercentScale returns the progress fraction used by the verdict bar's
// scaleX transform. The bar keeps a full width and only its transform changes,
// so the browser can animate it without a layout pass.
func (p digestPage) PercentScale() float64 {
	return float64(p.Percent) / 100
}

// historyGroup is one day of the history ledger.
type historyGroup struct {
	Label string
	Rows  []historyView
}

// digestPage is the data of the digest page.
type digestPage struct {
	pageHead
	DateLabel      string
	Generated      string
	HasGenerated   bool
	Mode           string
	CountText      string
	CountAll       int
	CountHigh      int
	CountMed       int
	CountLow       int
	ReadingMin     int
	Cutoff         string
	Note           string
	HasNote        bool
	ShowProgress   bool
	Scanned        int
	Target         int
	Pending        int
	PendingText    string
	Percent        int
	HasItems       bool
	Items          []cardView
	VerdictLine    string
	VerdictNote    string
	VerdictState   string
	VerdictLink    string
	VerdictHref    string
	HasVerdictLink bool
	RunFirst       bool
	RunHint        string
	RunTitle       string
	History        []historyGroup
	HistoryCount   int
	HistoryLabel   string
	HasHistory     bool
	JS             template.JS
}

// settingsProviderOption is one provider in the settings page.
type settingsProviderOption struct {
	ID                 string
	Name               string
	BaseURL            string
	Model              string
	MaxTokens          int
	Keyless            bool
	BatchSize          int
	MinIntervalSeconds int
	Active             bool
	Public             bool
	Note               string
	Models             string
	KeySet             bool
	KeyMasked          string
}

// settingsPresetOption is one add-provider template.
type settingsPresetOption struct {
	ID                 string
	Name               string
	BaseURL            string
	Model              string
	Models             string
	MaxTokens          int
	Keyless            bool
	BatchSize          int
	MinIntervalSeconds int
	Public             bool
	Note               string
}

// settingsPage is the data of the settings page.
type settingsPage struct {
	pageHead
	Keyless            bool
	Email              string
	IMAPHost           string
	BaseURL            string
	Model              string
	ProviderName       string
	Providers          []settingsProviderOption
	Presets            []settingsPresetOption
	ActiveProvider     string
	MaxTokens          int
	BatchSize          int
	MinIntervalSeconds int
	ProviderPublic     bool
	ProviderNote       string
	PrivacyWarning     bool
	PrivacyEmails      string
	PrivacyActive      bool
	PrivateDefault     bool
	DaysBack           int
	MaxEmails          int
	BodyChars          int
	MinIntervalMinutes int
	DailyEmailLimit    int
	DailyTokenLimit    int
	NotifyImportance   string
	PrivateMode        bool
	Cutoff             string
	PasswordSet        bool
	APIKeySet          bool
	APIKeyMasked       string
	SecretProblem      string
	Instructions       string
	Contract           string
	Status             string
	LimitsStatus       string
	RunFirst           bool
	RunHint            string
	RunTitle           string
	Pending            int
	JS                 template.JS
}

// checkPage is the data of the self-check page.
type checkPage struct {
	pageHead
	JS template.JS
}
