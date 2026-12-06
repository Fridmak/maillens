// Package app wires configuration, services and transport together.
package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Fridmak/maillens/internal/autostart"
	"github.com/Fridmak/maillens/internal/classify"
	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/digest"
	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/httpapi"
	"github.com/Fridmak/maillens/internal/imap"
	"github.com/Fridmak/maillens/internal/itemcache"
	"github.com/Fridmak/maillens/internal/journal/sqlite"
	"github.com/Fridmak/maillens/internal/keystore"
	"github.com/Fridmak/maillens/internal/llm"
	"github.com/Fridmak/maillens/internal/llmprovider"
	"github.com/Fridmak/maillens/internal/llmquota"
	"github.com/Fridmak/maillens/internal/notify"
	"github.com/Fridmak/maillens/internal/platform"
	"github.com/Fridmak/maillens/internal/prompt"
	"github.com/Fridmak/maillens/internal/runstate"
	"github.com/Fridmak/maillens/internal/schedule"
	"github.com/Fridmak/maillens/internal/secretbox"
	"github.com/Fridmak/maillens/internal/secrets"
	"github.com/Fridmak/maillens/internal/state"
	"github.com/Fridmak/maillens/internal/timewindow"
	"github.com/Fridmak/maillens/internal/update"
	"github.com/Fridmak/maillens/internal/web"
)

// ErrTooSoon means the previous run is inside the configured interval.
var ErrTooSoon = errors.New("app: previous run is too recent")

// accountRuntime owns the files and services of one mailbox.
type accountRuntime struct {
	id       string
	paths    digest.Paths
	service  *digest.Service
	journal  *sqlite.Store
	dbPath   string
	lockPath string
	runState *runstate.Store
}

// App owns the configured dependencies of one MailLens instance.
type App struct {
	cfgMu        sync.RWMutex
	cfg          config.Config
	runMu        sync.Mutex
	runCtx       context.Context
	runCancel    context.CancelFunc
	runWG        sync.WaitGroup
	runBusy      bool
	pendingForce bool
	closing      bool
	cfgPath      string
	baseDir      string
	dataDir      string
	promptPath   string
	accountsMu   sync.RWMutex
	accounts     map[string]*accountRuntime
	activeID     string
	baseDeps     digest.Deps
	cache        *itemcache.Store
	keys         *keystore.Store
	quota        *llmquota.Store
	customModel  digest.Model
	listModels   func(ctx context.Context, cfg config.Config) ([]string, error)
	notifier     notify.Notifier
	digestURL    string
	version      string
	now          func() time.Time
	customDial   digest.MailboxFactory
	logPath      string
	historyLimit int
	location     *time.Location
	wake         chan struct{}
}

type options struct {
	mailboxes    digest.MailboxFactory
	model        digest.Model
	notifier     notify.Notifier
	now          func() time.Time
	location     *time.Location
	renderer     digest.Renderer
	instructions func() (string, error)
	dialMailbox  func(ctx context.Context) (digest.Mailbox, error)
	parseItems   digest.ParseItems
	local        digest.LocalClassifier
	listModels   func(ctx context.Context, cfg config.Config) ([]string, error)
	version      string
	lenient      bool
	secretBox    secretbox.Box
}

// Option customises App construction, mostly for tests.
type Option func(*options)

// WithMailboxes replaces the IMAP factory.
func WithMailboxes(factory digest.MailboxFactory) Option {
	return func(o *options) { o.mailboxes = factory }
}

// WithModel replaces the LLM model.
func WithModel(model digest.Model) Option {
	return func(o *options) { o.model = model }
}

// WithNotifier replaces the notifier.
func WithNotifier(notifier notify.Notifier) Option {
	return func(o *options) { o.notifier = notifier }
}

// WithClock replaces the clock.
func WithClock(now func() time.Time) Option {
	return func(o *options) { o.now = now }
}

// WithLocation sets the user's time zone.
//
// An empty or nil value falls back to the platform zone. Android passes the
// device zone explicitly because Go reports time.Local as UTC there.
func WithLocation(location *time.Location) Option {
	return func(o *options) { o.location = location }
}

// WithVersion sets the version reported by /health.
//
// An empty value keeps the default "1.0" so an old caller never blanks the
// field.
func WithVersion(version string) Option {
	return func(o *options) {
		if value := strings.TrimSpace(version); value != "" {
			o.version = value
		}
	}
}

// WithDialMailbox replaces the mailbox dialer used both by runs and selfcheck.
func WithDialMailbox(dial func(ctx context.Context) (digest.Mailbox, error)) Option {
	return func(o *options) { o.dialMailbox = dial }
}

// WithParseItems replaces the model answer parser.
func WithParseItems(parse digest.ParseItems) Option {
	return func(o *options) { o.parseItems = parse }
}

// WithLocalClassifier replaces the keyword fallback.
func WithLocalClassifier(local digest.LocalClassifier) Option {
	return func(o *options) { o.local = local }
}

// WithModelLister replaces the provider model listing.
//
// The lister receives the current configuration snapshot on every call, so a
// base URL or key saved on the settings page applies without a restart. Tests
// use it to inspect the configuration without a network request.
func WithModelLister(lister func(ctx context.Context, cfg config.Config) ([]string, error)) Option {
	return func(o *options) { o.listModels = lister }
}

// WithSecretBox replaces the platform secret cipher.
//
// Android passes the Keystore-backed adapter from the mobile package, and
// tests pass a fixed AES box. A nil value keeps the platform default: DPAPI on
// Windows and the local key file on Linux. The option is never used to inject
// a plaintext or fake box in production.
func WithSecretBox(box secretbox.Box) Option {
	return func(o *options) { o.secretBox = box }
}

// WithLenientConfig lets the server start with an incomplete configuration.
//
// It is used by the mobile app, where the first launch has no account yet and
// the user has to fill the settings page. The digest run still validates
// through IMAP and the model, so an incomplete configuration fails there with
// a readable error instead of blocking the UI.
func WithLenientConfig() Option {
	return func(o *options) { o.lenient = true }
}

// Build loads the config and constructs the application.
func Build(cfgPath string, opts ...Option) (*App, error) {
	absolute, err := filepath.Abs(cfgPath)
	if err != nil {
		return nil, fmt.Errorf("app: resolve config path: %w", err)
	}
	cfg, err := config.Load(absolute)
	if err != nil {
		return nil, fmt.Errorf("app: load config: %w", err)
	}
	custom := collectOptions(opts)
	if !custom.lenient {
		if err := cfg.Validate(); err != nil {
			return nil, fmt.Errorf("app: invalid config: %w", err)
		}
	}
	// Persist the account layout once, so the legacy single-account keys do
	// not linger in config.json after an upgrade.
	if raw, readErr := os.ReadFile(absolute); readErr == nil &&
		!bytes.Contains(raw, []byte(`"accounts"`)) && len(cfg.Accounts) > 0 {
		if saveErr := config.Save(absolute, cfg); saveErr != nil {
			return nil, fmt.Errorf("app: migrate config: %w", saveErr)
		}
	}
	baseDir := filepath.Dir(absolute)
	dataDir := strings.TrimSpace(os.Getenv("MAILLENS_DATA_DIR"))
	if dataDir == "" {
		dataDir = baseDir
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil { // #nosec G703 -- data dir from config/env
		return nil, fmt.Errorf("app: create data dir: %w", err)
	}
	outputDir := filepath.Join(dataDir, "output")
	if err := os.MkdirAll(outputDir, 0o750); err != nil { // #nosec G703 -- output dir under data dir
		return nil, fmt.Errorf("app: create output dir: %w", err)
	}

	version := strings.TrimSpace(custom.version)
	if version == "" {
		version = "1.0"
	}
	runCtx, runCancel := context.WithCancel(context.Background())
	application := &App{
		cfg:          cfg,
		version:      version,
		runCtx:       runCtx,
		runCancel:    runCancel,
		cfgPath:      absolute,
		baseDir:      baseDir,
		dataDir:      dataDir,
		promptPath:   filepath.Join(baseDir, "prompt.txt"),
		digestURL:    "http://127.0.0.1:47821/",
		now:          time.Now,
		historyLimit: 15,
		logPath:      filepath.Join(dataDir, "dashboard.log"),
		wake:         make(chan struct{}, 1),
		accounts:     make(map[string]*accountRuntime),
	}

	customDial := optsDial(opts)
	application.customDial = customDial

	if custom.notifier != nil {
		application.notifier = custom.notifier
	} else {
		application.notifier = notify.Async(notify.NewWindows())
	}
	if custom.now != nil {
		application.now = custom.now
	}
	location := custom.location
	if zone := strings.TrimSpace(cfg.TimeZone); zone != "" {
		loaded, err := time.LoadLocation(zone)
		if err != nil {
			return nil, fmt.Errorf("app: time zone %q: %w", zone, err)
		}
		location = loaded
	}
	if location == nil {
		location = time.Local
	}
	application.location = location
	instructions := custom.instructions
	if instructions == nil {
		path := application.promptPath
		instructions = func() (string, error) { return prompt.LoadInstructions(path) }
	}
	renderer := custom.renderer
	if renderer == nil {
		renderer = func(d domain.Digest, history []domain.HistoryEntry) string {
			return web.RenderDigestAt(d, history, web.Presenter{
				Location: application.location,
				Now:      application.now(),
			})
		}
	}
	parseItems := custom.parseItems
	if parseItems == nil {
		parseItems = llm.ParseItems
	}
	local := custom.local
	if local == nil {
		local = func(messages []domain.Message) []domain.Item {
			return classify.LocalAt(messages, application.now())
		}
	}

	keyStore, err := keystore.Open(filepath.Join(dataDir, "secrets.db"), custom.secretBox)
	if err != nil {
		return nil, fmt.Errorf("app: open key store: %w", err)
	}
	application.keys = keyStore
	migrated, changed, err := application.migrateSecrets(cfg)
	if err != nil {
		_ = keyStore.Close()
		return nil, err
	}
	if changed {
		if err := config.Save(absolute, migrated); err != nil {
			_ = keyStore.Close()
			return nil, fmt.Errorf("app: save migrated secrets: %w", err)
		}
		cfg = migrated
		application.cfg = cfg
	}
	if problem := application.SecretProblem(); problem != "" {
		application.Log("secrets: " + problem)
	}
	application.quota = llmquota.Open(filepath.Join(dataDir, "llm-quota.json"), application.now, application.location)

	cacheStore, cacheErr := itemcache.Open(filepath.Join(dataDir, "classification-cache.json"))
	if cacheErr != nil {
		application.Log("item cache: " + cacheErr.Error())
	}
	application.cache = cacheStore
	application.customModel = custom.model
	application.listModels = custom.listModels
	application.baseDeps = digest.Deps{
		ParseItems:   parseItems,
		Local:        local,
		BuildPrompt:  prompt.Build,
		Instructions: instructions,
		Renderer:     renderer,
		Notifier:     application.notifier,
		Cache:        cacheStore,
		Logger:       application.Log,
		Now:          application.now,
	}
	for index, account := range cfg.Accounts {
		runtime, err := application.openAccount(account, index == 0, customDial)
		if err != nil {
			_ = keyStore.Close()
			return nil, err
		}
		application.accounts[account.ID] = runtime
	}
	application.activeID = cfg.ActiveAccount
	if _, ok := application.accounts[application.activeID]; !ok {
		application.activeID = ""
		for _, account := range cfg.Accounts {
			application.activeID = account.ID
			break
		}
	}
	return application, nil
}

// openAccount creates the data files and services of one mailbox.
//
// The first account inherits the data of the single-account version, so an
// upgrade keeps its journal, digest and usage history. Later accounts start
// empty.
func (a *App) openAccount(account config.Account, legacy bool, customDial digest.MailboxFactory) (*accountRuntime, error) {
	base := filepath.Join(a.dataDir, "accounts", account.ID)
	paths := accountPaths(base)
	if legacy {
		if err := migrateLegacyData(a.dataDir, base); err != nil {
			return nil, fmt.Errorf("app: migrate account %s: %w", account.ID, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(base, "output"), 0o750); err != nil {
		return nil, fmt.Errorf("app: create account output: %w", err)
	}
	dbPath := filepath.Join(base, "maillens.db")
	journalStore, err := sqlite.Open(dbPath)
	if err != nil {
		return nil, fmt.Errorf("app: open journal %s: %w", account.ID, err)
	}
	if err := a.importStateInto(context.Background(), journalStore, legacy); err != nil {
		_ = journalStore.Close()
		return nil, err
	}
	stateStore, stateErr := runstate.Open(filepath.Join(base, "run-state.json"), func() time.Time { return a.now() })
	if stateErr != nil {
		a.Log("run state: " + stateErr.Error())
	}
	if last := usageLastRun(paths.UsageJSON); !last.IsZero() {
		if err := stateStore.Seed(last); err != nil {
			a.Log("run state: " + err.Error())
		}
	}
	deps := a.baseDeps
	deps.Mailboxes = a.dialerFor(account.ID, customDial)
	deps.Journal = journalStore
	runtime := &accountRuntime{
		id:       account.ID,
		paths:    paths,
		service:  digest.New(deps),
		journal:  journalStore,
		dbPath:   dbPath,
		lockPath: filepath.Join(base, "run.lock"),
		runState: stateStore,
	}
	return runtime, nil
}

// accountPaths returns the file layout of one mailbox.
func accountPaths(base string) digest.Paths {
	output := filepath.Join(base, "output")
	return digest.Paths{
		DigestJSON: filepath.Join(output, "digest.json"),
		DigestHTML: filepath.Join(output, "digest.html"),
		DigestMD:   filepath.Join(output, "digest.md"),
		UsageJSON:  filepath.Join(base, "usage.json"),
		UsageLog:   filepath.Join(base, "usage.log"),
	}
}

// migrateLegacyData copies the single-account files into the account folder.
//
// Copying instead of moving keeps the old files as a fallback if the upgrade
// is rolled back. The copy is skipped when the account already has a database.
func migrateLegacyData(dataDir, accountDir string) error {
	if _, err := os.Stat(filepath.Join(accountDir, "maillens.db")); err == nil {
		return nil
	}
	if err := os.MkdirAll(accountDir, 0o750); err != nil {
		return err
	}
	items := []string{"maillens.db", "maillens.db-wal", "maillens.db-shm", "usage.json", "usage.log", "run-state.json"}
	for _, name := range items {
		source := filepath.Join(dataDir, name)
		if _, err := os.Stat(source); err != nil {
			continue
		}
		if err := copyFile(source, filepath.Join(accountDir, name)); err != nil {
			return err
		}
	}
	legacyOutput := filepath.Join(dataDir, "output")
	targetOutput := filepath.Join(accountDir, "output")
	if info, err := os.Stat(legacyOutput); err == nil && info.IsDir() {
		if err := os.MkdirAll(targetOutput, 0o750); err != nil {
			return err
		}
		entries, err := os.ReadDir(legacyOutput)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			if err := copyFile(filepath.Join(legacyOutput, entry.Name()), filepath.Join(targetOutput, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// copyFile copies one regular file preserving its mode.
func copyFile(source, target string) error {
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	input, err := os.Open(source) // #nosec G304 -- fixed names under the data directory
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(output, input); err != nil {
		_ = output.Close()
		return err
	}
	return output.Close()
}

// dialerFor builds the IMAP dialer of one account.
//
// The configuration is read on every dial, so editing the host, address or
// password in the settings page takes effect on the next run. A custom dialer
// from tests replaces the real one for every account.
func (a *App) dialerFor(accountID string, custom digest.MailboxFactory) digest.MailboxFactory {
	if custom != nil {
		return custom
	}
	return func(ctx context.Context) (digest.Mailbox, error) {
		current, ok := a.configSnapshot().AccountByID(accountID)
		if !ok {
			return nil, fmt.Errorf("app: account %q is not configured", accountID)
		}
		password, err := a.mailboxPassword(current)
		if err != nil {
			return nil, fmt.Errorf("app: password: %w", err)
		}
		return imap.Dial(ctx, imap.Options{
			Host:     current.IMAPHost,
			Port:     993,
			Email:    current.Email,
			Password: password,
			Timeout:  30 * time.Second,
		})
	}
}

// mailboxPassword returns the app password of one account.
//
// The encrypted keystore wins. A single-account installation may keep the
// password only in the environment variable, so that fallback stays available
// when the account has no legacy file. A decrypt error is returned as is and
// never falls back to a plaintext source.
func (a *App) mailboxPassword(account config.Account) (string, error) {
	if a.keys != nil {
		password, err := secrets.PasswordForStore(a.keys, account)
		if err != nil && errors.Is(err, secrets.ErrEmpty) && strings.TrimSpace(account.PasswordFile) == "" {
			return secrets.Value("GMAIL_APP_PASSWORD", "")
		}
		return password, err
	}
	return secrets.PasswordFor(account)
}

// checkIMAP adds one IMAP row for an account.
//
// The dialer is built for the account itself, so a mailbox switched in the
// interface is checked with its own host and password.
func (a *App) checkIMAP(ctx context.Context, account config.Account, add func(name string, ok bool, detail string)) {
	mailbox, err := a.dialerFor(account.ID, a.customDial)(ctx)
	if err != nil {
		add("IMAP", false, account.Email+": "+err.Error())
		return
	}
	defer mailbox.Close()
	uidv, err := mailbox.SelectINBOX(ctx)
	if err != nil {
		add("IMAP", false, account.Email+": "+err.Error())
		return
	}
	uids, err := mailbox.SearchUnseenSince(ctx, a.now().AddDate(0, 0, -7))
	if err != nil {
		add("IMAP", false, account.Email+": "+err.Error())
		return
	}
	add("IMAP", true, fmt.Sprintf("%s: вход выполнен, непрочитанных за 7 дней: %d, uidvalidity %s",
		account.Email, len(uids), uidv))
}

// importStateInto copies state.json into an empty SQLite journal once.
//
// Only the first account inherits the legacy journal; later accounts start
// empty.
func (a *App) importStateInto(ctx context.Context, journal *sqlite.Store, legacy bool) error {
	if !legacy {
		return nil
	}
	count, err := journal.Count(ctx)
	if err != nil {
		return fmt.Errorf("app: journal count: %w", err)
	}
	if count > 0 {
		return nil
	}
	legacyPath := filepath.Join(a.baseDir, "state.json")
	store := &state.Store{Path: legacyPath}
	legacyState, err := store.Load()
	if err != nil {
		return fmt.Errorf("app: load legacy state: %w", err)
	}
	if len(legacyState.Seen) == 0 {
		return nil
	}
	inserted, err := journal.ImportState(ctx, legacyState)
	if err != nil {
		return fmt.Errorf("app: import legacy state: %w", err)
	}
	if inserted > 0 {
		a.Log(fmt.Sprintf("imported %d processed messages from state.json", inserted))
	}
	return nil
}

// Close cancels background runs, waits for them and releases every journal.
//
// Waiting prevents a database from being closed under a running digest.
func (a *App) Close() error {
	a.runMu.Lock()
	a.closing = true
	a.pendingForce = false
	a.runMu.Unlock()
	if a.runCancel != nil {
		a.runCancel()
	}
	a.runWG.Wait()
	var firstErr error
	for _, runtime := range a.runtimeSnapshot() {
		if runtime.journal == nil {
			continue
		}
		if err := runtime.journal.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if err := a.keys.Close(); err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}

func optsDial(opts []Option) func(ctx context.Context) (digest.Mailbox, error) {
	custom := collectOptions(opts)
	return custom.dialMailbox
}

func collectOptions(opts []Option) options {
	var collected options
	for _, option := range opts {
		option(&collected)
	}
	return collected
}

type llmAdapter struct {
	client        *llm.Client
	onRateLimited func()
}

func (a llmAdapter) Complete(ctx context.Context, promptText string) (digest.Completion, error) {
	result, err := a.client.Complete(ctx, promptText)
	if err != nil {
		if a.onRateLimited != nil && errors.Is(err, llm.ErrRateLimited) {
			a.onRateLimited()
		}
		return digest.Completion{}, err
	}
	return digest.Completion{Content: result.Content, Tokens: result.Usage.TotalTokens, Cost: result.Cost}, nil
}

// Config returns the loaded configuration.
//
// The result is normalized and detached from the live snapshot: editing it
// does not change the running application until SaveConfig is called.
func (a *App) Config() config.Config { return a.configSnapshot().Normalized() }

// configSnapshot returns a copy of the configuration safe for other goroutines.
func (a *App) configSnapshot() config.Config {
	a.cfgMu.RLock()
	defer a.cfgMu.RUnlock()
	return a.cfg
}

// BaseDir returns the directory with config, state and output.
func (a *App) BaseDir() string { return a.baseDir }

// ConfigPath returns the absolute path of the loaded config.json.
func (a *App) ConfigPath() string { return a.cfgPath }

// Paths returns the digest file locations of the active account.
func (a *App) Paths() digest.Paths {
	if active := a.activeRuntime(); active != nil {
		return active.paths
	}
	return digest.Paths{}
}

// runtimeFor returns one account runtime under the map lock.
func (a *App) runtimeFor(id string) *accountRuntime {
	a.accountsMu.RLock()
	defer a.accountsMu.RUnlock()
	return a.accounts[id]
}

// runtimeSnapshot returns every runtime for shutdown.
func (a *App) runtimeSnapshot() []*accountRuntime {
	a.accountsMu.RLock()
	defer a.accountsMu.RUnlock()
	runtimes := make([]*accountRuntime, 0, len(a.accounts))
	for _, runtime := range a.accounts {
		runtimes = append(runtimes, runtime)
	}
	return runtimes
}

// setRuntime registers one account runtime.
func (a *App) setRuntime(id string, runtime *accountRuntime) {
	a.accountsMu.Lock()
	defer a.accountsMu.Unlock()
	a.accounts[id] = runtime
}

// deleteRuntime removes one account runtime.
func (a *App) deleteRuntime(id string) {
	a.accountsMu.Lock()
	defer a.accountsMu.Unlock()
	delete(a.accounts, id)
}

// activeRuntime returns the account selected in the config.
func (a *App) activeRuntime() *accountRuntime {
	cfg := a.configSnapshot()
	for _, account := range cfg.Accounts {
		if account.ID == cfg.ActiveAccount {
			return a.runtimeFor(account.ID)
		}
	}
	for _, account := range cfg.Accounts {
		if runtime := a.runtimeFor(account.ID); runtime != nil {
			return runtime
		}
	}
	return nil
}

// Accounts returns the configured mailbox profiles.
func (a *App) Accounts() []config.Account {
	return a.configSnapshot().Accounts
}

// AddAccount appends a mailbox profile and opens its data files.
func (a *App) AddAccount(email, host, password string, privateMode bool) (config.Account, error) {
	cfg := a.configSnapshot().Normalized()
	if len(cfg.Accounts) >= config.MaxAccounts {
		return config.Account{}, fmt.Errorf("app: не больше %d почт", config.MaxAccounts)
	}
	email = strings.TrimSpace(email)
	host = strings.TrimSpace(host)
	if host == "" {
		host = config.DefaultIMAPHost
	}
	account := config.Account{
		ID:          config.AccountID(email),
		Email:       email,
		IMAPHost:    host,
		PrivateMode: privateMode,
		Enabled:     true,
	}
	for _, existing := range cfg.Accounts {
		if existing.ID == account.ID || strings.EqualFold(existing.Email, email) {
			return config.Account{}, fmt.Errorf("app: почта %q уже добавлена", email)
		}
	}
	stored := false
	if value := strings.TrimSpace(password); value != "" {
		if a.keys == nil {
			return config.Account{}, errors.New("app: key store is not open")
		}
		if err := a.keys.SetPassword(account.ID, value); err != nil {
			return config.Account{}, fmt.Errorf("app: save password: %w", err)
		}
		stored = true
	}
	cfg.Accounts = append(cfg.Accounts, account)
	cfg.ActiveAccount = account.ID
	if err := cfg.Validate(); err != nil {
		if stored {
			_ = a.keys.DeletePassword(account.ID)
		}
		return config.Account{}, err
	}
	if err := config.Save(a.cfgPath, cfg); err != nil {
		if stored {
			_ = a.keys.DeletePassword(account.ID)
		}
		return config.Account{}, fmt.Errorf("app: save account: %w", err)
	}
	runtime, err := a.openAccount(account, false, a.customDial)
	if err != nil {
		return config.Account{}, err
	}
	a.setRuntime(account.ID, runtime)
	a.cfgMu.Lock()
	a.cfg = cfg
	a.activeID = account.ID
	a.cfgMu.Unlock()
	a.Wake()
	return account, nil
}

// UpdateAccount changes the address, server or password of one mailbox.
func (a *App) UpdateAccount(id, email, host, password string) error {
	cfg := a.configSnapshot().Normalized()
	index := -1
	for i, account := range cfg.Accounts {
		if account.ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return fmt.Errorf("app: account %q is not configured", id)
	}
	if value := strings.TrimSpace(email); value != "" {
		for i, account := range cfg.Accounts {
			if i != index && strings.EqualFold(account.Email, value) {
				return fmt.Errorf("app: почта %q уже добавлена", value)
			}
		}
		cfg.Accounts[index].Email = value
	}
	if value := strings.TrimSpace(host); value != "" {
		cfg.Accounts[index].IMAPHost = value
	}
	legacyPasswordFile := ""
	if value := strings.TrimSpace(password); value != "" {
		if a.keys == nil {
			return errors.New("app: key store is not open")
		}
		if err := a.keys.SetPassword(id, value); err != nil {
			return fmt.Errorf("app: save password: %w", err)
		}
		legacyPasswordFile = cfg.Accounts[index].PasswordFile
		cfg.Accounts[index].PasswordFile = ""
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := config.Save(a.cfgPath, cfg); err != nil {
		return fmt.Errorf("app: save account: %w", err)
	}
	if legacyPasswordFile != "" {
		a.discardLegacyFile(legacyPasswordFile)
	}
	a.cfgMu.Lock()
	a.cfg = cfg
	a.cfgMu.Unlock()
	a.Wake()
	return nil
}

// RemoveAccount drops a mailbox profile from the config.
//
// Its files stay on disk: deleting a journal by accident would lose the
// processed history, and the user can add the mailbox again later.
func (a *App) RemoveAccount(id string) error {
	cfg := a.configSnapshot().Normalized()
	if len(cfg.Accounts) <= 1 {
		return errors.New("app: нельзя удалить единственную почту")
	}
	index := -1
	for i, account := range cfg.Accounts {
		if account.ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return fmt.Errorf("app: account %q is not configured", id)
	}
	a.runMu.Lock()
	busy := a.runBusy
	a.runMu.Unlock()
	if busy {
		return errors.New("app: сбор уже идёт, попробуйте позже")
	}
	if runtime := a.runtimeFor(id); runtime != nil {
		_ = runtime.journal.Close()
		a.deleteRuntime(id)
	}
	cfg.Accounts = append(cfg.Accounts[:index], cfg.Accounts[index+1:]...)
	if cfg.ActiveAccount == id {
		cfg.ActiveAccount = cfg.Accounts[0].ID
	}
	if err := config.Save(a.cfgPath, cfg); err != nil {
		return fmt.Errorf("app: save account: %w", err)
	}
	if a.keys != nil {
		if err := a.keys.DeletePassword(id); err != nil {
			a.Log("key store: delete password: " + err.Error())
		}
	}
	a.cfgMu.Lock()
	a.cfg = cfg
	a.activeID = cfg.ActiveAccount
	a.cfgMu.Unlock()
	a.Wake()
	return nil
}

// SecretStatusFor reports whether one account has a password and the active
// provider has a key available.
func (a *App) SecretStatusFor(id string) (bool, bool) {
	cfg := a.configSnapshot().Normalized()
	account, ok := cfg.AccountByID(id)
	passwordSet := false
	if ok {
		if password, err := secrets.PasswordForStore(a.keys, account); err == nil && password != "" {
			passwordSet = true
		}
	}
	_, apiKeySet := a.SecretStatus()
	return passwordSet, apiKeySet
}

// SetActiveAccount selects the mailbox shown in the UI.
func (a *App) SetActiveAccount(id string) error {
	cfg := a.configSnapshot()
	if _, ok := cfg.AccountByID(id); !ok {
		return fmt.Errorf("app: account %q is not configured", id)
	}
	if cfg.ActiveAccount == id {
		return nil
	}
	cfg.ActiveAccount = id
	if err := config.Save(a.cfgPath, cfg); err != nil {
		return fmt.Errorf("app: save active account: %w", err)
	}
	a.cfgMu.Lock()
	a.cfg = cfg
	a.activeID = id
	a.cfgMu.Unlock()
	a.Wake()
	return nil
}

// DigestURL returns the local page URL.
func (a *App) DigestURL() string {
	a.cfgMu.RLock()
	defer a.cfgMu.RUnlock()
	return a.digestURL
}

// digestURLFor returns the digest link that activates one mailbox.
//
// The /open/<id> route switches the active mailbox and redirects to the clean
// digest page, so a notification always opens its own mailbox.
func (a *App) digestURLFor(accountID string) string {
	base := a.DigestURL()
	if strings.TrimSpace(accountID) == "" {
		return base
	}
	return strings.TrimRight(base, "/") + "/open/" + url.PathEscape(accountID)
}

// UpdateCheck asks GitHub for the latest published release.
func (a *App) UpdateCheck(ctx context.Context) (update.Result, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	return update.Check(ctx, client, a.version)
}

// SetPort points notification links at the port the server actually uses.
func (a *App) SetPort(port int) {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	a.digestURL = fmt.Sprintf("http://127.0.0.1:%d/", port)
}

// SaveConfig validates and persists the configuration.
func (a *App) SaveConfig(cfg config.Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := config.Save(a.cfgPath, cfg); err != nil {
		return fmt.Errorf("app: save config: %w", err)
	}
	a.cfgMu.Lock()
	a.cfg = cfg
	a.cfgMu.Unlock()
	a.Wake()
	return nil
}

// Wake asks the periodic scheduler to recompute its next run time.
//
// It never blocks: a pending wake-up is enough, and callers must not depend on
// exactly one wake-up per event.
func (a *App) Wake() {
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

// WakeCh reports when the periodic scheduler should recompute its wait.
func (a *App) WakeCh() <-chan struct{} {
	return a.wake
}

// SaveSetup validates the configuration, stores non-empty secrets and then
// persists the configuration atomically.
//
// The Gmail password and the provider key are sealed in the local SQLite
// keystore (secrets.db); config.json keeps neither a value nor a file path.
// Empty values keep the current password and key. Validation runs before any
// secret is written, so an invalid form leaves the old configuration and the
// old secrets intact.
func (a *App) SaveSetup(cfg config.Config, password, apiKey string) error {
	cfg = cfg.Normalized()
	cfg.LLM.Providers = append([]llmprovider.Profile(nil), cfg.LLM.Providers...)
	if err := cfg.Validate(); err != nil {
		return err
	}
	account, ok := cfg.Active()
	if !ok {
		return errors.New("app: no mail account configured")
	}
	legacyPasswordFile := ""
	if value := strings.TrimSpace(password); value != "" {
		if a.keys == nil {
			return errors.New("app: key store is not open")
		}
		if err := a.keys.SetPassword(account.ID, value); err != nil {
			return fmt.Errorf("app: save password: %w", err)
		}
		for i := range cfg.Accounts {
			if cfg.Accounts[i].ID == account.ID {
				legacyPasswordFile = cfg.Accounts[i].PasswordFile
				cfg.Accounts[i].PasswordFile = ""
			}
		}
	}
	if value := strings.TrimSpace(apiKey); value != "" {
		if err := a.saveProviderKey(cfg.LLM.Active, value); err != nil {
			return err
		}
		for i := range cfg.LLM.Providers {
			if cfg.LLM.Providers[i].ID == cfg.LLM.Active {
				// The SQLite key wins over the old sources; drop the stale
				// references so the stored value is the only key used.
				cfg.LLM.Providers[i].APIKeyEnv = ""
				cfg.LLM.Providers[i].APIKeyFile = ""
			}
		}
	}
	if err := config.Save(a.cfgPath, cfg); err != nil {
		return fmt.Errorf("app: save config: %w", err)
	}
	if legacyPasswordFile != "" {
		a.discardLegacyFile(legacyPasswordFile)
	}
	if a.runtimeFor(account.ID) == nil {
		runtime, err := a.openAccount(account, false, a.customDial)
		if err != nil {
			return err
		}
		a.setRuntime(account.ID, runtime)
	}
	a.cfgMu.Lock()
	a.cfg = cfg
	a.activeID = cfg.ActiveAccount
	a.cfgMu.Unlock()
	a.Wake()
	return nil
}

// saveProviderKey writes one provider key into the local SQLite keystore.
func (a *App) saveProviderKey(providerID, value string) error {
	if a.keys == nil {
		return errors.New("app: key store is not open")
	}
	if err := a.keys.Set(providerID, value); err != nil {
		return fmt.Errorf("app: save api key: %w", err)
	}
	return nil
}

// SecretStatus reports whether the Gmail password and the active provider key
// are available. It never returns the values.
//
// The key flag is true when a value exists in the SQLite keystore, an
// environment variable or the legacy file, even for a keyless profile; the
// settings page uses the provider's keyless flag to show "не требуется".
func (a *App) SecretStatus() (passwordSet, apiKeySet bool) {
	cfg := a.configSnapshot()
	password, passwordErr := "", secrets.ErrEmpty
	if account, ok := cfg.Active(); ok {
		password, passwordErr = a.mailboxPassword(account)
	}
	provider, providerErr := a.resolvedProvider(cfg)
	if providerErr != nil {
		return passwordErr == nil && password != "", false
	}
	key, keyErr := secrets.APIKeyFor(a.keys, provider)
	return passwordErr == nil && password != "", keyErr == nil && key != ""
}

// SecretProblem returns a user-facing reason when a stored secret cannot be
// decrypted, and an empty string otherwise.
//
// The message never contains a value, a path or a ciphertext. It is rendered
// on the settings page and returned by GET /api/settings so a lost key has a
// visible recovery action instead of a silent "not set".
func (a *App) SecretProblem() string {
	cfg := a.configSnapshot()
	if account, ok := cfg.Active(); ok {
		if _, err := a.mailboxPassword(account); err != nil && errors.Is(err, keystore.ErrDecrypt) {
			return "Пароль почты: " + secretDecryptMessage + "."
		}
	}
	provider, err := a.resolvedProvider(cfg)
	if err != nil {
		return ""
	}
	if _, keyErr := secrets.APIKeyFor(a.keys, provider); keyErr != nil && errors.Is(keyErr, keystore.ErrDecrypt) {
		return "Ключ модели: " + secretDecryptMessage + "."
	}
	return ""
}

// MaskedAPIKey returns the active provider key with its middle hidden.
//
// The settings page shows this value so the user can recognize the active key
// without exposing it. A missing key returns an empty string; the full value
// never leaves the process.
func (a *App) MaskedAPIKey() string {
	provider, err := a.resolvedProvider(a.configSnapshot())
	if err != nil {
		return ""
	}
	key, err := secrets.APIKeyFor(a.keys, provider)
	if err != nil {
		return ""
	}
	return secrets.Mask(key)
}

// ProviderKey returns the display-safe key status of one provider.
func (a *App) ProviderKey(id string) (bool, string) {
	cfg := a.configSnapshot().Normalized()
	provider, err := llmprovider.Resolve(id, cfg.LLM.Providers)
	if err != nil {
		return false, ""
	}
	key, err := secrets.APIKeyFor(a.keys, provider)
	if err != nil || strings.TrimSpace(key) == "" {
		return false, ""
	}
	return true, secrets.Mask(key)
}

// Models returns the model identifiers the active provider advertises.
//
// The current configuration snapshot is read on every call, so a provider
// saved on the settings page applies without a restart. A missing key returns
// an error that wraps llm.ErrMissingAPIKey; a provider without a JSON model
// list returns llm.ErrModelsUnsupported. A provider failure is returned as is
// and never contains the key.
func (a *App) Models(ctx context.Context) ([]string, error) {
	cfg := a.configSnapshot()
	if a.listModels != nil {
		return a.listModels(ctx, cfg)
	}
	provider, err := a.resolvedProvider(cfg)
	if err != nil {
		return nil, err
	}
	if !provider.ModelListSupported {
		return nil, llm.ErrModelsUnsupported
	}
	key, keyErr := secrets.APIKeyFor(a.keys, provider)
	if keyErr != nil || strings.TrimSpace(key) == "" {
		if !provider.Keyless {
			return nil, fmt.Errorf("app: API key is not configured: %w", llm.ErrMissingAPIKey)
		}
		key = ""
	}
	client := llm.New(llm.Options{
		BaseURL:           provider.BaseURL,
		APIKey:            key,
		Model:             provider.Model,
		MaxTokens:         provider.MaxTokens,
		MaxTokensCap:      provider.MaxTokens,
		Keyless:           provider.Keyless,
		ModelsUnsupported: !provider.ModelListSupported,
	})
	return client.Models(ctx)
}

// Instructions returns the editable prompt instruction.
func (a *App) Instructions() (string, error) {
	return prompt.LoadInstructions(a.promptPath)
}

// SaveInstructions stores the editable prompt instruction.
func (a *App) SaveInstructions(text string) error {
	return prompt.SaveInstructions(a.promptPath, text)
}

// Contract returns the fixed answer format.
func (a *App) Contract() string { return prompt.Contract }

// RunActive reports whether a digest run is in progress for the active account.
func (a *App) RunActive() bool {
	active := a.activeRuntime()
	if active == nil {
		return false
	}
	return platform.Active(active.lockPath, 30*time.Minute)
}

// Digest returns the current digest of the active account, limited by the
// configured cutoff.
func (a *App) Digest() (domain.Digest, error) {
	current, _, err := a.DigestWithAccount()
	return current, err
}

// DigestWithAccount returns the digest together with the mailbox it was read
// from. Both come from one activeRuntime call, so the page label cannot
// disagree with the cards after a concurrent switch.
func (a *App) DigestWithAccount() (domain.Digest, string, error) {
	active := a.activeRuntime()
	if active == nil {
		return domain.Digest{}, "", nil
	}
	current, err := digest.LoadDigest(active.paths.DigestJSON)
	if errors.Is(err, os.ErrNotExist) {
		return domain.Digest{}, active.id, nil
	}
	if err != nil {
		return domain.Digest{}, active.id, err
	}
	cutoff := strings.TrimSpace(a.configSnapshot().CutoffDate)
	window, err := a.Window()
	if err != nil {
		return domain.Digest{}, active.id, err
	}
	items := digest.FilterByWindow(current.Items, window)
	if cutoff != "" {
		current.Note = cutoffNote(current.Note, cutoff, len(items))
	} else {
		// Clearing the setting must also clear the old cutoff sentence;
		// otherwise the page keeps claiming that older mail is hidden.
		current.Note = clearCutoffNote(current.Note)
	}
	current.Items = items
	current.Total = len(items)
	current.Cutoff = cutoff
	return current, active.id, nil
}

// clearCutoffNote removes the cutoff sentences added by cutoffNote while
// keeping unrelated notes such as the previous-digest hint.
func clearCutoffNote(existing string) string {
	for _, prefix := range []string{
		"Показаны только письма с ",
		"Писем с ",
		"Всё, что раньше, скрыто точкой отсчёта.",
	} {
		for {
			index := strings.Index(existing, prefix)
			if index < 0 {
				break
			}
			end := strings.Index(existing[index:], ".")
			if end < 0 {
				existing = strings.TrimSpace(existing[:index])
				break
			}
			existing = strings.TrimSpace(existing[:index] + existing[index+end+1:])
		}
	}
	return strings.TrimSpace(existing)
}

func cutoffNote(existing, cutoff string, visible int) string {
	existing = clearCutoffNote(existing)
	if visible == 0 {
		return fmt.Sprintf("Писем с %s нет. Всё, что раньше, скрыто точкой отсчёта.", cutoff)
	}
	marker := fmt.Sprintf("Показаны только письма с %s.", cutoff)
	if existing == "" {
		return marker
	}
	return existing + " " + marker
}

// MarkRead moves one card of the active account into the processed journal.
func (a *App) MarkRead(uid string) (digest.MarkResult, error) {
	active := a.activeRuntime()
	if active == nil {
		return digest.MarkResult{}, errors.New("app: no mail account configured")
	}
	window, err := a.Window()
	if err != nil {
		return digest.MarkResult{}, err
	}
	return active.service.MarkRead(context.Background(), uid, active.paths, window, a.historyLimit)
}

// MarkManyRead moves the selected cards into the processed journal.
//
// The selection comes from the page and is intersected with the visible cards
// and the current time window, so a stale page cannot hide mail the user did
// not see.
func (a *App) MarkManyRead(uids []string, revision int) (digest.MarkResult, error) {
	active := a.activeRuntime()
	if active == nil {
		return digest.MarkResult{}, errors.New("app: no mail account configured")
	}
	window, err := a.Window()
	if err != nil {
		return digest.MarkResult{}, err
	}
	return active.service.MarkManyRead(context.Background(), active.paths, digest.MarkRequest{
		UIDs:     uids,
		Revision: revision,
		Window:   window,
	}, a.historyLimit)
}

// MarkAllRead moves every current card into the processed journal.
//
// Deprecated: the page sends an explicit selection to MarkManyRead.
func (a *App) MarkAllRead() (digest.MarkResult, error) {
	active := a.activeRuntime()
	if active == nil {
		return digest.MarkResult{}, errors.New("app: no mail account configured")
	}
	window, err := a.Window()
	if err != nil {
		return digest.MarkResult{}, err
	}
	current, err := a.Digest()
	if err != nil {
		return digest.MarkResult{}, err
	}
	uids := make([]string, 0, len(current.Items))
	for _, item := range current.Items {
		uids = append(uids, item.UID)
	}
	return active.service.MarkManyRead(context.Background(), active.paths, digest.MarkRequest{
		UIDs:   uids,
		Window: window,
	}, a.historyLimit)
}

// RunOnce performs one digest run of the active account.
func (a *App) RunOnce(ctx context.Context, dryRun, force bool) (digest.Result, error) {
	active := a.activeRuntime()
	if active == nil {
		return digest.Result{}, errors.New("app: no mail account configured")
	}
	return a.runRuntime(ctx, active, a.configSnapshot(), dryRun, force)
}

// runRuntime performs one digest run for a single account.
func (a *App) runRuntime(ctx context.Context, runtime *accountRuntime, cfg config.Config, dryRun, force bool) (digest.Result, error) {
	interval := time.Duration(cfg.MinIntervalMinutes) * time.Minute
	if !force && interval > 0 && !schedule.Due(runtime.runState.Snapshot(), interval, a.now()) {
		return digest.Result{}, ErrTooSoon
	}
	lock, err := platform.Acquire(runtime.lockPath, 30*time.Minute)
	if err != nil {
		if platform.Active(runtime.lockPath, 30*time.Minute) {
			return digest.Result{}, httpapi.ErrBusy
		}
		return digest.Result{}, fmt.Errorf("app: lock: %w", err)
	}
	defer func() { _ = lock.Release() }()
	if err := runtime.runState.Attempt(); err != nil {
		a.Log("run state: " + err.Error())
	}

	stopHeartbeat := make(chan struct{})
	defer close(stopHeartbeat)
	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-stopHeartbeat:
				return
			case <-ticker.C:
				if err := lock.Touch(); err != nil {
					a.Log("lock heartbeat: " + err.Error())
				}
			}
		}
	}()

	window, err := a.windowFor(cfg)
	if err != nil {
		_ = runtime.runState.Failure(err)
		a.Log(fmt.Sprintf("run failed: %v", err))
		return digest.Result{}, err
	}

	provider, err := a.resolvedProvider(cfg)
	if err != nil {
		_ = runtime.runState.Failure(err)
		a.Log(fmt.Sprintf("run failed: %v", err))
		return digest.Result{}, err
	}

	deps := a.baseDeps
	if a.customModel != nil {
		deps.Model = a.customModel
	} else {
		deps.Model = a.modelForProvider(provider)
	}
	deps.Journal = runtime.journal
	deps.Mailboxes = a.dialerFor(runtime.id, a.customDial)
	service := digest.New(deps)

	private := false
	email := ""
	if account, ok := cfg.AccountByID(runtime.id); ok {
		private = account.PrivateMode
		email = account.Email
	}
	result, err := service.Run(ctx, digest.RunOptions{
		Paths:        runtime.paths,
		Window:       window,
		Limit:        cfg.EffectiveMaxEmails(),
		Cutoff:       window.DisplayCutoff(),
		DailyLimit:   cfg.DailyEmailLimit,
		BodyChars:    cfg.BodyChars,
		DryRun:       dryRun,
		ModelLabel:   provider.Model,
		DigestURL:    a.digestURLFor(runtime.id),
		LimitTokens:  true,
		TokenBudget:  a.remainingTokens(cfg),
		Private:      private,
		AccountEmail: email,
		BatchSize:    provider.BatchSize,
	})
	if err != nil {
		_ = runtime.runState.Failure(err)
		a.Log(fmt.Sprintf("run failed: %v", err))
		return digest.Result{}, err
	}
	if err := runtime.runState.Success(); err != nil {
		a.Log("run state: " + err.Error())
	}
	if a.cache != nil {
		if err := a.cache.Flush(); err != nil {
			a.Log("item cache: " + err.Error())
		}
	}
	return result, nil
}

// remainingTokens reports the shared daily model budget left.
func (a *App) remainingTokens(cfg config.Config) int {
	limit := cfg.DailyTokenLimit
	if limit <= 0 {
		return 0
	}
	today := a.now().In(a.location).Format("2006-01-02")
	used := 0
	for _, runtime := range a.runtimeSnapshot() {
		used += tokensUsedOn(runtime.paths.UsageLog, a.location, today)
	}
	remaining := limit - used
	if remaining < 0 {
		return 0
	}
	return remaining
}

// tokensUsedOn sums the tokens recorded in usage.log for one local day.
func tokensUsedOn(path string, location *time.Location, date string) int {
	payload, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	total := 0
	for _, line := range strings.Split(string(payload), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var entry struct {
			Time   string `json:"time"`
			Tokens int    `json:"tokens"`
		}
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			continue
		}
		moment, err := time.Parse(time.RFC3339, entry.Time)
		if err != nil {
			continue
		}
		if moment.In(location).Format("2006-01-02") == date {
			total += entry.Tokens
		}
	}
	return total
}

// modelFor builds a model client from the current configuration. Changing the
// provider on the settings page takes effect on the next run without a restart.
func (a *App) modelFor(cfg config.Config) digest.Model {
	if a.customModel != nil {
		return a.customModel
	}
	provider, err := a.resolvedProvider(cfg)
	if err != nil {
		return nil
	}
	return a.modelForProvider(provider)
}

// resolvedProvider returns the effective settings of the active provider.
func (a *App) resolvedProvider(cfg config.Config) (llmprovider.Resolved, error) {
	cfg = cfg.Normalized()
	return llmprovider.Resolve(cfg.LLM.Active, cfg.LLM.Providers)
}

// modelForProvider builds a model client for one resolved provider.
//
// A non-keyless provider without a key yields nil, so the digest falls back to
// the local classifier. The client counts and caps requests through the quota
// hook and reports provider rate limits so the run stops calling the model.
func (a *App) modelForProvider(provider llmprovider.Resolved) digest.Model {
	key, err := secrets.APIKeyFor(a.keys, provider)
	if (err != nil || strings.TrimSpace(key) == "") && !provider.Keyless {
		return nil
	}
	client := llm.New(llm.Options{
		BaseURL:           provider.BaseURL,
		APIKey:            key,
		Model:             provider.Model,
		MaxTokens:         provider.MaxTokens,
		MaxTokensCap:      provider.MaxTokens,
		Timeout:           180 * time.Second,
		Keyless:           provider.Keyless,
		MinInterval:       provider.MinInterval,
		ModelsUnsupported: !provider.ModelListSupported,
		BeforeRequest:     a.providerGuard(provider),
	})
	return llmAdapter{client: client, onRateLimited: a.rateLimitHandler(provider)}
}

// quotaSafetyPercent is the share of the vendor daily cap the app allows
// itself to use. The reserve covers manual connection checks and retries.
const quotaSafetyPercent = 95

// rateLimitPause is the short pause after a provider 429/402 answer.
//
// It replaces the previous "burn the whole day" behavior: a rate limit is
// usually temporary, and the local request counter remains the daily ceiling.
const rateLimitPause = 60 * time.Second

// providerGuard returns the request hook that counts and caps calls to a
// public provider. It returns nil when the provider has no local cap.
func (a *App) providerGuard(provider llmprovider.Resolved) func(context.Context) error {
	if a.quota == nil || provider.DailyRequestLimit <= 0 {
		return nil
	}
	limit := a.quotaLimit(provider)
	return func(context.Context) error {
		if a.quota.Blocked() {
			// A recent 429/402 asked for a pause: refuse without an HTTP
			// request and without spending a daily slot.
			return llm.ErrRateLimited
		}
		state, allowed := a.quota.Take(limit)
		if !allowed {
			a.warnFreeLimit(state, limit, "Достигнут дневной лимит бесплатного поставщика.")
			return llm.ErrQuotaExceeded
		}
		if state.Requests >= limit {
			a.warnFreeLimit(state, limit, "Достигнут дневной лимит бесплатного поставщика.")
		}
		return nil
	}
}

// rateLimitHandler starts a short pause after a provider 429/402 answer.
//
// The pause end is stored in llm-quota.json, so it survives a restart and is
// honoured by the next batch. The warning is still sent at most once per day;
// the daily counter is not changed.
func (a *App) rateLimitHandler(provider llmprovider.Resolved) func() {
	if a.quota == nil || provider.DailyRequestLimit <= 0 {
		return nil
	}
	return func() {
		if a.quota.Blocked() {
			// The local guard already refused without a provider answer.
			return
		}
		a.quota.Block(rateLimitPause)
		a.warnRateLimit(a.quota.BlockedUntilTime())
	}
}

// warnRateLimit reports a temporary provider pause once per local day.
func (a *App) warnRateLimit(until time.Time) {
	if a.quota == nil || !a.quota.ClaimNotification() {
		return
	}
	message := "Поставщик временно ограничил запросы. Текущий пакет разобран локально"
	if !until.IsZero() {
		message += ", следующая попытка после " + until.In(a.location).Format("15:04")
	}
	message += "."
	_ = a.notifier.Notify("MailLens: лимит бесплатной модели", message, a.DigestURL())
	a.Log("free provider quota: " + message)
}

// warnFreeLimit sends at most one notification per local day.
func (a *App) warnFreeLimit(state llmquota.State, limit int, reason string) {
	if a.quota == nil || !a.quota.ClaimNotification() {
		return
	}
	message := fmt.Sprintf("%s Сегодня %d из %d запросов. Письма разбирает локальный классификатор до следующего дня.",
		reason, state.Requests, limit)
	_ = a.notifier.Notify("MailLens: лимит бесплатной модели", message, a.DigestURL())
	a.Log("free provider quota: " + message)
}

// quotaLimit returns the safe request cap derived from the vendor limit.
func (a *App) quotaLimit(provider llmprovider.Resolved) int {
	limit := provider.DailyRequestLimit * quotaSafetyPercent / 100
	if limit < 1 {
		return 1
	}
	return limit
}

// QuotaStatus reports the local free-provider usage for the settings page.
func (a *App) QuotaStatus() httpapi.QuotaStatus {
	provider, err := a.resolvedProvider(a.configSnapshot())
	if err != nil || a.quota == nil || provider.DailyRequestLimit <= 0 {
		return httpapi.QuotaStatus{}
	}
	state := a.quota.Snapshot()
	limit := a.quotaLimit(provider)
	status := httpapi.QuotaStatus{
		Date:      state.Date,
		Requests:  state.Requests,
		Limit:     limit,
		Notified:  state.Notified,
		Exhausted: state.Requests >= limit,
	}
	if a.quota.Blocked() {
		until := a.quota.BlockedUntilTime()
		status.Blocked = true
		status.BlockedUntil = until.UTC().Format(time.RFC3339)
	}
	return status
}

// PrivateDefault reports whether a new mailbox should start in private mode.
//
// A public provider sends the prompt to a third-party service: the free preset
// or a keyless profile outside loopback. A local keyless server (Ollama) does
// not trigger private mode. Existing accounts keep their stored setting.
func (a *App) PrivateDefault() bool {
	provider, err := a.resolvedProvider(a.configSnapshot())
	if err != nil {
		return false
	}
	return provider.Public
}

// Providers returns the stored provider profiles and the active identifier.
func (a *App) Providers() (string, []llmprovider.Profile) {
	cfg := a.configSnapshot().Normalized()
	return cfg.LLM.Active, append([]llmprovider.Profile(nil), cfg.LLM.Providers...)
}

// AddProvider stores a new profile and makes it active.
//
// The candidate configuration is validated before the key or config.json is
// written, so a rejected profile leaves the old state untouched.
func (a *App) AddProvider(profile llmprovider.Profile, apiKey string) (llmprovider.Profile, error) {
	cfg := a.configSnapshot().Normalized()
	if len(cfg.LLM.Providers) >= llmprovider.MaxLLMProviders {
		return llmprovider.Profile{}, fmt.Errorf("app: не больше %d поставщиков", llmprovider.MaxLLMProviders)
	}
	profile = llmprovider.ApplyDefaults(profile)
	baseID := profile.ID
	if baseID == "" || baseID == llmprovider.CustomPresetID {
		baseID = llmprovider.SlugID(profile.Name)
	}
	profile.ID = llmprovider.UniqueID(baseID, profile.Name, cfg.LLM.Providers)
	if strings.TrimSpace(apiKey) != "" {
		profile.APIKeyEnv = ""
		profile.APIKeyFile = ""
	}
	candidate := cfg
	candidate.LLM.Providers = append(append([]llmprovider.Profile(nil), cfg.LLM.Providers...), profile)
	candidate.LLM.Active = profile.ID
	if err := candidate.Validate(); err != nil {
		return llmprovider.Profile{}, err
	}
	if value := strings.TrimSpace(apiKey); value != "" {
		if err := a.saveProviderKey(profile.ID, value); err != nil {
			return llmprovider.Profile{}, err
		}
	}
	if err := config.Save(a.cfgPath, candidate); err != nil {
		return llmprovider.Profile{}, fmt.Errorf("app: save provider: %w", err)
	}
	a.cfgMu.Lock()
	a.cfg = candidate
	a.cfgMu.Unlock()
	a.Wake()
	return profile, nil
}

// UpdateProvider changes one existing profile.
//
// The identifier cannot change; an empty apiKey keeps the stored key, and the
// legacy key references survive unless a new key is written.
func (a *App) UpdateProvider(profile llmprovider.Profile, apiKey string) error {
	cfg := a.configSnapshot().Normalized()
	index := -1
	for i, existing := range cfg.LLM.Providers {
		if existing.ID == profile.ID {
			index = i
			break
		}
	}
	if index < 0 {
		return fmt.Errorf("app: поставщик %q не настроен", profile.ID)
	}
	providers := append([]llmprovider.Profile(nil), cfg.LLM.Providers...)
	existing := providers[index]
	updated := profile
	updated.ID = existing.ID
	updated.APIKeyEnv = existing.APIKeyEnv
	updated.APIKeyFile = existing.APIKeyFile
	if strings.TrimSpace(updated.Name) == "" {
		updated.Name = existing.Name
	}
	updated = llmprovider.ApplyDefaults(updated)
	if strings.TrimSpace(apiKey) != "" {
		updated.APIKeyEnv = ""
		updated.APIKeyFile = ""
	}
	providers[index] = updated
	candidate := cfg
	candidate.LLM.Providers = providers
	if err := candidate.Validate(); err != nil {
		return err
	}
	if value := strings.TrimSpace(apiKey); value != "" {
		if err := a.saveProviderKey(updated.ID, value); err != nil {
			return err
		}
	}
	if err := config.Save(a.cfgPath, candidate); err != nil {
		return fmt.Errorf("app: save provider: %w", err)
	}
	a.cfgMu.Lock()
	a.cfg = candidate
	a.cfgMu.Unlock()
	a.Wake()
	return nil
}

// RemoveProvider deletes one profile and its stored key, keeping the last one.
func (a *App) RemoveProvider(id string) error {
	cfg := a.configSnapshot().Normalized()
	if len(cfg.LLM.Providers) <= 1 {
		return errors.New("app: нельзя удалить единственного поставщика")
	}
	index := -1
	for i, existing := range cfg.LLM.Providers {
		if existing.ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return fmt.Errorf("app: поставщик %q не настроен", id)
	}
	providers := make([]llmprovider.Profile, 0, len(cfg.LLM.Providers)-1)
	providers = append(providers, cfg.LLM.Providers[:index]...)
	providers = append(providers, cfg.LLM.Providers[index+1:]...)
	candidate := cfg
	candidate.LLM.Providers = providers
	if candidate.LLM.Active == id {
		candidate.LLM.Active = providers[0].ID
	}
	if err := candidate.Validate(); err != nil {
		return err
	}
	if err := config.Save(a.cfgPath, candidate); err != nil {
		return fmt.Errorf("app: save provider: %w", err)
	}
	a.cfgMu.Lock()
	a.cfg = candidate
	a.cfgMu.Unlock()
	if a.keys != nil {
		if err := a.keys.Delete(id); err != nil {
			a.Log("key store: " + err.Error())
		}
	}
	a.Wake()
	return nil
}

// SetActiveProvider selects the provider used for requests.
func (a *App) SetActiveProvider(id string) error {
	cfg := a.configSnapshot().Normalized()
	found := false
	for _, profile := range cfg.LLM.Providers {
		if profile.ID == id {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("app: поставщик %q не настроен", id)
	}
	if cfg.LLM.Active == id {
		return nil
	}
	cfg.LLM.Active = id
	if err := config.Save(a.cfgPath, cfg); err != nil {
		return fmt.Errorf("app: save active provider: %w", err)
	}
	a.cfgMu.Lock()
	a.cfg = cfg
	a.cfgMu.Unlock()
	a.Wake()
	return nil
}

// TestProvider sends one completion through one stored provider.
//
// It is the "Проверить подключение" action: the answer and the elapsed time
// are returned, never the key. The provider's pause is skipped because the
// user triggered the call explicitly, but the request still counts towards
// the local free-provider quota.
func (a *App) TestProvider(ctx context.Context, id string) (httpapi.ProviderTest, error) {
	cfg := a.configSnapshot()
	var provider llmprovider.Resolved
	var err error
	if strings.TrimSpace(id) == "" {
		provider, err = a.resolvedProvider(cfg)
	} else {
		normalized := cfg.Normalized()
		provider, err = llmprovider.Resolve(id, normalized.LLM.Providers)
	}
	if err != nil {
		return httpapi.ProviderTest{}, err
	}
	key, keyErr := secrets.APIKeyFor(a.keys, provider)
	if (keyErr != nil || strings.TrimSpace(key) == "") && !provider.Keyless {
		return httpapi.ProviderTest{}, errors.New("ключ API не задан")
	}
	client := llm.New(llm.Options{
		BaseURL:       provider.BaseURL,
		APIKey:        key,
		Model:         provider.Model,
		MaxTokens:     provider.MaxTokens,
		MaxTokensCap:  provider.MaxTokens,
		Timeout:       60 * time.Second,
		Keyless:       provider.Keyless,
		BeforeRequest: a.providerGuard(provider),
	})
	started := a.now()
	result, callErr := client.Complete(ctx, "Ответь одним словом: работает")
	elapsed := a.now().Sub(started).Milliseconds()
	if callErr != nil {
		if errors.Is(callErr, llm.ErrRateLimited) {
			if handler := a.rateLimitHandler(provider); handler != nil {
				handler()
			}
		}
		return httpapi.ProviderTest{}, callErr
	}
	return httpapi.ProviderTest{
		Provider:  provider.Name,
		Model:     provider.Model,
		Reply:     strings.TrimSpace(result.Content),
		ElapsedMS: elapsed,
	}, nil
}

// A forced request that arrives while another run is active is remembered and
// started after that run finishes, so a changed date window is not lost.
func (a *App) RunAsync(force bool) error {
	active := a.activeRuntime()
	if active == nil {
		return errors.New("app: no mail account configured")
	}
	cfg := a.configSnapshot()
	a.runMu.Lock()
	if a.closing {
		a.runMu.Unlock()
		return errors.New("app: closed")
	}
	if a.runBusy || a.RunActive() {
		if force {
			a.pendingForce = true
		}
		a.runMu.Unlock()
		return httpapi.ErrBusy
	}
	a.runBusy = true
	a.pendingForce = false
	a.runMu.Unlock()

	a.runWG.Add(1)
	go func() {
		defer a.runWG.Done()
		ctx, cancel := context.WithTimeout(a.runCtx, 30*time.Minute)
		defer cancel()
		if _, err := a.runRuntime(ctx, active, cfg, false, force); err != nil &&
			!errors.Is(err, ErrTooSoon) &&
			!errors.Is(err, httpapi.ErrBusy) &&
			!errors.Is(err, context.Canceled) {
			a.Log(fmt.Sprintf("background run: %v", err))
			title := "MailLens: ошибка сбора"
			if account, ok := cfg.AccountByID(active.id); ok {
				title = failureTitle(account.Email)
			}
			_ = a.notifier.Notify(title, truncateRunes(err.Error(), 160), a.digestURLFor(active.id))
		}

		a.runMu.Lock()
		a.runBusy = false
		pending := a.pendingForce && !a.closing
		a.pendingForce = false
		a.runMu.Unlock()
		a.Wake()
		if pending {
			_ = a.RunAsync(true)
		}
	}()
	return nil
}

func truncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

// failureTitle labels a collection error with the mailbox it belongs to.
func failureTitle(email string) string {
	email = strings.TrimSpace(email)
	if email == "" {
		return "MailLens: ошибка сбора"
	}
	return "Ошибка сбора: " + email
}

// Due reports whether any account needs a periodic run now.
//
// A non-positive interval disables periodic runs. While a run is active the
// scheduler waits for it to finish; after a failure the schedule package
// applies its backoff per account, so one broken mailbox does not stop the
// others.
func (a *App) Due() bool {
	cfg := a.configSnapshot()
	if cfg.MinIntervalMinutes <= 0 {
		return false
	}
	a.runMu.Lock()
	busy := a.runBusy
	a.runMu.Unlock()
	if busy {
		return false
	}
	interval := time.Duration(cfg.MinIntervalMinutes) * time.Minute
	for _, account := range cfg.Accounts {
		if !account.Enabled {
			continue
		}
		runtime := a.runtimeFor(account.ID)
		if runtime == nil {
			continue
		}
		if schedule.Due(runtime.runState.Snapshot(), interval, a.now()) {
			return true
		}
	}
	return false
}

// NextRunDelay reports the shortest wait before any account is due.
//
// It returns 0 when a run is due now and a negative duration when periodic
// runs are disabled. A run that is still active reports a short retry delay.
func (a *App) NextRunDelay() time.Duration {
	cfg := a.configSnapshot()
	if cfg.MinIntervalMinutes <= 0 {
		return -1
	}
	a.runMu.Lock()
	busy := a.runBusy
	a.runMu.Unlock()
	if busy {
		return 10 * time.Second
	}
	interval := time.Duration(cfg.MinIntervalMinutes) * time.Minute
	shortest := time.Duration(-1)
	for _, account := range cfg.Accounts {
		if !account.Enabled {
			continue
		}
		runtime := a.runtimeFor(account.ID)
		if runtime == nil {
			continue
		}
		delay := schedule.Delay(runtime.runState.Snapshot(), interval, a.now())
		if delay < 0 {
			continue
		}
		if shortest < 0 || delay < shortest {
			shortest = delay
		}
	}
	if shortest < 0 {
		return 30 * time.Second
	}
	return shortest
}

// Run checks every account that is due, one after another.
//
// Accounts run sequentially on purpose: it keeps the model calls and the disk
// writes predictable and never sends several prompts at once.
func (a *App) Run() error {
	cfg := a.configSnapshot()
	if cfg.MinIntervalMinutes <= 0 {
		return nil
	}
	a.runMu.Lock()
	if a.closing || a.runBusy {
		a.runMu.Unlock()
		return nil
	}
	a.runBusy = true
	a.runMu.Unlock()

	defer func() {
		a.runMu.Lock()
		a.runBusy = false
		pending := a.pendingForce && !a.closing
		a.pendingForce = false
		a.runMu.Unlock()
		a.Wake()
		if pending {
			_ = a.RunAsync(true)
		}
	}()

	interval := time.Duration(cfg.MinIntervalMinutes) * time.Minute
	for _, account := range cfg.Accounts {
		if !account.Enabled {
			continue
		}
		runtime := a.runtimeFor(account.ID)
		if runtime == nil {
			continue
		}
		if !schedule.Due(runtime.runState.Snapshot(), interval, a.now()) {
			continue
		}
		ctx, cancel := context.WithTimeout(a.runCtx, 30*time.Minute)
		_, err := a.runRuntime(ctx, runtime, cfg, false, false)
		cancel()
		if err != nil && !errors.Is(err, ErrTooSoon) &&
			!errors.Is(err, httpapi.ErrBusy) && !errors.Is(err, context.Canceled) {
			a.Log(fmt.Sprintf("background run %s: %v", account.Email, err))
			_ = a.notifier.Notify(
				failureTitle(account.Email),
				truncateRunes(err.Error(), 140),
				a.digestURLFor(account.ID),
			)
		}
	}
	return nil
}

// usageLastRun reports the completion time stored by older versions.
//
// It is used once, to seed the durable run state on an upgrade: before
// run-state.json existed, usage.json was the only record of a check.
func usageLastRun(path string) time.Time {
	payload, err := os.ReadFile(path)
	if err != nil {
		return time.Time{}
	}
	var usage struct {
		LastRun string `json:"last_run"`
	}
	if err := json.Unmarshal(payload, &usage); err != nil || usage.LastRun == "" {
		return time.Time{}
	}
	last, err := time.Parse(time.RFC3339, usage.LastRun)
	if err != nil {
		return time.Time{}
	}
	return last
}

// windowFor resolves the configured mail window in the user's location.
func (a *App) windowFor(cfg config.Config) (timewindow.Window, error) {
	return timewindow.Resolve(a.now(), a.location, cfg.CutoffDate, cfg.EffectiveDaysBack())
}

// Window resolves the current mail window with a fresh config snapshot.
func (a *App) Window() (timewindow.Window, error) {
	return a.windowFor(a.configSnapshot())
}

// Location returns the user's time zone used for dates and display.
func (a *App) Location() *time.Location {
	a.cfgMu.RLock()
	defer a.cfgMu.RUnlock()
	return a.location
}

// Log appends one line to dashboard.log, ignoring write errors.
func (a *App) Log(line string) {
	if a.logPath == "" {
		return
	}
	file, err := os.OpenFile(a.logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = fmt.Fprintf(file, "%s %s\n", a.now().Format("2006-01-02 15:04:05"), line)
}

// NewServer builds the HTTP server bound to this application.
func (a *App) NewServer() *httpapi.Server {
	return httpapi.New(httpapi.Deps{
		Version:           a.version,
		LoadConfig:        func() (config.Config, error) { return a.configSnapshot(), nil },
		SaveConfig:        a.SaveConfig,
		SaveSetup:         a.SaveSetup,
		SecretStatus:      a.SecretStatus,
		SecretStatusFor:   a.SecretStatusFor,
		SecretProblem:     a.SecretProblem,
		AddAccount:        a.AddAccount,
		UpdateAccount:     a.UpdateAccount,
		UpdateCheck:       a.UpdateCheck,
		RemoveAccount:     a.RemoveAccount,
		SetActiveAccount:  a.SetActiveAccount,
		MaskedAPIKey:      a.MaskedAPIKey,
		ProviderKey:       a.ProviderKey,
		AddProvider:       a.AddProvider,
		UpdateProvider:    a.UpdateProvider,
		RemoveProvider:    a.RemoveProvider,
		SetActiveProvider: a.SetActiveProvider,
		TestProvider:      a.TestProvider,
		PrivateDefault:    a.PrivateDefault,
		Quota:             a.QuotaStatus,
		Models:            a.Models,
		Instructions:      a.Instructions,
		SaveInstructions:  a.SaveInstructions,
		Contract:          prompt.Contract,
		Digest:            a.Digest,
		DigestWithAccount: a.DigestWithAccount,
		MarkRead:          a.MarkRead,
		MarkManyRead:      a.MarkManyRead,
		RunAsync:          a.RunAsync,
		RunActive:         a.RunActive,
		Selfcheck:         a.Selfcheck,
		Favicon:           web.FaviconSVG,
		CSS:               func() string { return web.CSS() },
		Now:               a.now,
		Location:          a.Location,
		Logger:            a.Log,
	})
}

// Selfcheck runs local diagnostics without touching the network unless asked.
func (a *App) Selfcheck(ctx context.Context, includeLLM bool) []httpapi.Check {
	cfg := a.configSnapshot()
	checks := make([]httpapi.Check, 0, 12)
	add := func(name string, ok bool, detail string) {
		checks = append(checks, httpapi.Check{Name: name, OK: ok, Detail: detail})
	}

	if err := cfg.Validate(); err != nil {
		add("config.json", false, err.Error())
	} else {
		add("config.json", true, "читается")
	}
	if window, err := a.Window(); err != nil {
		add("Окно поиска", false, err.Error())
	} else {
		detail := window.From.In(window.Location).Format("02.01.2006 15:04") + ", " + window.ZoneLabel()
		if window.Mode == timewindow.ModeCutoff {
			detail = "с " + detail
		} else {
			detail = fmt.Sprintf("%d дн., с %s", window.DaysBack, detail)
		}
		add("Окно поиска", true, detail)
	}
	add("Писем за запуск", true, fmt.Sprintf("лимит %d", cfg.EffectiveMaxEmails()))

	enabledAccounts := 0
	for _, account := range cfg.Accounts {
		if account.Enabled {
			enabledAccounts++
		}
	}
	activeAccount, hasActive := cfg.Active()
	accountsDetail := fmt.Sprintf("настроено %d из %d, включены %d",
		len(cfg.Accounts), config.MaxAccounts, enabledAccounts)
	if hasActive {
		accountsDetail += ", активна " + activeAccount.Email
	}
	add("Почты", len(cfg.Accounts) > 0, accountsDetail)

	for _, account := range cfg.Accounts {
		if !account.Enabled {
			continue
		}
		label := account.Email
		if account.PrivateMode {
			label += ", приватный режим"
		}
		password, err := a.mailboxPassword(account)
		switch {
		case errors.Is(err, keystore.ErrDecrypt):
			add("Пароль", false, label+": "+secretDecryptMessage)
		case err != nil:
			add("Пароль", false, label+": "+err.Error())
		case password == "":
			add("Пароль", false, label+": пустой пароль")
		default:
			add("Пароль", true, label+": найден")
			a.checkIMAP(ctx, account, add)
		}
	}

	provider, providerErr := a.resolvedProvider(cfg)
	apiKey := ""
	if providerErr != nil {
		add("Ключ API", false, providerErr.Error())
	} else {
		var keyErr error
		apiKey, keyErr = secrets.APIKeyFor(a.keys, provider)
		switch {
		case provider.Keyless:
			add("Ключ API", true, "не требуется для "+provider.Name)
		case errors.Is(keyErr, keystore.ErrDecrypt):
			add("Ключ API", false, provider.Name+": "+secretDecryptMessage)
		case keyErr != nil || strings.TrimSpace(apiKey) == "":
			add("Ключ API", false, provider.Name+": нет ключа")
		default:
			add("Ключ API", true, provider.Name+": найден")
		}
	}

	instructions, err := prompt.LoadInstructions(a.promptPath)
	if err != nil {
		add("Промпт", false, err.Error())
	} else {
		add("Промпт", strings.TrimSpace(instructions) != "", fmt.Sprintf("%d символов, формат закреплён в коде", len(instructions)))
	}

	active := a.activeRuntime()
	if active == nil || !hasActive {
		add("Активный аккаунт", false, "почта не настроена")
	} else {
		add("Активный аккаунт", true, activeAccount.Email)
		if current, err := digest.LoadDigest(active.paths.DigestJSON); err != nil {
			add("Дайджест", false, activeAccount.Email+": output/digest.json отсутствует или сломан")
		} else {
			add("Дайджест", true, fmt.Sprintf("%s: писем %d, revision %d, complete %v",
				activeAccount.Email, current.Total, current.Revision, current.Complete))
		}
	}

	if active != nil {
		dbCount, dbErr := active.journal.Count(ctx)
		dbValidity, _ := active.journal.UIDValidity(ctx)
		if dbErr != nil {
			add("Журнал SQLite", false, activeAccount.Email+": "+dbErr.Error())
		} else {
			add("Журнал SQLite", true, fmt.Sprintf("%s: %d обработанных, uidvalidity %s, файл %s",
				activeAccount.Email, dbCount, dbValidity, filepath.Base(active.dbPath)))
		}
	}

	outputDir := ""
	if active != nil {
		outputDir = filepath.Dir(active.paths.DigestJSON)
	}
	if outputDir == "" {
		add("Запись в output", false, "нет активного аккаунта")
	} else {
		probe := filepath.Join(outputDir, ".write_test")
		if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
			add("Запись в output", false, activeAccount.Email+": "+err.Error())
		} else {
			_ = os.Remove(probe)
			add("Запись в output", true, activeAccount.Email+": "+outputDir)
		}
	}

	status := autostart.Current()
	add("Автозапуск", status.Installed, status.Detail)

	if includeLLM {
		switch {
		case providerErr != nil:
			add("Модель", false, providerErr.Error())
		case strings.TrimSpace(apiKey) == "" && !provider.Keyless:
			add("Модель", false, "ключ API не задан")
		default:
			started := a.now()
			client := llm.New(llm.Options{
				BaseURL:       provider.BaseURL,
				APIKey:        apiKey,
				Model:         provider.Model,
				MaxTokens:     provider.MaxTokens,
				MaxTokensCap:  provider.MaxTokens,
				Timeout:       60 * time.Second,
				Keyless:       provider.Keyless,
				BeforeRequest: a.providerGuard(provider),
			})
			result, callErr := client.Complete(ctx, "Ответь одним словом: работает")
			elapsed := int(a.now().Sub(started) / time.Millisecond)
			if callErr != nil {
				if errors.Is(callErr, llm.ErrRateLimited) {
					if handler := a.rateLimitHandler(provider); handler != nil {
						handler()
					}
				}
				add("Модель", false, callErr.Error())
			} else {
				add("Модель", strings.TrimSpace(result.Content) != "", fmt.Sprintf("%s: %s (%d мс)", provider.Model, strings.TrimSpace(result.Content), elapsed))
			}
		}
	}
	return checks
}
