package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/digest"
	"github.com/Fridmak/maillens/internal/imap"
	"github.com/Fridmak/maillens/internal/journal/sqlite"
	"github.com/Fridmak/maillens/internal/platform"
	"github.com/Fridmak/maillens/internal/runstate"
	"github.com/Fridmak/maillens/internal/secrets"
	"github.com/Fridmak/maillens/internal/state"
)

// accountRuntime owns the files and services of one mailbox.
//
// mu serializes digest runs and read marks of this mailbox: both rewrite
// digest.json, and a run holding a stale snapshot must never overwrite a
// mark that landed meanwhile (or the other way around).
type accountRuntime struct {
	id       string
	paths    digest.Paths
	service  *digest.Service
	journal  *sqlite.Store
	dbPath   string
	lockPath string
	runState *runstate.Store
	mu       sync.Mutex
}

// tryLock takes the account serialization lock without waiting.
//
// Runs can take minutes against IMAP and the model, so both runs and marks
// report contention as busy instead of queueing behind each other. The
// returned function releases the lock.
func (r *accountRuntime) tryLock() (func(), bool) {
	if !r.mu.TryLock() {
		return nil, false
	}
	return r.mu.Unlock, true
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
	// Every early return must close the journal; otherwise a failure while
	// opening the second mailbox leaks the first one in the same process.
	opened := true
	defer func() {
		if opened {
			_ = journalStore.Close()
		}
	}()
	if err := a.importStateInto(context.Background(), journalStore, legacy); err != nil {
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
	opened = false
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

// AnyAccountReady reports whether at least one enabled mailbox has a password.
//
// The mobile scheduler uses it instead of looking only at the active mailbox:
// an incomplete active profile must not stop another enabled mailbox from
// running in the background. A decrypt error on one account does not hide a
// healthy account.
func (a *App) AnyAccountReady() bool {
	cfg := a.configSnapshot().Normalized()
	for _, account := range cfg.Accounts {
		if !account.Enabled {
			continue
		}
		password, err := a.mailboxPassword(account)
		if err == nil && strings.TrimSpace(password) != "" {
			return true
		}
	}
	return false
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

// Accounts returns the configured mailbox profiles.
//
// The result is a detached copy; editing it does not change the running
// configuration until a mutation is saved.
func (a *App) Accounts() []config.Account {
	return a.configSnapshot().Normalized().Accounts
}

// AddAccount appends a mailbox profile and opens its data files.
//
// The candidate config is validated and written before the password reaches
// the keystore; a later failure rolls the file back so it never references a
// value that was not stored. The mutation holds cfgMut from the snapshot to
// the write, so a concurrent provider or settings change is not lost.
func (a *App) AddAccount(email, host, password string, privateMode bool) (config.Account, error) {
	passwordValue := strings.TrimSpace(password)
	var account config.Account
	stored := false
	err := a.applyConfig(func(cfg *config.Config) error {
		if len(cfg.Accounts) >= config.MaxAccounts {
			return invalidInput(fmt.Errorf("app: не больше %d почт", config.MaxAccounts))
		}
		email = strings.TrimSpace(email)
		host = strings.TrimSpace(host)
		if host == "" {
			host = config.DefaultIMAPHost
		}
		account = config.Account{
			ID:          config.AccountID(email),
			Email:       email,
			IMAPHost:    host,
			PrivateMode: privateMode,
			Enabled:     true,
		}
		for _, existing := range cfg.Accounts {
			if existing.ID == account.ID || strings.EqualFold(existing.Email, email) {
				return invalidInput(fmt.Errorf("app: почта %q уже добавлена", email))
			}
		}
		if passwordValue != "" && a.keys == nil {
			return storageError(errors.New("app: key store is not open"))
		}
		cfg.Accounts = append(cfg.Accounts, account)
		cfg.ActiveAccount = account.ID
		return nil
	}, func(cfg config.Config) error {
		if passwordValue != "" {
			if err := a.keys.SetPassword(account.ID, passwordValue); err != nil {
				return storageError(fmt.Errorf("app: save password: %w", err))
			}
			stored = true
		}
		runtime, err := a.openAccount(account, false, a.customDial)
		if err != nil {
			if stored {
				_ = a.keys.DeletePassword(account.ID)
			}
			return storageError(err)
		}
		a.setRuntime(account.ID, runtime)
		return nil
	})
	if err != nil {
		return config.Account{}, err
	}
	return account, nil
}

// UpdateAccount changes the address, server or password of one mailbox.
//
// The config is written before the password; a password failure restores the
// previous file so the stored layout and the keystore stay in step. The whole
// change is applied to a fresh snapshot under cfgMut.
func (a *App) UpdateAccount(id, email, host, password string) error {
	passwordValue := strings.TrimSpace(password)
	legacyPasswordFile := ""
	err := a.applyConfig(func(cfg *config.Config) error {
		index := -1
		for i, account := range cfg.Accounts {
			if account.ID == id {
				index = i
				break
			}
		}
		if index < 0 {
			return invalidInput(fmt.Errorf("app: account %q is not configured", id))
		}
		if value := strings.TrimSpace(email); value != "" {
			for i, account := range cfg.Accounts {
				if i != index && strings.EqualFold(account.Email, value) {
					return invalidInput(fmt.Errorf("app: почта %q уже добавлена", value))
				}
			}
			cfg.Accounts[index].Email = value
		}
		if value := strings.TrimSpace(host); value != "" {
			cfg.Accounts[index].IMAPHost = value
		}
		if passwordValue != "" {
			if a.keys == nil {
				return storageError(errors.New("app: key store is not open"))
			}
			legacyPasswordFile = cfg.Accounts[index].PasswordFile
			cfg.Accounts[index].PasswordFile = ""
		}
		return nil
	}, func(cfg config.Config) error {
		if passwordValue == "" {
			return nil
		}
		if err := a.keys.SetPassword(id, passwordValue); err != nil {
			return storageError(fmt.Errorf("app: save password: %w", err))
		}
		return nil
	})
	if err != nil {
		return err
	}
	if legacyPasswordFile != "" {
		a.discardLegacyFile(legacyPasswordFile)
	}
	return nil
}

// RemoveAccount drops a mailbox profile from the config.
//
// Its files stay on disk: deleting a journal by accident would lose the
// processed history, and the user can add the mailbox again later. The config
// is written before the runtime and the key are released, so a failed save
// leaves a usable instance.
//
// Removal closes the run gate under runMu, then waits for an already running
// RunOnce. Run, RunAsync and RunStartup check the same gate, so no new digest
// can start while the journal is being closed. The journal is closed only
// after config.json no longer lists the mailbox and its runtime was removed.
func (a *App) RemoveAccount(id string) error {
	a.runMu.Lock()
	if a.shutdown {
		a.runMu.Unlock()
		return errors.New("app: closed")
	}
	if a.closing || a.runBusy || a.removing {
		a.runMu.Unlock()
		return errors.New("app: сбор уже идёт, попробуйте позже")
	}
	a.removing = true
	a.closing = true
	a.runMu.Unlock()
	defer a.reopenRunGate()
	a.runWG.Wait()

	return a.applyConfig(func(cfg *config.Config) error {
		if len(cfg.Accounts) <= 1 {
			return invalidInput(errors.New("app: нельзя удалить единственную почту"))
		}
		index := -1
		for i, account := range cfg.Accounts {
			if account.ID == id {
				index = i
				break
			}
		}
		if index < 0 {
			return invalidInput(fmt.Errorf("app: account %q is not configured", id))
		}
		cfg.Accounts = append(cfg.Accounts[:index], cfg.Accounts[index+1:]...)
		if cfg.ActiveAccount == id {
			cfg.ActiveAccount = cfg.Accounts[0].ID
		}
		return nil
	}, func(cfg config.Config) error {
		runtime := a.runtimeFor(id)
		if runtime == nil {
			return nil
		}
		a.deleteRuntime(id)
		if runtime.journal != nil {
			if err := runtime.journal.Close(); err != nil {
				a.Log("journal close: " + err.Error())
			}
		}
		if a.keys != nil {
			if err := a.keys.DeletePassword(id); err != nil {
				a.Log("key store: delete password: " + err.Error())
			}
		}
		return nil
	})
}

// reopenRunGate reopens the run gate after a removal unless Close has already
// begun. It must be called without runMu held.
func (a *App) reopenRunGate() {
	a.runMu.Lock()
	a.removing = false
	if !a.shutdown {
		a.closing = false
	}
	a.runMu.Unlock()
	a.Wake()
}

// RunActiveAccount reports whether a digest run is in progress for one
// mailbox. An empty id means the active mailbox; an unknown mailbox is idle.
//
// An account removal also reports busy: it closes the journal of the target
// mailbox, and a mark request must not reach that journal while it is being
// released.
func (a *App) RunActiveAccount(accountID string) bool {
	a.runMu.Lock()
	removing := a.removing
	a.runMu.Unlock()
	if removing {
		return true
	}
	runtime, err := a.runtimeForAccount(accountID)
	if err != nil {
		return false
	}
	return platform.Active(runtime.lockPath, runLockTTL)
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
	return a.applyConfig(func(cfg *config.Config) error {
		if _, ok := cfg.AccountByID(id); !ok {
			return invalidInput(fmt.Errorf("app: account %q is not configured", id))
		}
		if cfg.ActiveAccount == id {
			return nil
		}
		cfg.ActiveAccount = id
		return nil
	}, nil)
}
