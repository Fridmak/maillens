// Package app wires configuration, services and transport together.
package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Fridmak/maillens/internal/classify"
	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/digest"
	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/httpapi"
	"github.com/Fridmak/maillens/internal/itemcache"
	"github.com/Fridmak/maillens/internal/keystore"
	"github.com/Fridmak/maillens/internal/llm"
	"github.com/Fridmak/maillens/internal/llmquota"
	"github.com/Fridmak/maillens/internal/notify"
	"github.com/Fridmak/maillens/internal/prompt"
	"github.com/Fridmak/maillens/internal/secretbox"
	"github.com/Fridmak/maillens/internal/update"
	"github.com/Fridmak/maillens/internal/web"
)

// ErrTooSoon means the previous run is inside the configured interval.
var ErrTooSoon = errors.New("app: previous run is too recent")

// runLockTTL is the age after which a run lock is treated as abandoned.
//
// It matches the stale duration passed to platform.Acquire, so a lock is never
// considered active by the scheduler after a new run could take it over.
const runLockTTL = 30 * time.Minute

// busyLockRetry caps the scheduler wait imposed by another process holding a
// run lock. Without the cap a fresh lock would postpone the next attempt for
// the whole TTL; without any wait the loop would retry every second.
const busyLockRetry = time.Minute

// App owns the configured dependencies of one MailLens instance.
type App struct {
	cfgMu        sync.RWMutex
	cfg          config.Config
	cfgMut       sync.Mutex
	runMu        sync.Mutex
	runCtx       context.Context
	runCancel    context.CancelFunc
	runWG        sync.WaitGroup
	markWG       sync.WaitGroup
	runBusy      bool
	pendingForce bool
	// closing closes the run gate for both shutdown and a mailbox removal;
	// shutdown marks the permanent Close so a removal cannot reopen the gate.
	closing      bool
	removing     bool
	shutdown     bool
	cfgPath      string
	baseDir      string
	dataDir      string
	promptPath   string
	accountsMu   sync.RWMutex
	accounts     map[string]*accountRuntime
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
			// The journals of the mailboxes opened before this failure must
			// not stay open when Build returns an error.
			_ = application.closeJournals()
			_ = keyStore.Close()
			return nil, err
		}
		application.accounts[account.ID] = runtime
	}
	return application, nil
}

// Close cancels background runs, waits for them and releases every journal.
//
// Run, RunStartup, RunOnce and RunAsync register themselves in runWG before
// they touch a journal, and marks register in markWG the same way, so the
// waits cover every production entry point and a database is never closed
// under a running digest or a mark transaction. The item cache is flushed
// after successful runs only, not here: losing entries between Put and Flush
// on an abrupt exit costs one reclassification per message.
func (a *App) Close() error {
	a.runMu.Lock()
	a.shutdown = true
	a.closing = true
	a.pendingForce = false
	a.runMu.Unlock()
	a.CancelRuns()
	// Bound the waits: a run stuck in a call that ignores cancellation must
	// not hang shutdown forever. The log line keeps the degraded exit honest.
	done := make(chan struct{})
	go func() {
		a.runWG.Wait()
		a.markWG.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		a.Log("close: runs or marks still active after 60s; closing journals anyway")
	}
	if closer, ok := a.notifier.(interface{ Close() }); ok {
		closer.Close()
	}

	// Config mutations write secrets into the keystore; serialise with them
	// before the store is closed.
	a.cfgMut.Lock()
	defer a.cfgMut.Unlock()
	firstErr := a.closeJournals()
	if err := a.keys.Close(); err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}

// closeJournals closes every open account journal and returns the first
// error. It is used both by Close and by a failed Build, so an aborted start
// never leaks an SQLite handle.
func (a *App) closeJournals() error {
	var firstErr error
	for _, runtime := range a.runtimeSnapshot() {
		if runtime.journal == nil {
			continue
		}
		if err := runtime.journal.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// CancelRuns aborts the current and every future run without closing the
// journal.
//
// Mobile Stop calls it before waiting for the scheduler, so a digest that is
// waiting for IMAP or the model does not keep the shutdown alive for the whole
// run timeout.
func (a *App) CancelRuns() {
	if a.runCancel != nil {
		a.runCancel()
	}
}

// lockBackoff reports how long a run lock that exists now will keep another
// run out, capped at busyLockRetry.
//
// A missing, unreadable or expired lock yields zero: platform.Acquire removes
// an expired lock itself, so the next attempt can proceed immediately.
func lockBackoff(path string) time.Duration {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	age := time.Since(info.ModTime())
	if age < 0 {
		age = 0
	}
	remaining := runLockTTL - age
	if remaining <= 0 {
		return 0
	}
	if remaining > busyLockRetry {
		return busyLockRetry
	}
	return remaining
}

// raiseDelay applies the lock backoff to a schedule delay.
//
// A run lock held by another process (or a lock whose owner is unknown) must
// not make the scheduler spin: the returned wait is at least the time left on
// the lock, up to busyLockRetry.
func raiseDelay(delay time.Duration, lockPath string) time.Duration {
	if backoff := lockBackoff(lockPath); backoff > delay {
		return backoff
	}
	return delay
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
		LoadConfig:        func() (config.Config, error) { return a.Config(), nil },
		MutateConfig:      a.MutateConfig,
		SaveConfig:        a.SaveConfig,
		SaveSetup:         a.SaveSetup,
		SaveSettings:      a.SaveSettings,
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
		Usage:             a.UsageStatus,
		Models:            a.Models,
		Instructions:      a.Instructions,
		SaveInstructions:  a.SaveInstructions,
		Contract:          prompt.Contract,
		Digest:            a.Digest,
		DigestWithAccount: a.DigestWithAccount,
		MarkManyRead: func(ctx context.Context, accountID string, req httpapi.MarkRequest) (httpapi.MarkResult, error) {
			result, err := a.MarkManyRead(ctx, accountID, digest.MarkRequest{
				UIDs:     req.UIDs,
				Revision: req.Revision,
			})
			return httpapi.MarkResult{
				Left:     result.Left,
				Marked:   result.Marked,
				Already:  result.Already,
				Skipped:  result.Skipped,
				Revision: result.Revision,
			}, err
		},
		RunAsync:          a.RunAsync,
		RunActiveAccount:  a.RunActiveAccount,
		Selfcheck:         a.Selfcheck,
		Favicon:           web.FaviconSVG,
		CSS:               func() string { return web.CSS() },
		Now:               a.now,
		Location:          a.Location,
		Logger:            a.Log,
	})
}
