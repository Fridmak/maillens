package web

import "html/template"

// navLink is one link in the top bar.
type navLink struct {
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
}

// cardView is one digest card prepared for the template.
type cardView struct {
	UID         string
	Level       string
	Badge       string
	Subject     string
	SenderName  string
	SenderEmail string
	Category    string
	Summary     string
	Action      string
	HasAction   bool
	DateHuman   string
	DateFull    string
	DateTimeISO string
	Link        string
	HasUID      bool
}

// historyView is one processed message prepared for the history template.
type historyView struct {
	Level        string
	Badge        string
	Subject      string
	Category     string
	HasCategory  bool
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
}

// digestPage is the data of the digest page.
type digestPage struct {
	pageHead
	AccountID    string
	Generated    string
	HasGenerated bool
	Mode         string
	CountText    string
	Cutoff       string
	Note         string
	HasNote      bool
	ShowProgress bool
	Scanned      int
	Target       int
	Pending      int
	PendingText  string
	Percent      int
	CountAll     int
	CountHigh    int
	CountMed     int
	CountLow     int
	HasItems     bool
	Items        []cardView
	RunFirst     bool
	RunHint      string
	RunTitle     string
	History      []historyView
	HasHistory   bool
	JS           template.JS
}

// settingsAccountOption is one mailbox in the settings selector.
type settingsAccountOption struct {
	ID     string
	Email  string
	Active bool
}

// settingsProviderOption is one provider in the settings selector.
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
	AccountID          string
	Keyless            bool
	Accounts           []settingsAccountOption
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
	PrivateDefault     bool
	DaysBack           int
	MaxEmails          int
	BodyChars          int
	MinIntervalMinutes int
	DailyEmailLimit    int
	DailyTokenLimit    int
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
	Version            string
	JS                 template.JS
}

// checkPage is the data of the self-check page.
type checkPage struct {
	pageHead
	JS template.JS
}
