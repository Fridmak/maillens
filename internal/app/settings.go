package app

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/httpapi"
	"github.com/Fridmak/maillens/internal/prompt"
)

// statusError marks a mutation failure with the HTTP status class it belongs
// to.
//
// The wrapped error keeps its original message so logs and the settings page
// stay readable, while errors.Is reports httpapi.ErrInvalidInput or
// httpapi.ErrStorage without leaking the transport into every caller.
type statusError struct {
	class error
	err   error
}

// Error returns the original message.
func (e *statusError) Error() string { return e.err.Error() }

// Unwrap exposes the original error to errors.Is and errors.As.
func (e *statusError) Unwrap() error { return e.err }

// Is reports the status class of the failure.
func (e *statusError) Is(target error) bool { return target == e.class }

// invalidInput marks a rejected configuration value.
func invalidInput(err error) error {
	return &statusError{class: httpapi.ErrInvalidInput, err: err}
}

// storageError marks a failed config, keystore or data-file write.
func storageError(err error) error {
	return &statusError{class: httpapi.ErrStorage, err: err}
}

// MutateConfig applies mutate to a detached copy of the current configuration
// and persists the result atomically.
//
// The whole cycle runs while cfgMut is held: the snapshot cannot go stale
// between loading and saving, so a concurrent AddProvider or SetActiveAccount
// either becomes part of the copy or waits for this mutation. The callback
// receives its own copy, so a rejected change cannot modify the running
// application. Validation and the file write happen after the callback; when
// either fails, the file and the in-memory snapshot keep their previous
// values.
func (a *App) MutateConfig(mutate func(*config.Config) error) error {
	return a.applyConfig(mutate, nil)
}

// applyConfig is the single locked path for config changes.
//
// after runs only after the candidate file was written, so side effects such
// as secret writes and account files never become visible together with a
// config.json that rejects them. An error from after restores the previous
// file and leaves the in-memory snapshot untouched.
func (a *App) applyConfig(mutate func(*config.Config) error, after func(config.Config) error) error {
	a.cfgMut.Lock()
	defer a.cfgMut.Unlock()

	previous := a.configSnapshot().Normalized()
	candidate := previous
	if err := mutate(&candidate); err != nil {
		return err
	}
	candidate = candidate.Normalized()
	if err := candidate.Validate(); err != nil {
		return invalidInput(err)
	}
	if err := config.Save(a.cfgPath, candidate); err != nil {
		return storageError(fmt.Errorf("app: save config: %w", err))
	}
	if after != nil {
		if err := after(candidate); err != nil {
			a.restoreConfig(previous)
			return err
		}
	}
	a.storeConfig(candidate)
	return nil
}

// storeConfig publishes a validated config snapshot and wakes the scheduler.
//
// The snapshot is normalized again so the stored value owns fresh slices even
// when a caller keeps editing the value it passed in.
func (a *App) storeConfig(cfg config.Config) {
	cfg = cfg.Normalized()
	a.cfgMu.Lock()
	a.cfg = cfg
	a.activeID = cfg.ActiveAccount
	a.cfgMu.Unlock()
	a.Wake()
}

// SaveConfig validates and persists the configuration.
//
// The stored snapshot is a normalized copy: later edits of cfg cannot change
// the running application. A validation or write failure leaves both the file
// and the in-memory snapshot as they were.
func (a *App) SaveConfig(cfg config.Config) error {
	return a.applyConfig(func(current *config.Config) error {
		*current = cfg
		return nil
	}, nil)
}

// SaveSettings applies mutate to the live configuration while holding the
// mutation lock, then stores the optional secrets.
//
// The callback sees the latest snapshot, so a settings form cannot overwrite a
// provider or account change made while the request was in flight. Validation
// runs before anything is written. The Gmail password and the provider key are
// sealed in the local SQLite keystore (secrets.db); config.json keeps neither a
// value nor a file path. Empty values keep the current password and key. A
// secret write failure restores the previous file and secrets, so the stored
// layout never points at a value that was not saved.
func (a *App) SaveSettings(mutate func(*config.Config) error, password, apiKey string) error {
	passwordValue := strings.TrimSpace(password)
	apiKeyValue := strings.TrimSpace(apiKey)
	legacyPasswordFile := ""

	err := a.applyConfig(func(candidate *config.Config) error {
		if err := mutate(candidate); err != nil {
			return err
		}
		if passwordValue != "" {
			if _, ok := candidate.Active(); !ok {
				return invalidInput(errors.New("app: no mail account configured"))
			}
			if a.keys == nil {
				return storageError(errors.New("app: key store is not open"))
			}
			for i := range candidate.Accounts {
				if candidate.Accounts[i].ID == candidate.ActiveAccount {
					legacyPasswordFile = candidate.Accounts[i].PasswordFile
					candidate.Accounts[i].PasswordFile = ""
				}
			}
		}
		if apiKeyValue != "" {
			if a.keys == nil {
				return storageError(errors.New("app: key store is not open"))
			}
			for i := range candidate.LLM.Providers {
				if candidate.LLM.Providers[i].ID == candidate.LLM.Active {
					// The SQLite key wins over the old sources; drop the stale
					// references so the stored value is the only key used.
					candidate.LLM.Providers[i].APIKeyEnv = ""
					candidate.LLM.Providers[i].APIKeyFile = ""
				}
			}
		}
		return nil
	}, func(candidate config.Config) error {
		return a.writeSetupSecrets(candidate, passwordValue, apiKeyValue)
	})
	if err != nil {
		return err
	}
	if legacyPasswordFile != "" {
		a.discardLegacyFile(legacyPasswordFile)
	}
	return nil
}

// writeSetupSecrets stores the optional setup secrets after the config file
// was written.
//
// It must be called while cfgMut is held. A failure restores every value
// written so far and leaves the caller to restore the config file.
func (a *App) writeSetupSecrets(cfg config.Config, password, apiKey string) error {
	account, ok := cfg.Active()
	if !ok {
		return invalidInput(errors.New("app: no mail account configured"))
	}
	var rollback []func()
	fail := func(cause error) error {
		for index := len(rollback) - 1; index >= 0; index-- {
			rollback[index]()
		}
		return cause
	}
	if password != "" {
		oldPassword, oldErr := a.keys.GetPassword(account.ID)
		if err := a.keys.SetPassword(account.ID, password); err != nil {
			return storageError(fmt.Errorf("app: save password: %w", err))
		}
		rollback = append(rollback, func() {
			if oldErr == nil {
				_ = a.keys.SetPassword(account.ID, oldPassword)
				return
			}
			_ = a.keys.DeletePassword(account.ID)
		})
	}
	if apiKey != "" {
		providerID := cfg.LLM.Active
		oldKey, oldErr := a.keys.Get(providerID)
		if err := a.saveProviderKey(providerID, apiKey); err != nil {
			return fail(err)
		}
		rollback = append(rollback, func() {
			if oldErr == nil {
				_ = a.keys.Set(providerID, oldKey)
				return
			}
			_ = a.keys.Delete(providerID)
		})
	}
	if a.runtimeFor(account.ID) == nil {
		runtime, err := a.openAccount(account, false, a.customDial)
		if err != nil {
			return fail(storageError(err))
		}
		a.setRuntime(account.ID, runtime)
	}
	return nil
}

// SaveSetup replaces the whole configuration and stores the optional secrets.
//
// It is a compatibility wrapper around SaveSettings for callers that already
// hold a complete config snapshot.
func (a *App) SaveSetup(cfg config.Config, password, apiKey string) error {
	return a.SaveSettings(func(current *config.Config) error {
		*current = cfg
		return nil
	}, password, apiKey)
}

// Instructions returns the editable prompt instruction.
func (a *App) Instructions() (string, error) {
	return prompt.LoadInstructions(a.promptPath)
}

// SaveInstructions stores the editable prompt instruction.
//
// The prompt is a config input read at the start of every run, so the same
// mutation lock serialises it with the other settings writes.
func (a *App) SaveInstructions(text string) error {
	a.cfgMut.Lock()
	defer a.cfgMut.Unlock()
	return prompt.SaveInstructions(a.promptPath, text)
}

// Contract returns the fixed answer format.
func (a *App) Contract() string { return prompt.Contract }
