// Package app wires configuration, services and transport together.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Fridmak/maillens/internal/classify"
	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/digest"
	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/httpapi"
	"github.com/Fridmak/maillens/internal/imap"
	"github.com/Fridmak/maillens/internal/journal/sqlite"
	"github.com/Fridmak/maillens/internal/llm"
	"github.com/Fridmak/maillens/internal/notify"
	"github.com/Fridmak/maillens/internal/platform"
	"github.com/Fridmak/maillens/internal/prompt"
	"github.com/Fridmak/maillens/internal/runstate"
	"github.com/Fridmak/maillens/internal/schedule"
	"github.com/Fridmak/maillens/internal/secrets"
	"github.com/Fridmak/maillens/internal/state"
	"github.com/Fridmak/maillens/internal/timewindow"
	"github.com/Fridmak/maillens/internal/web"
)

// ErrTooSoon means the previous run is inside the configured interval.
var ErrTooSoon = errors.New("app: previous run is too recent")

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
	paths        digest.Paths
	service      *digest.Service
	baseDeps     digest.Deps
	journal      *sqlite.Store
	dbPath       string
	customModel  digest.Model
	listModels   func(ctx context.Context, cfg config.Config) ([]string, error)
	notifier     notify.Notifier
	lockPath     string
	digestURL    string
	version      string
	now          func() time.Time
	dialMailbox  func(ctx context.Context) (digest.Mailbox, error)
	logPath      string
	historyLimit int
	location     *time.Location
	runState     *runstate.Store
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
		lockPath:     filepath.Join(dataDir, "run.lock"),
		digestURL:    "http://127.0.0.1:47821/",
		now:          time.Now,
		historyLimit: 15,
		logPath:      filepath.Join(dataDir, "dashboard.log"),
		dbPath:       filepath.Join(dataDir, "maillens.db"),
		wake:         make(chan struct{}, 1),
		paths: digest.Paths{
			DigestJSON: filepath.Join(outputDir, "digest.json"),
			DigestHTML: filepath.Join(outputDir, "digest.html"),
			DigestMD:   filepath.Join(outputDir, "digest.md"),
			UsageJSON:  filepath.Join(dataDir, "usage.json"),
			UsageLog:   filepath.Join(dataDir, "usage.log"),
		},
	}
	stateStore, stateErr := runstate.Open(filepath.Join(dataDir, "run-state.json"),
		func() time.Time { return application.now() })
	application.runState = stateStore
	if stateErr != nil {
		application.Log("run state: " + stateErr.Error())
	}

	journalStore, err := sqlite.Open(application.dbPath)
	if err != nil {
		return nil, fmt.Errorf("app: open journal: %w", err)
	}
	application.journal = journalStore
	if err := application.importLegacyState(context.Background()); err != nil {
		_ = journalStore.Close()
		return nil, err
	}

	dial := optsDial(opts)
	if dial == nil {
		dial = func(ctx context.Context) (digest.Mailbox, error) {
			// Read the configuration on every dial: the settings page can
			// change the account, host or password without a restart.
			current := application.configSnapshot()
			password, err := secrets.Password(current)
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
	application.dialMailbox = dial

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
	if last := usageLastRun(application.paths.UsageJSON); !last.IsZero() {
		if err := application.runState.Seed(last); err != nil {
			application.Log("run state: " + err.Error())
		}
	}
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

	application.customModel = custom.model
	application.listModels = custom.listModels
	application.baseDeps = digest.Deps{
		Mailboxes:    dial,
		ParseItems:   parseItems,
		Local:        local,
		BuildPrompt:  prompt.Build,
		Instructions: instructions,
		Renderer:     renderer,
		Notifier:     application.notifier,
		Journal:      application.journal,
		Logger:       application.Log,
		Now:          application.now,
	}
	application.service = digest.New(application.baseDeps)
	return application, nil
}

// importLegacyState copies state.json into an empty SQLite journal once.
func (a *App) importLegacyState(ctx context.Context) error {
	count, err := a.journal.Count(ctx)
	if err != nil {
		return fmt.Errorf("app: journal count: %w", err)
	}
	if count > 0 {
		return nil
	}
	legacyPath := filepath.Join(a.baseDir, "state.json")
	store := &state.Store{Path: legacyPath}
	legacy, err := store.Load()
	if err != nil {
		return fmt.Errorf("app: load legacy state: %w", err)
	}
	if len(legacy.Seen) == 0 {
		return nil
	}
	inserted, err := a.journal.ImportState(ctx, legacy)
	if err != nil {
		return fmt.Errorf("app: import legacy state: %w", err)
	}
	if inserted > 0 {
		a.Log(fmt.Sprintf("imported %d processed messages from state.json", inserted))
	}
	return nil
}

// Close cancels background runs, waits for them and releases the journal.
//
// Waiting prevents the database from being closed under a running digest.
func (a *App) Close() error {
	a.runMu.Lock()
	a.closing = true
	a.pendingForce = false
	a.runMu.Unlock()
	if a.runCancel != nil {
		a.runCancel()
	}
	a.runWG.Wait()
	if a.journal == nil {
		return nil
	}
	return a.journal.Close()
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
	client *llm.Client
}

func (a llmAdapter) Complete(ctx context.Context, promptText string) (digest.Completion, error) {
	result, err := a.client.Complete(ctx, promptText)
	if err != nil {
		return digest.Completion{}, err
	}
	return digest.Completion{Content: result.Content, Tokens: result.Usage.TotalTokens, Cost: result.Cost}, nil
}

// Config returns the loaded configuration.
func (a *App) Config() config.Config { return a.configSnapshot() }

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

// Paths returns digest file locations.
func (a *App) Paths() digest.Paths { return a.paths }

// DigestURL returns the local page URL.
func (a *App) DigestURL() string {
	a.cfgMu.RLock()
	defer a.cfgMu.RUnlock()
	return a.digestURL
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
// The password and API key are written under the data directory with mode
// 0600 and referenced from config.json. Empty values keep the current files.
// Validation runs before any file is written, so an invalid form leaves both
// the old configuration and the old secrets intact.
func (a *App) SaveSetup(cfg config.Config, password, apiKey string) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	if value := strings.TrimSpace(password); value != "" {
		path, err := a.saveSecret("gmail.password", value)
		if err != nil {
			return err
		}
		cfg.PasswordFile = path
	}
	if value := strings.TrimSpace(apiKey); value != "" {
		path, err := a.saveSecret("api.key", value)
		if err != nil {
			return err
		}
		cfg.LLM.APIKeyFile = path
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

// saveSecret writes one credential file under the data directory and returns
// its absolute path. The directory and the file are private to the user.
func (a *App) saveSecret(name, value string) (string, error) {
	dir := filepath.Join(a.dataDir, "credentials")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("app: create credentials dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, name+".tmp-*")
	if err != nil {
		return "", fmt.Errorf("app: create secret file: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		if tmpName != "" {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("app: secure secret file: %w", err)
	}
	if _, err := tmp.WriteString(value); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("app: write secret: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("app: sync secret: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("app: close secret: %w", err)
	}
	path := filepath.Join(dir, name)
	if err := os.Rename(tmpName, path); err != nil {
		return "", fmt.Errorf("app: rename secret: %w", err)
	}
	tmpName = ""
	if err := os.Chmod(path, 0o600); err != nil {
		return "", fmt.Errorf("app: tighten secret: %w", err)
	}
	return path, nil
}

// SecretStatus reports whether the Gmail password and the LLM API key are
// available from their configured source. It never returns the values.
func (a *App) SecretStatus() (passwordSet, apiKeySet bool) {
	cfg := a.configSnapshot()
	password, passwordErr := secrets.Password(cfg)
	apiKey, apiKeyErr := secrets.APIKey(cfg)
	return passwordErr == nil && password != "", apiKeyErr == nil && apiKey != ""
}

// MaskedAPIKey returns the configured LLM key with its middle hidden.
//
// The settings page shows this value so the user can recognize the active key
// without exposing it. A missing key returns an empty string; the full value
// never leaves the process.
func (a *App) MaskedAPIKey() string {
	key, err := secrets.APIKey(a.configSnapshot())
	if err != nil {
		return ""
	}
	return secrets.Mask(key)
}

// Models returns the model identifiers the configured provider advertises.
//
// The current configuration snapshot is read on every call, so a base URL,
// model or key saved on the settings page applies without a restart. A missing
// key returns an error that wraps llm.ErrMissingAPIKey; a provider failure is
// returned as is and never contains the key.
func (a *App) Models(ctx context.Context) ([]string, error) {
	cfg := a.configSnapshot()
	if a.listModels != nil {
		return a.listModels(ctx, cfg)
	}
	key, err := secrets.APIKey(cfg)
	if err != nil || strings.TrimSpace(key) == "" {
		return nil, fmt.Errorf("app: API key is not configured: %w", llm.ErrMissingAPIKey)
	}
	client := llm.New(llm.Options{
		BaseURL:   cfg.LLM.BaseURL,
		APIKey:    key,
		Model:     cfg.LLM.Model,
		MaxTokens: cfg.LLM.MaxTokens,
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

// RunActive reports whether a digest run is in progress.
func (a *App) RunActive() bool {
	return platform.Active(a.lockPath, 30*time.Minute)
}

// Digest returns the current digest limited by the configured cutoff.
func (a *App) Digest() (domain.Digest, error) {
	current, err := digest.LoadDigest(a.paths.DigestJSON)
	if errors.Is(err, os.ErrNotExist) {
		return domain.Digest{}, nil
	}
	if err != nil {
		return domain.Digest{}, err
	}
	cutoff := strings.TrimSpace(a.configSnapshot().CutoffDate)
	window, err := a.Window()
	if err != nil {
		return domain.Digest{}, err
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
	return current, nil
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

// MarkRead moves one card into the processed journal.
func (a *App) MarkRead(uid string) (digest.MarkResult, error) {
	window, err := a.Window()
	if err != nil {
		return digest.MarkResult{}, err
	}
	return a.service.MarkRead(context.Background(), uid, a.paths, window, a.historyLimit)
}

// MarkManyRead moves the selected cards into the processed journal.
//
// The selection comes from the page and is intersected with the visible cards
// and the current time window, so a stale page cannot hide mail the user did
// not see.
func (a *App) MarkManyRead(uids []string, revision int) (digest.MarkResult, error) {
	window, err := a.Window()
	if err != nil {
		return digest.MarkResult{}, err
	}
	return a.service.MarkManyRead(context.Background(), a.paths, digest.MarkRequest{
		UIDs:     uids,
		Revision: revision,
		Window:   window,
	}, a.historyLimit)
}

// MarkAllRead moves every current card into the processed journal.
//
// Deprecated: the page sends an explicit selection to MarkManyRead.
func (a *App) MarkAllRead() (digest.MarkResult, error) {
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
	return a.service.MarkManyRead(context.Background(), a.paths, digest.MarkRequest{
		UIDs:   uids,
		Window: window,
	}, a.historyLimit)
}

// RunOnce performs one digest run guarded by the lock and interval.
func (a *App) RunOnce(ctx context.Context, dryRun, force bool) (digest.Result, error) {
	cfg := a.configSnapshot()
	if !force && a.tooSoon(cfg) {
		return digest.Result{}, ErrTooSoon
	}
	lock, err := platform.Acquire(a.lockPath, 30*time.Minute)
	if err != nil {
		if a.RunActive() {
			return digest.Result{}, httpapi.ErrBusy
		}
		return digest.Result{}, fmt.Errorf("app: lock: %w", err)
	}
	defer func() { _ = lock.Release() }()
	a.markAttempt()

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
		a.markFailure(err)
		a.Log(fmt.Sprintf("run failed: %v", err))
		return digest.Result{}, err
	}

	deps := a.baseDeps
	deps.Model = a.modelFor(cfg)
	service := digest.New(deps)

	result, err := service.Run(ctx, digest.RunOptions{
		Paths:      a.paths,
		Window:     window,
		Limit:      cfg.EffectiveMaxEmails(),
		Cutoff:     window.DisplayCutoff(),
		DailyLimit: cfg.DailyEmailLimit,
		BodyChars:  cfg.BodyChars,
		DryRun:     dryRun,
		ModelLabel: cfg.LLM.Model,
		DigestURL:  a.DigestURL(),
	})
	if err != nil {
		a.markFailure(err)
		a.Log(fmt.Sprintf("run failed: %v", err))
		return digest.Result{}, err
	}
	a.markSuccess()
	return result, nil
}

// modelFor builds a model client from the current configuration. Changing the
// model on the settings page takes effect on the next run without a restart.
func (a *App) modelFor(cfg config.Config) digest.Model {
	if a.customModel != nil {
		return a.customModel
	}
	key, err := secrets.APIKey(cfg)
	if err != nil || key == "" {
		return nil
	}
	client := llm.New(llm.Options{
		BaseURL:   cfg.LLM.BaseURL,
		APIKey:    key,
		Model:     cfg.LLM.Model,
		MaxTokens: cfg.LLM.MaxTokens,
		Timeout:   180 * time.Second,
	})
	return llmAdapter{client: client}
}

// RunAsync starts a run in the background.
//
// A forced request that arrives while another run is active is remembered and
// started after that run finishes, so a changed date window is not lost.
func (a *App) RunAsync(force bool) error {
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
		if _, err := a.RunOnce(ctx, false, force); err != nil &&
			!errors.Is(err, ErrTooSoon) &&
			!errors.Is(err, httpapi.ErrBusy) &&
			!errors.Is(err, context.Canceled) {
			a.Log(fmt.Sprintf("background run: %v", err))
			_ = a.notifier.Notify("MailLens: ошибка сбора", truncateRunes(err.Error(), 160), a.DigestURL())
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

func (a *App) tooSoon(cfg config.Config) bool {
	if cfg.MinIntervalMinutes <= 0 {
		return false
	}
	interval := time.Duration(cfg.MinIntervalMinutes) * time.Minute
	return !schedule.Due(a.runState.Snapshot(), interval, a.now())
}

// Due reports whether a periodic run should start now.
//
// A non-positive interval disables periodic runs. While a run is active the
// scheduler waits for it to finish; after a failed run the schedule package
// applies its backoff, so a broken mailbox or API key is not retried on every
// tick.
func (a *App) Due() bool {
	cfg := a.configSnapshot()
	if cfg.MinIntervalMinutes <= 0 {
		return false
	}
	if a.RunActive() {
		return false
	}
	interval := time.Duration(cfg.MinIntervalMinutes) * time.Minute
	return schedule.Due(a.runState.Snapshot(), interval, a.now())
}

// NextRunDelay reports how long the scheduler should wait before asking again.
//
// It returns 0 when a run is due now and a negative duration when periodic
// runs are disabled. A run that is still active reports a short retry delay.
func (a *App) NextRunDelay() time.Duration {
	cfg := a.configSnapshot()
	if cfg.MinIntervalMinutes <= 0 {
		return -1
	}
	if a.RunActive() {
		return 10 * time.Second
	}
	interval := time.Duration(cfg.MinIntervalMinutes) * time.Minute
	return schedule.Delay(a.runState.Snapshot(), interval, a.now())
}

// Run starts one periodic run for schedule.Loop.
func (a *App) Run() error {
	return a.RunAsync(false)
}

// markAttempt records the start of a run in the durable state file.
func (a *App) markAttempt() {
	if err := a.runState.Attempt(); err != nil {
		a.Log("run state: " + err.Error())
	}
}

// markFailure records a failed run so the scheduler backs off.
func (a *App) markFailure(runErr error) {
	if err := a.runState.Failure(runErr); err != nil {
		a.Log("run state: " + err.Error())
	}
}

// markSuccess records a completed run and clears the failure backoff.
func (a *App) markSuccess() {
	if err := a.runState.Success(); err != nil {
		a.Log("run state: " + err.Error())
	}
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
		Version:          a.version,
		DigestURL:        a.digestURL,
		LoadConfig:       func() (config.Config, error) { return a.configSnapshot(), nil },
		SaveConfig:       a.SaveConfig,
		SaveSetup:        a.SaveSetup,
		SecretStatus:     a.SecretStatus,
		MaskedAPIKey:     a.MaskedAPIKey,
		Models:           a.Models,
		Instructions:     a.Instructions,
		SaveInstructions: a.SaveInstructions,
		Contract:         prompt.Contract,
		Digest:           a.Digest,
		MarkRead:         a.MarkRead,
		MarkManyRead:     a.MarkManyRead,
		RunAsync:         a.RunAsync,
		RunActive:        a.RunActive,
		Selfcheck:        a.Selfcheck,
		Favicon:          web.FaviconSVG,
		CSS:              func() string { return web.CSS() },
		Now:              a.now,
		Location:         a.Location,
		Logger:           a.Log,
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

	if password, err := secrets.Password(cfg); err != nil {
		add("Пароль Gmail", false, err.Error())
	} else if password == "" {
		add("Пароль Gmail", false, "пустой пароль")
	} else {
		add("Пароль Gmail", true, "найден")
		if mailbox, err := a.dialMailbox(ctx); err != nil {
			add("IMAP", false, err.Error())
		} else {
			defer mailbox.Close()
			uidv, err := mailbox.SelectINBOX(ctx)
			if err != nil {
				add("IMAP", false, err.Error())
			} else {
				uids, err := mailbox.SearchUnseenSince(ctx, a.now().AddDate(0, 0, -7))
				if err != nil {
					add("IMAP", false, err.Error())
				} else {
					add("IMAP", true, fmt.Sprintf("вход выполнен, непрочитанных: %d, uidvalidity %s", len(uids), uidv))
				}
			}
		}
	}

	if key, err := secrets.APIKey(cfg); err != nil || key == "" {
		add("Ключ API", false, "нет файла или переменной")
	} else {
		add("Ключ API", true, "найден")
	}

	instructions, err := prompt.LoadInstructions(a.promptPath)
	if err != nil {
		add("Промпт", false, err.Error())
	} else {
		add("Промпт", strings.TrimSpace(instructions) != "", fmt.Sprintf("%d символов, формат закреплён в коде", len(instructions)))
	}

	if current, err := digest.LoadDigest(a.paths.DigestJSON); err != nil {
		add("Дайджест", false, "output/digest.json отсутствует или сломан")
	} else {
		add("Дайджест", true, fmt.Sprintf("писем %d, revision %d, complete %v", current.Total, current.Revision, current.Complete))
	}

	dbCount, dbErr := a.journal.Count(ctx)
	dbValidity, _ := a.journal.UIDValidity(ctx)
	if dbErr != nil {
		add("Журнал SQLite", false, dbErr.Error())
	} else {
		add("Журнал SQLite", true, fmt.Sprintf("%d обработанных, uidvalidity %s, файл %s", dbCount, dbValidity, filepath.Base(a.dbPath)))
	}

	probe := filepath.Join(filepath.Dir(a.paths.DigestJSON), ".write_test")
	if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
		add("Запись в output", false, err.Error())
	} else {
		_ = os.Remove(probe)
		add("Запись в output", true, filepath.Dir(a.paths.DigestJSON))
	}

	startup := filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs", "Startup", "MailLens.lnk")
	if runtime.GOOS != "windows" {
		add("Автозапуск", true, "не используется на этой платформе")
	} else if _, err := os.Stat(startup); err != nil { // #nosec G703 -- fixed Startup path
		add("Автозапуск", false, "ярлык не найден")
	} else {
		add("Автозапуск", true, startup)
	}

	if includeLLM {
		if key, err := secrets.APIKey(cfg); err == nil && key != "" {
			started := a.now()
			client := llm.New(llm.Options{
				BaseURL: cfg.LLM.BaseURL, APIKey: key, Model: cfg.LLM.Model,
				MaxTokens: cfg.LLM.MaxTokens, Timeout: 60 * time.Second,
			})
			result, callErr := client.Complete(ctx, "Ответь одним словом: работает")
			elapsed := int(a.now().Sub(started) / time.Millisecond)
			if callErr != nil {
				add("Модель", false, callErr.Error())
			} else {
				add("Модель", strings.TrimSpace(result.Content) != "", fmt.Sprintf("%s: %s (%d мс)", cfg.LLM.Model, strings.TrimSpace(result.Content), elapsed))
			}
		}
	}
	return checks
}
