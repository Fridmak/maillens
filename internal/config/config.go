// Package config loads, saves and validates config.json.
//
// The JSON keys mirror the Python version of MailLens, so an existing
// config file keeps working after the port. The package never creates a file
// while loading: the caller decides whether the defaults should be written.
package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Fridmak/maillens/internal/llmprovider"
	"github.com/Fridmak/maillens/internal/notify"
	"github.com/Fridmak/maillens/internal/timewindow"
)

const (
	cutoffLayout          = "2006-01-02"
	minMaxEmails          = 1
	maxMaxEmails          = 100
	minBodyChars          = 200
	maxMinIntervalMinutes = 10080
)

// LLMConfig describes the language-model providers and the active one.
//
// Profiles are stored as data, so a user can keep several providers (for
// example OpenCode, OpenRouter and a local server) and switch between them
// without re-entering keys. Vendor knowledge lives in llmprovider presets,
// not in this package.
//
// The single-provider fields BaseURL, APIKeyEnv, APIKeyFile, Model and
// MaxTokens exist only for migration from older versions. They are read once
// when Providers is empty and are cleared after the conversion.
type LLMConfig struct {
	// Active is the identifier of the profile used for requests.
	Active string `json:"active,omitempty"`
	// Providers lists up to llmprovider.MaxLLMProviders profiles.
	Providers []llmprovider.Profile `json:"providers,omitempty"`
	// BaseURL is the legacy API root.
	//
	// Deprecated: read during migration only.
	BaseURL string `json:"base_url,omitempty"`
	// APIKeyEnv is the legacy environment variable that holds the key.
	//
	// Deprecated: read during migration only.
	APIKeyEnv string `json:"api_key_env,omitempty"`
	// APIKeyFile is the legacy key file.
	//
	// Deprecated: read during migration only.
	APIKeyFile string `json:"api_key_file,omitempty"`
	// Model is the legacy model identifier.
	//
	// Deprecated: read during migration only.
	Model string `json:"model,omitempty"`
	// MaxTokens is the legacy reply budget.
	//
	// Deprecated: read during migration only.
	MaxTokens int `json:"max_tokens,omitempty"`
}

// normalized converts a legacy single-provider section into a profile list.
//
// When no profile exists, the legacy fields become one "default" profile
// named "Основной"; a completely empty section falls back to the free
// Pollinations profile. The legacy fields are cleared so the next save writes
// only the new format. The function is idempotent.
func (l LLMConfig) normalized() LLMConfig {
	if len(l.Providers) == 0 {
		profile := l.legacyProfile()
		l.Providers = []llmprovider.Profile{profile}
		l.Active = profile.ID
	}
	for index := range l.Providers {
		l.Providers[index] = llmprovider.ApplyDefaults(l.Providers[index])
	}
	if strings.TrimSpace(l.Active) == "" && len(l.Providers) > 0 {
		l.Active = l.Providers[0].ID
	}
	l.BaseURL = ""
	l.APIKeyEnv = ""
	l.APIKeyFile = ""
	l.Model = ""
	l.MaxTokens = 0
	return l
}

// legacyProfile converts the old single-provider fields into one profile.
//
// A section that carries no address and no model at all means a fresh install
// and yields the free profile. Otherwise the old address, model, budget and
// key source are kept verbatim, so an existing OpenCode install keeps working
// without re-entering the key.
func (l LLMConfig) legacyProfile() llmprovider.Profile {
	if strings.TrimSpace(l.BaseURL) == "" &&
		strings.TrimSpace(l.Model) == "" &&
		strings.TrimSpace(l.APIKeyEnv) == "" &&
		strings.TrimSpace(l.APIKeyFile) == "" &&
		l.MaxTokens == 0 {
		return llmprovider.DefaultProfile()
	}
	return llmprovider.ApplyDefaults(llmprovider.Profile{
		ID:         "default",
		Name:       "Основной",
		BaseURL:    l.BaseURL,
		Model:      l.Model,
		MaxTokens:  l.MaxTokens,
		APIKeyEnv:  l.APIKeyEnv,
		APIKeyFile: l.APIKeyFile,
	})
}

// TelegramConfig describes the optional Telegram notification target.
//
// Only the variable name is stored, never the token.
type TelegramConfig struct {
	// BotTokenEnv is the environment variable that holds the bot token.
	BotTokenEnv string `json:"bot_token_env"`
	// ChatID is the destination chat; an empty value disables notifications.
	ChatID string `json:"chat_id"`
}

// Account is one mailbox profile.
//
// Passwords are not stored here: the encrypted keystore holds them by account
// ID. PasswordFile exists only for migration from older versions and is
// cleared once the file has been moved into the keystore.
type Account struct {
	// ID is a stable identifier used for the account data directory.
	ID string `json:"id"`
	// Email is the mailbox address.
	Email string `json:"email"`
	// IMAPHost is the IMAP server host name.
	IMAPHost string `json:"imap_host"`
	// PasswordFile is the legacy plaintext password file.
	//
	// It is read during migration only; the keystore holds the value.
	PasswordFile string `json:"password_file,omitempty"`
	// PrivateMode hides message bodies from the model.
	//
	// Only the subject, sender and date are sent; the local classifier may
	// still read the body because it runs in this process.
	PrivateMode bool `json:"private_mode,omitempty"`
	// Enabled allows keeping a profile while excluding it from background runs.
	Enabled bool `json:"enabled"`
}

// Config is the content of config.json.
//
// The field names and JSON tags match the Python version. Secrets are not
// part of the file: Gmail passwords and model keys live in the encrypted local
// SQLite keystore; config.json only stores provider profiles without values.
// The legacy password_file and api_key_file fields are read once during
// migration and are not written for new installations.
type Config struct {
	// Accounts lists up to MaxAccounts mailbox profiles.
	Accounts []Account `json:"accounts,omitempty"`
	// ActiveAccount is the profile shown in the digest and used by the UI.
	ActiveAccount string `json:"active_account,omitempty"`
	// Email, IMAPHost and PasswordFile are the single-account fields of older
	// versions. They are read once and converted into Accounts.
	Email        string `json:"email,omitempty"`
	IMAPHost     string `json:"imap_host,omitempty"`
	PasswordFile string `json:"password_file,omitempty"`
	// DaysBack is the lookback window in days when CutoffDate is empty.
	DaysBack int `json:"days_back"`
	// CutoffDate is an optional YYYY-MM-DD start date that replaces DaysBack.
	CutoffDate string `json:"cutoff_date"`
	// TimeZone is an optional IANA zone name used to interpret CutoffDate.
	//
	// An empty value means the platform zone: the OS zone on the desktop and
	// the device zone on Android.
	TimeZone string `json:"time_zone,omitempty"`
	// MaxEmails is the per-run message limit, 1..100.
	MaxEmails int `json:"max_emails"`
	// BodyChars is the maximum number of body characters sent to the model.
	BodyChars int `json:"body_chars"`
	// MinIntervalMinutes is the minimum pause between automatic runs.
	MinIntervalMinutes int `json:"min_interval_minutes"`
	// DailyEmailLimit is the number of messages processed per day.
	DailyEmailLimit int `json:"daily_email_limit"`
	// DailyTokenLimit caps model tokens per day across every account.
	//
	// After the cap the runs switch to the local classifier and stop calling
	// the model until the next day.
	DailyTokenLimit int `json:"daily_token_limit"`
	// OpenBrowser opens the digest page after a run.
	OpenBrowser bool `json:"open_browser"`
	// OpenOnNewMail opens the page only when new messages were found.
	OpenOnNewMail bool `json:"open_on_new_mail"`
	// LLM configures the language model endpoint.
	LLM LLMConfig `json:"llm"`
	// Telegram configures optional push notifications.
	Telegram TelegramConfig `json:"telegram"`
	// NotifyImportance is the least important mail that still shows a
	// desktop or Android notification: off, high, medium or low.
	//
	// An empty value means low, so a config written before this setting
	// existed keeps notifying about every new message.
	NotifyImportance notify.Level `json:"notify_importance,omitempty"`
}

// MaxAccounts bounds the number of mailboxes.
//
// Each account owns a database, a digest and a background run, so an unbounded
// list would multiply disk, memory and model usage.
const MaxAccounts = 5

// DefaultDailyTokenLimit is the initial cap for model tokens per day.
const DefaultDailyTokenLimit = 200000

// Default returns the configuration used on first run.
//
// Email and PasswordFile are empty on purpose: they are user-specific and must
// never be embedded in the source. The returned value does not pass Validate
// until at least one account is filled in.
func Default() Config {
	free := llmprovider.DefaultProfile()
	return Config{
		DaysBack:           7,
		CutoffDate:         "",
		MaxEmails:          10,
		BodyChars:          4000,
		MinIntervalMinutes: 240,
		DailyEmailLimit:    120,
		DailyTokenLimit:    DefaultDailyTokenLimit,
		OpenBrowser:        true,
		OpenOnNewMail:      false,
		LLM: LLMConfig{
			Active:    free.ID,
			Providers: []llmprovider.Profile{free},
		},
		Telegram: TelegramConfig{ // #nosec G101 -- environment variable name, not a secret
			BotTokenEnv: "TELEGRAM_BOT_TOKEN",
			ChatID:      "",
		},
		// Every new card notified in older versions; keep that default.
		NotifyImportance: notify.LevelLow,
	}
}

// DefaultIMAPHost is the server suggested for a new account.
const DefaultIMAPHost = "imap.gmail.com"

// Normalized returns a copy with old single-account fields converted.
//
// A config written by an older version has Email, IMAPHost and PasswordFile at
// the top level. They become the first account, so an upgrade keeps the
// existing mailbox, journal and password without asking the user to re-enter
// anything. The legacy fields are cleared in the returned copy and are omitted
// when the config is saved again.
func (c Config) Normalized() Config {
	// The configuration snapshot is shared between goroutines: a caller may
	// edit the returned value freely, so the slices must not alias the
	// original config.
	if len(c.Accounts) > 0 {
		c.Accounts = append([]Account(nil), c.Accounts...)
	}
	if len(c.LLM.Providers) > 0 {
		c.LLM.Providers = append([]llmprovider.Profile(nil), c.LLM.Providers...)
	}
	if len(c.Accounts) == 0 && strings.TrimSpace(c.Email) != "" {
		email := strings.TrimSpace(c.Email)
		host := strings.TrimSpace(c.IMAPHost)
		if host == "" {
			host = DefaultIMAPHost
		}
		c.Accounts = []Account{{
			ID:           AccountID(email),
			Email:        email,
			IMAPHost:     host,
			PasswordFile: strings.TrimSpace(c.PasswordFile),
			Enabled:      true,
		}}
		c.ActiveAccount = c.Accounts[0].ID
	}
	if len(c.Accounts) > 0 {
		c.Email = ""
		c.IMAPHost = ""
		c.PasswordFile = ""
	}
	if c.ActiveAccount == "" && len(c.Accounts) > 0 {
		c.ActiveAccount = c.Accounts[0].ID
	}
	if c.DailyTokenLimit <= 0 {
		c.DailyTokenLimit = DefaultDailyTokenLimit
	}
	c.NotifyImportance = c.NotifyImportance.Normalize()
	c.LLM = c.LLM.normalized()
	return c
}

// Active returns the selected account, if any.
func (c Config) Active() (Account, bool) {
	normalized := c.Normalized()
	for _, account := range normalized.Accounts {
		if account.ID == normalized.ActiveAccount {
			return account, true
		}
	}
	return Account{}, false
}

// AccountByID returns the account with the given identifier.
func (c Config) AccountByID(id string) (Account, bool) {
	for _, account := range c.Normalized().Accounts {
		if account.ID == id {
			return account, true
		}
	}
	return Account{}, false
}

// AccountID derives a stable directory-safe identifier from an address.
func AccountID(email string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return "acc-" + hex.EncodeToString(sum[:4])
}

// MaxDailyTokens bounds the configurable token cap.
const MaxDailyTokens = 10000000

// Load reads config.json and fills absent fields with defaults.
//
// A missing file is not an error condition for first run: Load returns
// Default together with an error that satisfies errors.Is(err, os.ErrNotExist).
// No file is created. A malformed file also returns Default with a wrapped
// parse error, so the caller can report the problem and keep running.
func Load(path string) (Config, error) {
	cfg := Default()
	if strings.TrimSpace(path) == "" {
		return cfg, errors.New("config: path is empty")
	}
	data, err := os.ReadFile(path) // #nosec G304 -- operator-configured local path
	if err != nil {
		return Default(), fmt.Errorf("config: read %q: %w", path, err)
	}
	// The loader starts from Default so absent fields keep their defaults.
	// A provider list is different: when the file has none, the default free
	// profile must not survive, otherwise the legacy fields would never be
	// read. The probe only inspects the llm section.
	var probe struct {
		LLM *struct {
			Active    string            `json:"active"`
			Providers []json.RawMessage `json:"providers"`
		} `json:"llm"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return Default(), fmt.Errorf("config: parse %q: %w", path, err)
	}
	if probe.LLM == nil || len(probe.LLM.Providers) == 0 {
		cfg.LLM.Providers = nil
		cfg.LLM.Active = ""
	} else if strings.TrimSpace(probe.LLM.Active) == "" {
		// A new-format file without an active provider starts with the first
		// listed profile instead of the built-in free one.
		cfg.LLM.Active = ""
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Default(), fmt.Errorf("config: parse %q: %w", path, err)
	}
	return cfg.Normalized(), nil
}

// Save writes cfg to path atomically.
//
// The payload goes to a temporary file in the same directory and is moved
// into place with os.Rename, so a reader never sees a half-written file.
// Missing parent directories are created. Save does not validate cfg: an
// empty Email is valid while the settings page is being filled in.
func Save(path string, cfg Config) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("config: path is empty")
	}
	data, err := json.MarshalIndent(cfg.Normalized(), "", "  ")
	if err != nil {
		return fmt.Errorf("config: encode: %w", err)
	}
	data = append(data, '\n')
	if err := writeFileAtomic(path, data); err != nil {
		return fmt.Errorf("config: save %q: %w", path, err)
	}
	return nil
}

// Validate reports the first configuration problem.
//
// Messages are user-facing and name the JSON field, so the settings page can
// show them as is. Validate checks required values and hard limits only; it
// does not contact the IMAP server or the model API.
func (c Config) Validate() error {
	// Check the raw value before Normalized turns an unknown level into low.
	if level := c.NotifyImportance; level != "" && !level.Valid() {
		return fmt.Errorf("notify_importance: допустимо off, high, medium или low, получено %q", level)
	}
	c = c.Normalized()
	if len(c.Accounts) == 0 {
		return errors.New("email: укажите хотя бы одну почту")
	}
	if len(c.Accounts) > MaxAccounts {
		return fmt.Errorf("accounts: допустимо не больше %d почт, получено %d", MaxAccounts, len(c.Accounts))
	}
	ids := make(map[string]bool, len(c.Accounts))
	emails := make(map[string]bool, len(c.Accounts))
	for i, account := range c.Accounts {
		email := strings.TrimSpace(account.Email)
		if email == "" {
			return fmt.Errorf("accounts[%d].email: укажите адрес почты", i)
		}
		if !strings.Contains(email, "@") {
			return fmt.Errorf("accounts[%d].email: %q не похож на адрес почты", i, account.Email)
		}
		lower := strings.ToLower(email)
		if emails[lower] {
			return fmt.Errorf("accounts[%d].email: адрес %q уже добавлен", i, email)
		}
		emails[lower] = true
		if strings.TrimSpace(account.ID) == "" {
			return fmt.Errorf("accounts[%d].id: пустой идентификатор", i)
		}
		if ids[account.ID] {
			return fmt.Errorf("accounts[%d].id: повторяется %q", i, account.ID)
		}
		ids[account.ID] = true
		host := strings.TrimSpace(account.IMAPHost)
		if host == "" {
			return fmt.Errorf("accounts[%d].imap_host: укажите сервер", i)
		}
		if strings.Contains(host, "://") || strings.ContainsAny(host, " \t\r\n/:") {
			return fmt.Errorf("accounts[%d].imap_host: ожидается имя хоста без схемы и порта, получено %q", i, host)
		}
	}
	if !ids[c.ActiveAccount] {
		return fmt.Errorf("active_account: %q не найден среди accounts", c.ActiveAccount)
	}
	if c.MaxEmails < minMaxEmails || c.MaxEmails > maxMaxEmails {
		return fmt.Errorf("max_emails: допустимо от %d до %d, получено %d", minMaxEmails, maxMaxEmails, c.MaxEmails)
	}
	if c.DaysBack <= 0 {
		return fmt.Errorf("days_back: должно быть больше нуля, получено %d", c.DaysBack)
	}
	if c.BodyChars < minBodyChars {
		return fmt.Errorf("body_chars: минимум %d символов, получено %d", minBodyChars, c.BodyChars)
	}
	if c.DailyEmailLimit <= 0 {
		return fmt.Errorf("daily_email_limit: должно быть больше нуля, получено %d", c.DailyEmailLimit)
	}
	if c.DailyTokenLimit <= 0 || c.DailyTokenLimit > MaxDailyTokens {
		return fmt.Errorf("daily_token_limit: допустимо от 1 до %d, получено %d", MaxDailyTokens, c.DailyTokenLimit)
	}
	if c.MinIntervalMinutes < 0 || c.MinIntervalMinutes > maxMinIntervalMinutes {
		return fmt.Errorf("min_interval_minutes: допустимо от 0 до %d, получено %d",
			maxMinIntervalMinutes, c.MinIntervalMinutes)
	}
	if text := strings.TrimSpace(c.CutoffDate); text != "" {
		if _, err := timewindow.ParseDate(text, time.UTC); err != nil {
			return fmt.Errorf("cutoff_date: ожидается формат YYYY-MM-DD, получено %q: %w", c.CutoffDate, err)
		}
	}
	if zone := strings.TrimSpace(c.TimeZone); zone != "" {
		if _, err := time.LoadLocation(zone); err != nil {
			return fmt.Errorf("time_zone: неизвестный часовой пояс %q: %w", c.TimeZone, err)
		}
	}
	if err := llmprovider.Validate(c.LLM.Providers, c.LLM.Active); err != nil {
		return err
	}
	return nil
}

// EffectiveMaxEmails returns MaxEmails clamped to 1..100.
//
// The zero value and negative numbers yield 1, values above 100 yield 100.
// The digest service uses this value for every run, so a hand-edited
// config.json cannot request an unbounded batch.
func (c Config) EffectiveMaxEmails() int {
	switch {
	case c.MaxEmails < minMaxEmails:
		return minMaxEmails
	case c.MaxEmails > maxMaxEmails:
		return maxMaxEmails
	default:
		return c.MaxEmails
	}
}

// EffectiveDaysBack returns the lookback used when no cutoff is set.
//
// Zero or negative values mean an old or hand-written config never had the
// field; seven days matches the Python version and the settings default.
func (c Config) EffectiveDaysBack() int {
	if c.DaysBack > 0 {
		return c.DaysBack
	}
	return 7
}

// CutoffTime parses CutoffDate as a UTC midnight date.
//
// Deprecated: the cutoff is a calendar date, not a moment. Use
// timewindow.Resolve with the user's location so the day starts at local
// midnight on every platform.
//
// The second result is false when the setting is empty. A non-empty value
// that is not YYYY-MM-DD returns a wrapped time.Parse error and an invalid
// time. Callers should use the returned time only when ok is true.
func (c Config) CutoffTime() (time.Time, bool, error) {
	text := strings.TrimSpace(c.CutoffDate)
	if text == "" {
		return time.Time{}, false, nil
	}
	moment, err := time.Parse(cutoffLayout, text)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("config: cutoff_date %q: %w", c.CutoffDate, err)
	}
	return moment, true, nil
}

// writeFileAtomic writes data to a temporary sibling of path and renames it
// into place. The temporary file is removed when any step fails.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("create directory %q: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		if tmpName != "" {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("rename temp file: %w", err)
	}
	tmpName = ""
	return nil
}
