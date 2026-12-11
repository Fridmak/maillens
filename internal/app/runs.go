package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/digest"
	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/platform"
	"github.com/Fridmak/maillens/internal/schedule"
	"github.com/Fridmak/maillens/internal/timewindow"
)

// RunActive reports whether a digest run is in progress for the active account.
func (a *App) RunActive() bool {
	active := a.activeRuntime()
	if active == nil {
		return false
	}
	return platform.Active(active.lockPath, runLockTTL)
}

// Digest returns the current digest of the active account with the explicit
// cutoff applied to the visible cards.
func (a *App) Digest() (domain.Digest, error) {
	current, _, err := a.DigestWithAccount()
	return current, err
}

// DigestWithAccount returns the digest together with the mailbox it was read
// from. Both come from one activeRuntime call, so the page label cannot
// disagree with the cards after a concurrent switch.
//
// The visible cards follow digest.VisibleItems: days_back limits only which
// messages a run fetches, so already collected cards stay until the user marks
// them as read, while an explicit cutoff_date hides older cards.
func (a *App) DigestWithAccount() (domain.Digest, string, error) {
	active := a.activeRuntime()
	if active == nil {
		return domain.Digest{}, "", nil
	}
	current, err := digest.LoadDigest(active.paths.DigestJSON)
	if errors.Is(err, os.ErrNotExist) {
		return domain.Digest{AccountID: active.id, AccountEmail: a.accountEmail(active.id)}, active.id, nil
	}
	if err != nil {
		return domain.Digest{}, active.id, err
	}
	cutoff := strings.TrimSpace(a.configSnapshot().CutoffDate)
	window, err := a.Window()
	if err != nil {
		return domain.Digest{}, active.id, err
	}
	items := digest.VisibleItems(current.Items, window)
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
	current.AccountID = active.id
	current.AccountEmail = a.accountEmail(active.id)
	digest.FillSearchQueries(&current)
	return current, active.id, nil
}

// accountEmail returns the configured address of one mailbox, or empty when
// the account is unknown.
func (a *App) accountEmail(accountID string) string {
	account, ok := a.configSnapshot().AccountByID(accountID)
	if !ok {
		return ""
	}
	return account.Email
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

// runtimeForAccount returns the runtime of the requested mailbox.
//
// An empty accountID means the active mailbox, which keeps older callers and
// the digest page working without knowing the id. An unknown id is reported as
// domain.ErrAccountNotFound so the transport can answer 404 without importing
// the account layout.
func (a *App) runtimeForAccount(accountID string) (*accountRuntime, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		active := a.activeRuntime()
		if active == nil {
			return nil, errors.New("app: no mail account configured")
		}
		return active, nil
	}
	runtime := a.runtimeFor(accountID)
	if runtime == nil {
		return nil, fmt.Errorf("%w: %s", domain.ErrAccountNotFound, accountID)
	}
	return runtime, nil
}

// beginMark serializes one mark operation against the runs and marks of the
// same account and registers it with Close.
//
// Contention is reported as busy instead of queueing: a run can hold the
// account for minutes, and the page already treats busy as a retryable
// conflict. The returned function unregisters the mark and releases the
// account lock.
func (a *App) beginMark(runtime *accountRuntime) (func(), error) {
	unlock, ok := runtime.tryLock()
	if !ok {
		return nil, domain.ErrBusy
	}
	a.runMu.Lock()
	if a.closing || a.shutdown {
		a.runMu.Unlock()
		unlock()
		return nil, errors.New("app: closed")
	}
	a.markWG.Add(1)
	a.runMu.Unlock()
	return func() {
		a.markWG.Done()
		unlock()
	}, nil
}

// MarkRead moves one card of the selected account into its processed journal.
//
// An empty accountID means the active mailbox. The card is marked through the
// same path as MarkManyRead, so the revision, window and empty-digest rules
// stay identical.
func (a *App) MarkRead(ctx context.Context, accountID, uid string) (digest.MarkResult, error) {
	runtime, err := a.runtimeForAccount(accountID)
	if err != nil {
		return digest.MarkResult{}, err
	}
	window, err := a.Window()
	if err != nil {
		return digest.MarkResult{}, err
	}
	done, err := a.beginMark(runtime)
	if err != nil {
		return digest.MarkResult{}, err
	}
	defer done()
	return runtime.service.MarkRead(ctx, runtime.paths, digest.MarkRequest{
		UIDs:   []string{uid},
		Window: window,
	}, a.historyLimit)
}

// MarkManyRead moves the selected cards of the selected account into its
// processed journal.
//
// An empty accountID means the active mailbox. The selection comes from the
// page and is intersected with the visible cards and the current time window,
// so a stale page cannot hide mail the user did not see.
func (a *App) MarkManyRead(ctx context.Context, accountID string, req digest.MarkRequest) (digest.MarkResult, error) {
	runtime, err := a.runtimeForAccount(accountID)
	if err != nil {
		return digest.MarkResult{}, err
	}
	window, err := a.Window()
	if err != nil {
		return digest.MarkResult{}, err
	}
	req.Window = window
	done, err := a.beginMark(runtime)
	if err != nil {
		return digest.MarkResult{}, err
	}
	defer done()
	return runtime.service.MarkManyRead(ctx, runtime.paths, req, a.historyLimit)
}

// RunOnce performs one digest run of the active account.
//
// The run is registered with Close before it touches the journal, so a caller
// that starts it in another goroutine cannot have SQLite or the keystore
// closed underneath it.
func (a *App) RunOnce(ctx context.Context, dryRun, force bool) (digest.Result, error) {
	active := a.activeRuntime()
	if active == nil {
		return digest.Result{}, errors.New("app: no mail account configured")
	}
	a.runMu.Lock()
	if a.closing {
		a.runMu.Unlock()
		return digest.Result{}, errors.New("app: closed")
	}
	a.runWG.Add(1)
	a.runMu.Unlock()
	defer a.runWG.Done()
	return a.runRuntime(ctx, active, a.configSnapshot(), dryRun, force)
}

// runRuntime performs one digest run for a single account with its own model.
func (a *App) runRuntime(ctx context.Context, runtime *accountRuntime, cfg config.Config, dryRun, force bool) (digest.Result, error) {
	return a.runRuntimeWithModel(ctx, runtime, cfg, dryRun, force, nil)
}

// runRuntimeWithModel performs one digest run for a single account.
//
// The whole run is serialized against marks of the same account through the
// runtime lock; contention is reported as busy instead of queueing. A
// non-nil sharedModel is reused across accounts in one scheduler pass. Its
// client keeps the provider pacing and the free-provider guard shared, so the
// 45-second pause and a 429 cooldown do not reset for every mailbox.
func (a *App) runRuntimeWithModel(ctx context.Context, runtime *accountRuntime, cfg config.Config, dryRun, force bool, sharedModel digest.Model) (digest.Result, error) {
	unlock, ok := runtime.tryLock()
	if !ok {
		return digest.Result{}, domain.ErrBusy
	}
	defer unlock()
	interval := time.Duration(cfg.MinIntervalMinutes) * time.Minute
	if !force && interval > 0 && !schedule.Due(runtime.runState.Snapshot(), interval, a.now()) {
		return digest.Result{}, ErrTooSoon
	}
	lock, err := platform.Acquire(runtime.lockPath, runLockTTL)
	if err != nil {
		if platform.Active(runtime.lockPath, runLockTTL) {
			return digest.Result{}, domain.ErrBusy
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
	if sharedModel != nil {
		deps.Model = sharedModel
	} else if a.customModel != nil {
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
		Notify:       cfg.NotifyImportance,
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
		return domain.ErrBusy
	}
	a.runBusy = true
	a.pendingForce = false
	a.runWG.Add(1)
	a.runMu.Unlock()

	go func() {
		defer a.runWG.Done()
		defer a.finishRun()
		ctx, cancel := context.WithTimeout(a.runCtx, 30*time.Minute)
		defer cancel()
		if _, err := a.runRuntime(ctx, active, cfg, false, force); err != nil &&
			!errors.Is(err, ErrTooSoon) &&
			!errors.Is(err, domain.ErrBusy) &&
			!errors.Is(err, context.Canceled) {
			a.Log(fmt.Sprintf("background run: %v", err))
			title := "MailLens: ошибка сбора"
			if account, ok := cfg.AccountByID(active.id); ok {
				title = failureTitle(account.Email)
			}
			_ = a.notifier.Notify(title, truncateRunes(err.Error(), 160), a.digestURLFor(active.id))
		}
	}()
	return nil
}

// finishRun clears the busy flag and starts a run that was requested while
// the previous one was active.
//
// It is called from the run goroutine after the journal work is complete, so
// Close never sees a cleared flag before the run has finished.
func (a *App) finishRun() {
	a.runMu.Lock()
	a.runBusy = false
	pending := a.pendingForce && !a.closing
	a.pendingForce = false
	a.runMu.Unlock()
	a.Wake()
	if pending {
		_ = a.RunAsync(true)
	}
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

// NextRunDelayFor reports the wait before one account is due.
//
// It returns 0 when the account is due now, a negative duration when periodic
// runs are disabled, and 10 seconds while a run is active. An unknown or
// disabled account also yields a negative duration. A run lock held by another
// process raises the wait to the lock's remaining life (capped at one minute)
// instead of reporting an immediate run.
func (a *App) NextRunDelayFor(accountID string) time.Duration {
	cfg := a.configSnapshot()
	if cfg.MinIntervalMinutes <= 0 {
		return -1
	}
	if account, ok := cfg.AccountByID(accountID); !ok || !account.Enabled {
		return -1
	}
	a.runMu.Lock()
	busy := a.runBusy
	a.runMu.Unlock()
	if busy {
		return 10 * time.Second
	}
	runtime := a.runtimeFor(accountID)
	if runtime == nil {
		return -1
	}
	interval := time.Duration(cfg.MinIntervalMinutes) * time.Minute
	return raiseDelay(schedule.Delay(runtime.runState.Snapshot(), interval, a.now()), runtime.lockPath)
}

// NextRunDelay reports the shortest wait before any account is due.
//
// It returns 0 when a run is due now and a negative duration when periodic
// runs are disabled. A run that is still active reports a short retry delay.
// A run lock held by another process raises the per-account wait to the lock's
// remaining life, so the periodic loop does not try to start a busy run every
// second.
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
		delay := raiseDelay(schedule.Delay(runtime.runState.Snapshot(), interval, a.now()), runtime.lockPath)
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
// writes predictable and never sends several prompts at once. The pass is
// registered with Close before it touches a journal.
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
	a.runWG.Add(1)
	a.runMu.Unlock()
	defer a.runWG.Done()
	defer a.finishRun()

	a.runDueAccounts(cfg)
	return nil
}

// RunStartup performs the startup pass in the background.
//
// It claims the same busy flag and wait group as RunAsync and Run before it
// returns, so the periodic loop cannot start a second digest while the startup
// pass is still running. Accounts still run one after another inside the pass.
//
// It returns domain.ErrBusy when another pass already holds the gate and an
// error wrapping "app: closed" when the application is shutting down. A
// non-positive interval still performs the one startup pass; it disables only
// the periodic loop.
func (a *App) RunStartup() error {
	cfg := a.configSnapshot()
	a.runMu.Lock()
	if a.closing {
		a.runMu.Unlock()
		return errors.New("app: closed")
	}
	if a.runBusy {
		a.runMu.Unlock()
		return domain.ErrBusy
	}
	a.runBusy = true
	a.runWG.Add(1)
	a.runMu.Unlock()

	go func() {
		defer a.runWG.Done()
		defer a.finishRun()
		a.runDueAccounts(cfg)
	}()
	return nil
}

// runDueAccounts performs one sequential pass over the enabled accounts.
//
// The caller must hold the busy flag; it clears the flag through finishRun
// after this method returns.
func (a *App) runDueAccounts(cfg config.Config) {
	interval := time.Duration(cfg.MinIntervalMinutes) * time.Minute
	sharedModel := a.modelFor(cfg)
	for _, account := range cfg.Accounts {
		if !account.Enabled {
			continue
		}
		runtime := a.runtimeFor(account.ID)
		if runtime == nil {
			continue
		}
		if interval > 0 && !schedule.Due(runtime.runState.Snapshot(), interval, a.now()) {
			continue
		}
		ctx, cancel := context.WithTimeout(a.runCtx, 30*time.Minute)
		_, err := a.runRuntimeWithModel(ctx, runtime, cfg, false, false, sharedModel)
		cancel()
		if err != nil && !errors.Is(err, ErrTooSoon) &&
			!errors.Is(err, domain.ErrBusy) && !errors.Is(err, context.Canceled) {
			a.Log(fmt.Sprintf("background run %s: %v", account.Email, err))
			_ = a.notifier.Notify(
				failureTitle(account.Email),
				truncateRunes(err.Error(), 140),
				a.digestURLFor(account.ID),
			)
		}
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
