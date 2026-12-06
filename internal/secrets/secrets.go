// Package secrets reads credentials from environment variables or files.
// Nothing is ever hardcoded: the repository only contains placeholders.
package secrets

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/llmprovider"
)

// ErrEmpty means neither the environment variable nor the file provided a value.
var ErrEmpty = errors.New("secrets: value is empty")

// KeyStore is the persistent per-provider key source.
//
// internal/keystore implements it. The interface keeps this package free of a
// database dependency and lets tests pass a small fake. A missing value must
// satisfy errors.Is(err, os.ErrNotExist); any other error means the stored
// value could not be read or decrypted and must not fall back to plaintext.
type KeyStore interface {
	Get(providerID string) (string, error)
}

// PasswordStore is the persistent per-account password source.
//
// A missing value follows the same rule as KeyStore: the error satisfies
// errors.Is(err, os.ErrNotExist). Every other error is a fail-closed condition
// and is returned to the caller unchanged.
type PasswordStore interface {
	GetPassword(accountID string) (string, error)
}

// Value returns the environment variable when set, otherwise the file content.
// Both sources are trimmed; an empty result returns ErrEmpty.
func Value(envName, filePath string) (string, error) {
	if envName != "" {
		if value := strings.TrimSpace(os.Getenv(envName)); value != "" {
			return value, nil
		}
	}
	if filePath == "" {
		return "", ErrEmpty
	}
	payload, err := os.ReadFile(filePath) // #nosec G304 -- secret file path from config
	if err != nil {
		return "", fmt.Errorf("secrets: read %s: %w", filePath, err)
	}
	value := strings.TrimSpace(string(payload))
	if value == "" {
		return "", ErrEmpty
	}
	return value, nil
}

// Password returns the app password of the active account.
func Password(cfg config.Config) (string, error) {
	account, ok := cfg.Active()
	if !ok {
		return "", ErrEmpty
	}
	if value := strings.TrimSpace(os.Getenv("GMAIL_APP_PASSWORD")); value != "" {
		return value, nil
	}
	return PasswordFor(account)
}

// PasswordFor returns the app password of one account from its legacy file.
//
// Only the account's own file is read: a shared environment variable would
// give every mailbox the same password.
//
// New callers use PasswordForStore so the encrypted keystore has priority.
// This wrapper remains for legacy installations and tests.
func PasswordFor(account config.Account) (string, error) {
	return Value("", account.PasswordFile)
}

// PasswordForStore returns the app password of one account.
//
// The encrypted keystore wins; a missing row falls back to the legacy file so
// an un-migrated installation keeps working. A decrypt or database error is
// returned instead of falling back, because the legacy file may hold a stale
// plaintext value and using it after a key loss would hide the problem. An
// empty stored value is ErrEmpty for the same reason.
func PasswordForStore(store PasswordStore, account config.Account) (string, error) {
	if store != nil {
		value, err := store.GetPassword(account.ID)
		switch {
		case err == nil:
			text := strings.TrimSpace(value)
			if text == "" {
				return "", ErrEmpty
			}
			return text, nil
		case errors.Is(err, os.ErrNotExist):
			// No encrypted value: use the legacy file below.
		default:
			return "", fmt.Errorf("secrets: password for %s: %w", account.ID, err)
		}
	}
	return PasswordFor(account)
}

// APIKeyFor returns the LLM key of one provider profile.
//
// The lookup order is the encrypted keystore, then the environment variable,
// then the legacy key file. Only a missing keystore row falls back: a decrypt
// or database error is returned as is, so a lost key fails closed instead of
// silently using a stale plaintext file. An empty result returns ErrEmpty. The
// value must never be logged or returned through the HTTP API.
func APIKeyFor(store KeyStore, provider llmprovider.Resolved) (string, error) {
	if store != nil {
		value, err := store.Get(provider.ID)
		switch {
		case err == nil:
			text := strings.TrimSpace(value)
			if text == "" {
				return "", ErrEmpty
			}
			return text, nil
		case errors.Is(err, os.ErrNotExist):
			// No encrypted value: use the environment or legacy file below.
		default:
			return "", fmt.Errorf("secrets: key for %s: %w", provider.ID, err)
		}
	}
	return Value(provider.APIKeyEnv, provider.APIKeyFile)
}

// APIKey returns the legacy key of the active provider.
//
// Deprecated: new callers use APIKeyFor so the SQLite keystore has priority.
// This wrapper stays for migration checks and tests that only exercise the
// environment and file sources.
func APIKey(cfg config.Config) (string, error) {
	cfg = cfg.Normalized()
	provider, err := llmprovider.Resolve(cfg.LLM.Active, cfg.LLM.Providers)
	if err != nil {
		return "", err
	}
	return Value(provider.APIKeyEnv, provider.APIKeyFile)
}

// Mask returns a display-safe form of a secret.
//
// Long values keep four leading and four trailing characters, medium values
// keep two and two, and short values are replaced by asterisks. The result is
// never the full secret, so it is safe to render in the local settings page.
// An empty value returns an empty string.
func Mask(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	runes := []rune(value)
	switch {
	case len(runes) >= 20:
		return string(runes[:4]) + "..." + string(runes[len(runes)-4:])
	case len(runes) >= 12:
		return string(runes[:2]) + "..." + string(runes[len(runes)-2:])
	default:
		return strings.Repeat("*", len(runes))
	}
}
