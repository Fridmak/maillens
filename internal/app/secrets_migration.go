package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/secrets"
)

// decryptFailureMessage is shown when a stored secret cannot be opened.
//
// It names the recovery action and never includes a value or a ciphertext.
const decryptFailureMessage = "не удалось расшифровать секрет, введите пароль или ключ заново"

// migrateSecrets moves legacy plaintext secrets into the encrypted keystore.
//
// It runs after the keystore is open and before any account starts, so no run
// can read an old file after the migration point. A password or key already in
// the keystore wins: the legacy reference is dropped without reading the file.
// Files inside the data directory are deleted; an external file is left in
// place because the user chose its location.
//
// A decrypt failure on an existing keystore row is logged and skipped. That
// leaves the old reference untouched (the value is not erased), while the
// lookup path refuses to use any plaintext fallback for that row. A read or
// encrypt failure during the first migration is returned, so the caller can
// stop instead of pretending the secret is protected.
//
// A missing or empty legacy file is not fatal: the deployment may already have
// lost it, or a hand-edited config may point at a path that was never created.
// The reference is cleared, no keystore row is written and the migration
// continues. Only a failure to read an existing non-empty file is fatal.
//
// APIKeyEnv has priority over APIKeyFile in secrets.APIKeyFor. When the
// environment variable is set, the legacy file is not imported at all: importing
// it into the keystore would make the keystore override the environment. The
// file reference is cleared and the environment source stays active.
func (a *App) migrateSecrets(cfg config.Config) (config.Config, bool, error) {
	if a.keys == nil {
		return cfg, false, errors.New("app: key store is not open")
	}
	cfg = cfg.Normalized()
	changed := false
	for index := range cfg.Accounts {
		account := &cfg.Accounts[index]
		path := strings.TrimSpace(account.PasswordFile)
		if path == "" {
			continue
		}
		stored, err := a.keys.GetPassword(account.ID)
		switch {
		case err == nil && strings.TrimSpace(stored) != "":
			account.PasswordFile = ""
			changed = true
			a.discardLegacyFile(path)
		case errors.Is(err, os.ErrNotExist) || err == nil:
			value, readErr := secrets.Value("", path)
			switch {
			case errors.Is(readErr, os.ErrNotExist):
				// Nothing to migrate; the runtime will use the environment or
				// report that the password is not set.
				account.PasswordFile = ""
				changed = true
			case errors.Is(readErr, secrets.ErrEmpty):
				// An empty file is not a secret. Drop the reference and clean
				// up the empty file when it lives under the data directory.
				account.PasswordFile = ""
				changed = true
				a.discardLegacyFile(path)
			case readErr != nil:
				return cfg, changed, fmt.Errorf("app: migrate password for %s: %w", account.Email, readErr)
			default:
				if err := a.keys.SetPassword(account.ID, value); err != nil {
					return cfg, changed, fmt.Errorf("app: migrate password for %s: %w", account.Email, err)
				}
				account.PasswordFile = ""
				changed = true
				a.discardLegacyFile(path)
			}
		default:
			a.Log("secrets: cannot decrypt the stored password for " + account.Email + "; " + decryptFailureMessage)
		}
	}

	internalFiles := make(map[string]bool)
	for index := range cfg.LLM.Providers {
		profile := &cfg.LLM.Providers[index]
		path := strings.TrimSpace(profile.APIKeyFile)
		if path == "" {
			continue
		}
		stored, err := a.keys.Get(profile.ID)
		switch {
		case err == nil && strings.TrimSpace(stored) != "":
			profile.APIKeyFile = ""
			changed = true
			if a.withinDataDir(path) {
				internalFiles[path] = true
			}
		case errors.Is(err, os.ErrNotExist) || err == nil:
			envValue := ""
			if name := strings.TrimSpace(profile.APIKeyEnv); name != "" {
				envValue = strings.TrimSpace(os.Getenv(name))
			}
			if envValue != "" {
				// The environment variable has a real value and priority over
				// the legacy file. Do not import the file: that would make the
				// keystore override the environment. An external file stays
				// where the user put it; an internal file is redundant.
				profile.APIKeyFile = ""
				changed = true
				if a.withinDataDir(path) {
					internalFiles[path] = true
				}
				continue
			}
			// APIKeyEnv only names a variable. When that variable is unset, the
			// legacy file is the actual source and must be imported rather than
			// discarded with the reference.
			value, readErr := secrets.Value("", path)
			switch {
			case errors.Is(readErr, os.ErrNotExist):
				// Nothing to migrate; the key is simply absent.
				profile.APIKeyFile = ""
				changed = true
			case errors.Is(readErr, secrets.ErrEmpty):
				// An empty file is not a key. Drop the reference and clean up
				// the empty file when it lives under the data directory.
				profile.APIKeyFile = ""
				changed = true
				if a.withinDataDir(path) {
					internalFiles[path] = true
				}
			case readErr != nil:
				return cfg, changed, fmt.Errorf("app: migrate API key for %s: %w", profile.ID, readErr)
			default:
				if err := a.keys.Set(profile.ID, value); err != nil {
					return cfg, changed, fmt.Errorf("app: migrate API key for %s: %w", profile.ID, err)
				}
				profile.APIKeyFile = ""
				changed = true
				if a.withinDataDir(path) {
					internalFiles[path] = true
				}
			}
		default:
			a.Log("secrets: cannot decrypt the stored API key for " + profile.ID + "; " + decryptFailureMessage)
		}
	}
	for path := range internalFiles {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			a.Log("secrets: remove migrated key file: " + err.Error())
		}
	}
	return cfg, changed, nil
}

// discardLegacyFile removes a migrated password file only when it lives under
// the data directory.
//
// An external file is the user's choice and is never deleted. A delete failure
// is logged, not fatal: the value is already encrypted and the config no longer
// references the file.
func (a *App) discardLegacyFile(path string) {
	if !a.withinDataDir(path) {
		return
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		a.Log("secrets: remove migrated password file: " + err.Error())
	}
}

// withinDataDir reports whether path resolves inside the data directory.
func (a *App) withinDataDir(path string) bool {
	dir, err := filepath.Abs(a.dataDir)
	if err != nil {
		return false
	}
	target, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	relative, err := filepath.Rel(dir, target)
	if err != nil {
		return false
	}
	return relative != ".." &&
		!strings.HasPrefix(relative, ".."+string(filepath.Separator)) &&
		!filepath.IsAbs(relative)
}
