package app

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/llmprovider"
	"github.com/Fridmak/maillens/internal/prompt"
)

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
