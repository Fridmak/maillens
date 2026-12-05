// Package secrets reads credentials from environment variables or files.
// Nothing is ever hardcoded: the repository only contains placeholders.
package secrets

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/Fridmak/maillens/internal/config"
)

// ErrEmpty means neither the environment variable nor the file provided a value.
var ErrEmpty = errors.New("secrets: value is empty")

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
	payload, err := os.ReadFile(filePath)
	if err != nil {
		return "", fmt.Errorf("secrets: read %s: %w", filePath, err)
	}
	value := strings.TrimSpace(string(payload))
	if value == "" {
		return "", ErrEmpty
	}
	return value, nil
}

// Password returns the Gmail app password.
func Password(cfg config.Config) (string, error) {
	return Value("GMAIL_APP_PASSWORD", cfg.PasswordFile)
}

// APIKey returns the LLM API key.
func APIKey(cfg config.Config) (string, error) {
	return Value(cfg.LLM.APIKeyEnv, cfg.LLM.APIKeyFile)
}
