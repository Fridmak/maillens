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
// database dependency and lets tests pass a small fake.
type KeyStore interface {
	Get(providerID string) (string, error)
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

// PasswordFor returns the app password of one account.
//
// Only the account's own file is read: a shared environment variable would
// give every mailbox the same password.
func PasswordFor(account config.Account) (string, error) {
	return Value("", account.PasswordFile)
}

// APIKeyFor returns the LLM key of one provider profile.
//
// The lookup order is the SQLite keystore, then the environment variable,
// then the legacy key file. An empty result returns ErrEmpty. The value must
// never be logged or returned through the HTTP API.
func APIKeyFor(store KeyStore, provider llmprovider.Resolved) (string, error) {
	if store != nil {
		if value, err := store.Get(provider.ID); err == nil {
			if text := strings.TrimSpace(value); text != "" {
				return text, nil
			}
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
