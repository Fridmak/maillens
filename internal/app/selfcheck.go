package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Fridmak/maillens/internal/autostart"
	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/digest"
	"github.com/Fridmak/maillens/internal/httpapi"
	"github.com/Fridmak/maillens/internal/keystore"
	"github.com/Fridmak/maillens/internal/llm"
	"github.com/Fridmak/maillens/internal/prompt"
	"github.com/Fridmak/maillens/internal/secrets"
	"github.com/Fridmak/maillens/internal/timewindow"
)

// Selfcheck runs local diagnostics plus an IMAP connection check for every
// mailbox with a stored password. The model is contacted only when includeLLM
// is set.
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

	enabledAccounts := 0
	for _, account := range cfg.Accounts {
		if account.Enabled {
			enabledAccounts++
		}
	}
	activeAccount, hasActive := cfg.Active()
	accountsDetail := fmt.Sprintf("настроено %d из %d, включены %d",
		len(cfg.Accounts), config.MaxAccounts, enabledAccounts)
	if hasActive {
		accountsDetail += ", активна " + activeAccount.Email
	}
	add("Почты", len(cfg.Accounts) > 0, accountsDetail)

	for _, account := range cfg.Accounts {
		if !account.Enabled {
			continue
		}
		label := account.Email
		if account.PrivateMode {
			label += ", приватный режим"
		}
		password, err := a.mailboxPassword(account)
		switch {
		case errors.Is(err, keystore.ErrDecrypt):
			add("Пароль", false, label+": "+decryptFailureMessage)
		case err != nil:
			add("Пароль", false, label+": "+err.Error())
		case password == "":
			add("Пароль", false, label+": пустой пароль")
		default:
			add("Пароль", true, label+": найден")
			a.checkIMAP(ctx, account, add)
		}
	}

	provider, providerErr := a.resolvedProvider(cfg)
	apiKey := ""
	if providerErr != nil {
		add("Ключ API", false, providerErr.Error())
	} else {
		var keyErr error
		apiKey, keyErr = secrets.APIKeyFor(a.keys, provider)
		switch {
		case provider.Keyless:
			add("Ключ API", true, "не требуется для "+provider.Name)
		case errors.Is(keyErr, keystore.ErrDecrypt):
			add("Ключ API", false, provider.Name+": "+decryptFailureMessage)
		case keyErr != nil || strings.TrimSpace(apiKey) == "":
			add("Ключ API", false, provider.Name+": нет ключа")
		default:
			add("Ключ API", true, provider.Name+": найден")
		}
	}

	instructions, err := prompt.LoadInstructions(a.promptPath)
	if err != nil {
		add("Промпт", false, err.Error())
	} else {
		add("Промпт", strings.TrimSpace(instructions) != "", fmt.Sprintf("%d символов, формат закреплён в коде", len(instructions)))
	}

	active := a.activeRuntime()
	if active == nil || !hasActive {
		add("Активный аккаунт", false, "почта не настроена")
	} else {
		add("Активный аккаунт", true, activeAccount.Email)
		if current, err := digest.LoadDigest(active.paths.DigestJSON); err != nil {
			add("Дайджест", false, activeAccount.Email+": output/digest.json отсутствует или сломан")
		} else {
			add("Дайджест", true, fmt.Sprintf("%s: писем %d, revision %d, complete %v",
				activeAccount.Email, current.Total, current.Revision, current.Complete))
		}
	}

	if active != nil {
		dbCount, dbErr := active.journal.Count(ctx)
		dbValidity, _ := active.journal.UIDValidity(ctx)
		if dbErr != nil {
			add("Журнал SQLite", false, activeAccount.Email+": "+dbErr.Error())
		} else {
			add("Журнал SQLite", true, fmt.Sprintf("%s: %d обработанных, uidvalidity %s, файл %s",
				activeAccount.Email, dbCount, dbValidity, filepath.Base(active.dbPath)))
		}
	}

	outputDir := ""
	if active != nil {
		outputDir = filepath.Dir(active.paths.DigestJSON)
	}
	if outputDir == "" {
		add("Запись в output", false, "нет активного аккаунта")
	} else {
		probe, err := os.CreateTemp(outputDir, ".write_test-*")
		if err != nil {
			add("Запись в output", false, activeAccount.Email+": "+err.Error())
		} else {
			_, writeErr := probe.WriteString("ok")
			closeErr := probe.Close()
			_ = os.Remove(probe.Name())
			switch {
			case writeErr != nil:
				add("Запись в output", false, activeAccount.Email+": "+writeErr.Error())
			case closeErr != nil:
				add("Запись в output", false, activeAccount.Email+": "+closeErr.Error())
			default:
				add("Запись в output", true, activeAccount.Email+": "+outputDir)
			}
		}
	}

	status := autostart.Current()
	add("Автозапуск", status.Installed, status.Detail)

	if includeLLM {
		switch {
		case providerErr != nil:
			add("Модель", false, providerErr.Error())
		case strings.TrimSpace(apiKey) == "" && !provider.Keyless:
			add("Модель", false, "ключ API не задан")
		default:
			started := a.now()
			client := llm.New(llm.Options{
				BaseURL:       provider.BaseURL,
				APIKey:        apiKey,
				Model:         provider.Model,
				MaxTokens:     provider.MaxTokens,
				MaxTokensCap:  provider.MaxTokens,
				Timeout:       60 * time.Second,
				Keyless:       provider.Keyless,
				BeforeRequest: a.providerGuard(provider),
			})
			result, callErr := client.Complete(ctx, "Ответь одним словом: работает")
			elapsed := int(a.now().Sub(started) / time.Millisecond)
			if callErr != nil {
				if errors.Is(callErr, llm.ErrRateLimited) {
					if handler := a.rateLimitHandler(provider); handler != nil {
						handler()
					}
				}
				add("Модель", false, callErr.Error())
			} else {
				add("Модель", strings.TrimSpace(result.Content) != "", fmt.Sprintf("%s: %s (%d мс)", provider.Model, strings.TrimSpace(result.Content), elapsed))
			}
		}
	}
	return checks
}
