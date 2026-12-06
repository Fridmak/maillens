// Package httpapi serves the local MailLens UI and JSON API.
package httpapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/digest"
	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/llm"
	"github.com/Fridmak/maillens/internal/update"
	"github.com/Fridmak/maillens/internal/web"
)

// ErrBusy means a digest run already holds the lock.
var ErrBusy = errors.New("httpapi: digest run is active")

const (
	// sessionCookie carries the mobile session token after the first load.
	sessionCookie = "maillens_session"
	// tokenHeader bootstraps the session from the Android WebView.
	tokenHeader = "X-Maillens-Token" // #nosec G101 -- HTTP header name, not a secret
)

// Check is one diagnostic row shown on the check page.
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// Deps is the set of callbacks the server needs. They are injected so the
// transport layer stays free of IMAP, LLM and file layout details.
type Deps struct {
	Version          string
	UpdateCheck      func(ctx context.Context) (update.Result, error)
	LoadConfig       func() (config.Config, error)
	SaveConfig       func(config.Config) error
	SaveSetup        func(config.Config, string, string) error
	SecretStatus     func() (passwordSet, apiKeySet bool)
	SecretStatusFor  func(accountID string) (passwordSet, apiKeySet bool)
	AddAccount       func(email, host, password string, privateMode bool) (config.Account, error)
	UpdateAccount    func(id, email, host, password string) error
	RemoveAccount    func(id string) error
	SetActiveAccount func(id string) error
	MaskedAPIKey     func() string
	Models           func(ctx context.Context) ([]string, error)
	Instructions     func() (string, error)
	SaveInstructions func(text string) error
	Contract         string
	Digest           func() (domain.Digest, error)
	// DigestWithAccount returns the digest together with the mailbox it was
	// built for, so the page label and the cards cannot drift apart.
	DigestWithAccount func() (domain.Digest, string, error)
	MarkRead          func(uid string) (digest.MarkResult, error)
	MarkManyRead      func(uids []string, revision int) (digest.MarkResult, error)
	RunAsync          func(force bool) error
	RunActive         func() bool
	Selfcheck         func(ctx context.Context, includeLLM bool) []Check
	Favicon           func() []byte
	CSS               func() string
	Now               func() time.Time
	Location          func() *time.Location
	Logger            func(line string)
}

// Server is the local HTTP server.
type Server struct {
	deps        Deps
	lastRefresh time.Time
	mu          sync.Mutex
	port        int
	token       string
	httpMu      sync.Mutex
	httpServer  *http.Server
}

// New builds a server with the given dependencies.
func New(deps Deps) *Server {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Location == nil {
		deps.Location = func() *time.Location { return time.Local }
	}
	if deps.Version == "" {
		deps.Version = "1.0"
	}
	return &Server{deps: deps}
}

// Port returns the port the server listens on after Start.
func (s *Server) Port() int { return s.port }

// Listen starts the server on 127.0.0.1:port and returns the listener.
func (s *Server) Listen(port int) (net.Listener, error) {
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return nil, fmt.Errorf("httpapi: listen %d: %w", port, err)
	}
	s.port = portFromAddr(listener.Addr().String())
	return listener, nil
}

// Serve serves requests until the listener is closed.
func (s *Server) Serve(listener net.Listener) error {
	server := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	s.httpMu.Lock()
	s.httpServer = server
	s.httpMu.Unlock()
	err := server.Serve(listener)
	s.httpMu.Lock()
	if s.httpServer == server {
		s.httpServer = nil
	}
	s.httpMu.Unlock()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Close stops the HTTP server and waits for active handlers.
//
// Waiting matters on Android: the activity closes the server while a request
// may still write the access log, and the data directory must be quiet before
// the process releases it.
func (s *Server) Close() error {
	s.httpMu.Lock()
	server := s.httpServer
	s.httpMu.Unlock()
	if server == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		return fmt.Errorf("httpapi: shutdown: %w", err)
	}
	return nil
}

// SetToken enables a session token check for every route.
//
// The mobile app runs the server on loopback, where any other app on the
// device could otherwise read the digest. The WebView sends the token in the
// X-Maillens-Token header on the first load; the server answers with an
// HttpOnly session cookie so later asset and API requests pass without the
// token in a URL or a log. An empty token disables the check, which keeps the
// desktop server unchanged.
func (s *Server) SetToken(token string) {
	s.token = token
}

// Handler returns the router, which is also convenient for httptest.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /open/{id}", s.handleOpenAccount)
	mux.HandleFunc("GET /settings", s.handleSettings)
	mux.HandleFunc("POST /settings", s.handleSettingsSwitch)
	mux.HandleFunc("GET /check", s.handleCheck)
	mux.HandleFunc("GET /help/mail-password", s.handleHelpPassword)
	mux.HandleFunc("GET /api/digest", s.handleDigest)
	mux.HandleFunc("GET /api/settings", s.handleGetSettings)
	mux.HandleFunc("POST /api/settings", s.handleSaveSettings)
	mux.HandleFunc("POST /api/account/select", s.handleAccountSelect)
	mux.HandleFunc("POST /api/account/add", s.handleAccountAdd)
	mux.HandleFunc("POST /api/account/remove", s.handleAccountRemove)
	mux.HandleFunc("GET /api/accounts", s.handleAccounts)
	mux.HandleFunc("GET /api/models", s.handleModels)
	mux.HandleFunc("GET /api/update", s.handleUpdate)
	mux.HandleFunc("GET /api/prompt", s.handleGetPrompt)
	mux.HandleFunc("POST /api/prompt", s.handleSavePrompt)
	mux.HandleFunc("POST /api/mark", s.handleMark)
	mux.HandleFunc("POST /api/mark-all", s.handleMarkAll)
	mux.HandleFunc("POST /api/refresh", s.handleRefresh)
	mux.HandleFunc("POST /api/selfcheck", s.handleSelfcheck)
	mux.HandleFunc("GET /assets/digest.css", s.handleCSS)
	mux.HandleFunc("GET /assets/icon-192.png", s.handleIcon)
	mux.HandleFunc("GET /assets/icon-512.png", s.handleIcon)
	mux.HandleFunc("GET /assets/icon-maskable-512.png", s.handleIcon)
	mux.HandleFunc("GET /manifest.webmanifest", s.handleManifest)
	mux.HandleFunc("GET /sw.js", s.handleServiceWorker)
	mux.HandleFunc("GET /favicon.ico", s.handleFavicon)
	mux.HandleFunc("GET /favicon.svg", s.handleFavicon)
	mux.HandleFunc("GET /health", s.handleHealth)
	return s.withSecurity(s.withToken(s.withLocalGuard(s.withLogging(mux))))
}

// withToken requires the session cookie or the bootstrap header when a token
// is configured. The first accepted request stores the token in an HttpOnly
// cookie; the comparison is constant time.
func (s *Server) withToken(next http.Handler) http.Handler {
	if s.token == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie(sessionCookie); err == nil && tokenEqual(cookie.Value, s.token) {
			next.ServeHTTP(w, r)
			return
		}
		if tokenEqual(r.Header.Get(tokenHeader), s.token) {
			http.SetCookie(w, &http.Cookie{ // #nosec G124 -- loopback HTTP; HttpOnly and SameSite are set
				Name:     sessionCookie,
				Value:    s.token,
				Path:     "/",
				HttpOnly: true,
				SameSite: http.SameSiteStrictMode,
			})
			next.ServeHTTP(w, r)
			return
		}
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
	})
}

// tokenEqual compares two secrets without leaking the matching prefix length.
func tokenEqual(got, want string) bool {
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// withSecurity adds defense-in-depth headers to every response.
func (s *Server) withSecurity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("X-Frame-Options", "DENY")
		header.Set("Content-Security-Policy", "frame-ancestors 'none'; base-uri 'none'; object-src 'none'")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// withLocalGuard rejects requests whose Host is not this machine.
//
// GET endpoints need it as well: DNS rebinding makes a foreign page same-origin
// with 127.0.0.1, and without the Host check it could read the digest and the
// prompt even though POST requests are already protected.
func (s *Server) withLocalGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !localRequest(r) {
			writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// handleIndex renders the digest of the active mailbox.
func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	accountID := ""
	var d domain.Digest
	if s.deps.DigestWithAccount != nil {
		value, id, err := s.deps.DigestWithAccount()
		if err != nil {
			http.Error(w, "digest is not available", http.StatusInternalServerError)
			return
		}
		d, accountID = value, id
	} else {
		value, err := s.deps.Digest()
		if err != nil {
			http.Error(w, "digest is not available", http.StatusInternalServerError)
			return
		}
		d = value
	}
	presenter := web.NewPresenter(s.deps.Location(), s.deps.Now())
	presenter.AccountID = accountID
	writeHTML(w, renderDigest(d, presenter))
}

// handleOpenAccount activates a mailbox from a notification link and redirects
// to the clean digest page.
//
// Only top-level navigations are accepted: a cross-site image or prefetch must
// not rewrite the stored active account. Clients that omit Fetch Metadata
// (older WebViews, curl) stay supported.
func (s *Server) handleOpenAccount(w http.ResponseWriter, r *http.Request) {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "none" && site != "same-origin" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if mode := r.Header.Get("Sec-Fetch-Mode"); mode != "" && mode != "navigate" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id != "" && s.deps.SetActiveAccount != nil {
		if err := s.deps.SetActiveAccount(id); err != nil && s.deps.Logger != nil {
			s.deps.Logger("open account: " + err.Error())
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.deps.LoadConfig()
	if err != nil {
		http.Error(w, "config is not available", http.StatusInternalServerError)
		return
	}
	instructions, err := s.deps.Instructions()
	if err != nil {
		http.Error(w, "prompt is not available", http.StatusInternalServerError)
		return
	}
	passwordSet, apiKeySet := s.secretStatus()
	writeHTML(w, renderSettings(cfg, instructions, s.deps.Contract, passwordSet, apiKeySet, s.maskedAPIKey(), s.deps.Version))
}

// handleSettingsSwitch applies the mailbox picked in the settings selector and
// redirects back to the page.
//
// The selector is a plain form, so switching accounts works before any script
// runs. A missing or unknown identifier is rejected without touching the
// stored config.
func (s *Server) handleSettingsSwitch(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	id := strings.TrimSpace(r.PostFormValue("account"))
	if id == "" || s.deps.SetActiveAccount == nil {
		http.Error(w, "account is not available", http.StatusBadRequest)
		return
	}
	if err := s.deps.SetActiveAccount(id); err != nil {
		http.Error(w, "account is not available", http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/settings", http.StatusSeeOther)
}

func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request) {
	writeHTML(w, renderCheck())
}

func (s *Server) handleHelpPassword(w http.ResponseWriter, r *http.Request) {
	writeHTML(w, web.RenderHelpPassword())
}

// digestResponse is the JSON view of the digest.
//
// Running is transport state from the run lock and is never written to
// digest.json, so the file keeps the domain.Digest contract.
type digestResponse struct {
	domain.Digest
	Running bool `json:"running"`
}

func (s *Server) handleDigest(w http.ResponseWriter, r *http.Request) {
	d, err := s.deps.Digest()
	if err != nil {
		http.Error(w, "digest is not available", http.StatusInternalServerError)
		return
	}
	running := s.deps.RunActive != nil && s.deps.RunActive()
	writeJSON(w, digestResponse{Digest: d, Running: running}, http.StatusOK)
}

// settingsLLM is the nested model section of the settings API.
type settingsLLM struct {
	BaseURL   string `json:"base_url"`
	Model     string `json:"model"`
	MaxTokens int    `json:"max_tokens"`
}

// settingsAccount is one mailbox in the settings response.
type settingsAccount struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	IMAPHost    string `json:"imap_host"`
	PasswordSet bool   `json:"password_set"`
	PrivateMode bool   `json:"private_mode"`
	Active      bool   `json:"active"`
}

// settingsResponse is the JSON view of the editable settings.
//
// It has no fields for PasswordFile, APIKeyFile, APIKeyEnv or any secret
// value: the client only learns whether a secret is available.
type settingsResponse struct {
	Accounts           []settingsAccount `json:"accounts"`
	ActiveAccount      string            `json:"active_account"`
	Email              string            `json:"email"`
	IMAPHost           string            `json:"imap_host"`
	DaysBack           int               `json:"days_back"`
	CutoffDate         string            `json:"cutoff_date"`
	MaxEmails          int               `json:"max_emails"`
	BodyChars          int               `json:"body_chars"`
	MinIntervalMinutes int               `json:"min_interval_minutes"`
	DailyEmailLimit    int               `json:"daily_email_limit"`
	DailyTokenLimit    int               `json:"daily_token_limit"`
	PrivateMode        bool              `json:"private_mode"`
	LLM                settingsLLM       `json:"llm"`
	PasswordSet        bool              `json:"password_set"`
	APIKeySet          bool              `json:"api_key_set"`
	APIKeyMasked       string            `json:"api_key_masked"`
}

// settingsLLMPayload is the partial model section of a save request.
type settingsLLMPayload struct {
	BaseURL   *string `json:"base_url"`
	Model     *string `json:"model"`
	MaxTokens *int    `json:"max_tokens"`
}

// settingsPayload is the partial update sent by the settings page.
//
// Missing fields keep their current values. An empty or omitted Password or
// APIKey keeps the existing secret file.
type settingsPayload struct {
	Email              *string             `json:"email"`
	IMAPHost           *string             `json:"imap_host"`
	DaysBack           *int                `json:"days_back"`
	CutoffDate         *string             `json:"cutoff_date"`
	MaxEmails          *int                `json:"max_emails"`
	BodyChars          *int                `json:"body_chars"`
	MinIntervalMinutes *int                `json:"min_interval_minutes"`
	DailyEmailLimit    *int                `json:"daily_email_limit"`
	DailyTokenLimit    *int                `json:"daily_token_limit"`
	PrivateMode        *bool               `json:"private_mode"`
	LLM                *settingsLLMPayload `json:"llm"`
	Password           *string             `json:"password"`
	APIKey             *string             `json:"api_key"`
}

// secretStatus returns the configured secret flags, treating a missing
// callback as "not set" so a partial test server still renders.
func (s *Server) secretStatus() (passwordSet, apiKeySet bool) {
	if s.deps.SecretStatus == nil {
		return false, false
	}
	return s.deps.SecretStatus()
}

// maskedAPIKey returns the display-safe key, treating a missing callback as
// "not available" so a partial test server still renders.
func (s *Server) maskedAPIKey() string {
	if s.deps.MaskedAPIKey == nil {
		return ""
	}
	return s.deps.MaskedAPIKey()
}

// handleGetSettings returns the editable fields and the secret flags.
//
// The response never carries a secret value or the path of a secret file.
func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.deps.LoadConfig()
	if err != nil {
		writeJSON(w, map[string]string{"status": "config is not available"}, http.StatusInternalServerError)
		return
	}
	passwordSet, apiKeySet := s.secretStatus()
	cfg = cfg.Normalized()
	active, _ := cfg.Active()
	accounts := make([]settingsAccount, 0, len(cfg.Accounts))
	for _, account := range cfg.Accounts {
		set := false
		if s.deps.SecretStatusFor != nil {
			set, _ = s.deps.SecretStatusFor(account.ID)
		}
		accounts = append(accounts, settingsAccount{
			ID:          account.ID,
			Email:       account.Email,
			IMAPHost:    account.IMAPHost,
			PasswordSet: set,
			PrivateMode: account.PrivateMode,
			Active:      account.ID == cfg.ActiveAccount,
		})
	}
	writeJSON(w, settingsResponse{
		Accounts:           accounts,
		ActiveAccount:      cfg.ActiveAccount,
		Email:              active.Email,
		IMAPHost:           active.IMAPHost,
		DaysBack:           cfg.DaysBack,
		CutoffDate:         cfg.CutoffDate,
		MaxEmails:          cfg.MaxEmails,
		BodyChars:          cfg.BodyChars,
		MinIntervalMinutes: cfg.MinIntervalMinutes,
		DailyEmailLimit:    cfg.DailyEmailLimit,
		DailyTokenLimit:    cfg.DailyTokenLimit,
		PrivateMode:        active.PrivateMode,
		LLM: settingsLLM{
			BaseURL:   cfg.LLM.BaseURL,
			Model:     cfg.LLM.Model,
			MaxTokens: cfg.LLM.MaxTokens,
		},
		PasswordSet:  passwordSet,
		APIKeySet:    apiKeySet,
		APIKeyMasked: s.maskedAPIKey(),
	}, http.StatusOK)
}

// handleSaveSettings applies the connection form to the current config and
// stores the optional secrets through SaveSetup.
//
// The config is validated before anything is written, so a rejected form
// leaves the old configuration and the old credentials intact. The request
// body is never logged.
func (s *Server) handleSaveSettings(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	payload, err := decodeJSON[settingsPayload](w, r)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	cfg, err := s.deps.LoadConfig()
	if err != nil {
		writeJSON(w, map[string]string{"status": "config is not available"}, http.StatusInternalServerError)
		return
	}
	previousCutoff := strings.TrimSpace(cfg.CutoffDate)
	previousDays := cfg.DaysBack
	applySettings(&cfg, payload)
	if err := cfg.Validate(); err != nil {
		writeJSON(w, map[string]string{"status": "error", "detail": err.Error()}, http.StatusBadRequest)
		return
	}
	if s.deps.SaveSetup == nil {
		writeJSON(w, map[string]string{"status": "error", "detail": "Сохранение не настроено."}, http.StatusInternalServerError)
		return
	}
	password, apiKey := "", ""
	if payload.Password != nil {
		password = *payload.Password
	}
	if payload.APIKey != nil {
		apiKey = *payload.APIKey
	}
	if err := s.deps.SaveSetup(cfg, password, apiKey); err != nil {
		if s.deps.Logger != nil {
			s.deps.Logger("settings save failed: " + err.Error())
		}
		writeJSON(w, map[string]string{"status": "error", "detail": "Не удалось сохранить настройки: " + err.Error()}, http.StatusInternalServerError)
		return
	}
	// A changed date window must rebuild the digest immediately; otherwise
	// the page keeps the previous cutoff until the interval expires. A run
	// may already be active, so a refused start must not fail the save.
	force := strings.TrimSpace(cfg.CutoffDate) != previousCutoff || cfg.DaysBack != previousDays
	if s.deps.RunAsync != nil {
		_ = s.deps.RunAsync(force)
	}
	passwordSet, apiKeySet := s.secretStatus()
	writeJSON(w, map[string]any{
		"status":         "ok",
		"password_set":   passwordSet,
		"api_key_set":    apiKeySet,
		"api_key_masked": s.maskedAPIKey(),
	}, http.StatusOK)
}

// handleAccounts lists the mailboxes for the header switcher.
func (s *Server) handleAccounts(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.deps.LoadConfig()
	if err != nil {
		writeJSON(w, map[string]string{"status": "config is not available"}, http.StatusInternalServerError)
		return
	}
	cfg = cfg.Normalized()
	accounts := make([]map[string]any, 0, len(cfg.Accounts))
	for _, account := range cfg.Accounts {
		accounts = append(accounts, map[string]any{
			"id":     account.ID,
			"email":  account.Email,
			"active": account.ID == cfg.ActiveAccount,
		})
	}
	writeJSON(w, map[string]any{"accounts": accounts, "active": cfg.ActiveAccount}, http.StatusOK)
}

// handleAccountSelect switches the account shown in the UI.
func (s *Server) handleAccountSelect(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	if s.deps.SetActiveAccount == nil {
		writeJSON(w, map[string]string{"status": "accounts are not configured"}, http.StatusNotImplemented)
		return
	}
	payload, err := decodeJSON[struct {
		ID string `json:"id"`
	}](w, r)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	if err := s.deps.SetActiveAccount(strings.TrimSpace(payload.ID)); err != nil {
		writeJSON(w, map[string]string{"status": "error", "detail": err.Error()}, http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]string{"status": "ok"}, http.StatusOK)
}

// handleAccountAdd creates one mailbox profile.
func (s *Server) handleAccountAdd(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	if s.deps.AddAccount == nil {
		writeJSON(w, map[string]string{"status": "accounts are not configured"}, http.StatusNotImplemented)
		return
	}
	payload, err := decodeJSON[struct {
		Email       string `json:"email"`
		IMAPHost    string `json:"imap_host"`
		Password    string `json:"password"`
		PrivateMode bool   `json:"private_mode"`
	}](w, r)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	account, err := s.deps.AddAccount(payload.Email, payload.IMAPHost, payload.Password, payload.PrivateMode)
	if err != nil {
		writeJSON(w, map[string]string{"status": "error", "detail": err.Error()}, http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]any{"status": "ok", "id": account.ID}, http.StatusOK)
}

// handleAccountRemove deletes one mailbox profile, keeping its files.
func (s *Server) handleAccountRemove(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	if s.deps.RemoveAccount == nil {
		writeJSON(w, map[string]string{"status": "accounts are not configured"}, http.StatusNotImplemented)
		return
	}
	payload, err := decodeJSON[struct {
		ID string `json:"id"`
	}](w, r)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	if err := s.deps.RemoveAccount(strings.TrimSpace(payload.ID)); err != nil {
		writeJSON(w, map[string]string{"status": "error", "detail": err.Error()}, http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]string{"status": "ok"}, http.StatusOK)
}

// handleModels lists the models the configured provider advertises.
//
// A missing key is a user error with an actionable message; a provider
// failure is a gateway error that carries the provider text. Neither answer
// contains the key.
func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	if s.deps.Models == nil {
		writeJSON(w, map[string]string{"detail": "Список моделей не настроен."}, http.StatusInternalServerError)
		return
	}
	models, err := s.deps.Models(r.Context())
	if err != nil {
		if errors.Is(err, llm.ErrMissingAPIKey) {
			writeJSON(w, map[string]string{"detail": "Ключ API не задан. Впишите его в настройках."}, http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]string{"detail": err.Error()}, http.StatusBadGateway)
		return
	}
	if models == nil {
		models = []string{}
	}
	writeJSON(w, map[string]any{"models": models}, http.StatusOK)
}

// applySettings copies the present payload fields onto cfg.
//
// A nil pointer keeps the current value; this keeps clients that send a
// subset of the form working. Trimming happens here so validation sees the
// same values that are stored.
func applySettings(cfg *config.Config, payload settingsPayload) {
	normalized := cfg.Normalized()
	active, hasActive := normalized.Active()
	if payload.Email != nil {
		active.Email = strings.TrimSpace(*payload.Email)
		if !hasActive {
			active.ID = config.AccountID(active.Email)
			active.IMAPHost = config.DefaultIMAPHost
			active.Enabled = true
			normalized.ActiveAccount = active.ID
			normalized.Accounts = append(normalized.Accounts, active)
			hasActive = true
		}
	}
	if payload.IMAPHost != nil {
		active.IMAPHost = strings.TrimSpace(*payload.IMAPHost)
	}
	if hasActive {
		for i := range normalized.Accounts {
			if normalized.Accounts[i].ID == active.ID {
				normalized.Accounts[i] = active
			}
		}
	}
	if payload.DaysBack != nil {
		normalized.DaysBack = *payload.DaysBack
	}
	if payload.CutoffDate != nil {
		normalized.CutoffDate = strings.TrimSpace(*payload.CutoffDate)
	}
	if payload.MaxEmails != nil {
		normalized.MaxEmails = *payload.MaxEmails
	}
	if payload.BodyChars != nil {
		normalized.BodyChars = *payload.BodyChars
	}
	if payload.MinIntervalMinutes != nil {
		normalized.MinIntervalMinutes = *payload.MinIntervalMinutes
	}
	if payload.DailyEmailLimit != nil {
		normalized.DailyEmailLimit = *payload.DailyEmailLimit
	}
	if payload.DailyTokenLimit != nil {
		normalized.DailyTokenLimit = *payload.DailyTokenLimit
	}
	if payload.PrivateMode != nil && hasActive {
		active.PrivateMode = *payload.PrivateMode
		for i := range normalized.Accounts {
			if normalized.Accounts[i].ID == active.ID {
				normalized.Accounts[i] = active
			}
		}
	}
	if payload.LLM != nil {
		if payload.LLM.BaseURL != nil {
			normalized.LLM.BaseURL = strings.TrimSpace(*payload.LLM.BaseURL)
		}
		if payload.LLM.Model != nil {
			normalized.LLM.Model = strings.TrimSpace(*payload.LLM.Model)
		}
		if payload.LLM.MaxTokens != nil {
			normalized.LLM.MaxTokens = *payload.LLM.MaxTokens
		}
	}
	*cfg = normalized
}

// handleUpdate reports the latest published release.
func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	if s.deps.UpdateCheck == nil {
		writeJSON(w, map[string]string{"status": "update check is not configured"}, http.StatusNotImplemented)
		return
	}
	result, err := s.deps.UpdateCheck(r.Context())
	if err != nil {
		writeJSON(w, map[string]string{"status": "error", "detail": err.Error()}, http.StatusBadGateway)
		return
	}
	writeJSON(w, result, http.StatusOK)
}

func (s *Server) handleGetPrompt(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.deps.LoadConfig()
	if err != nil {
		http.Error(w, "config is not available", http.StatusInternalServerError)
		return
	}
	instructions, err := s.deps.Instructions()
	if err != nil {
		http.Error(w, "prompt is not available", http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{
		"prompt":     instructions,
		"contract":   s.deps.Contract,
		"model":      cfg.LLM.Model,
		"cutoff":     cfg.CutoffDate,
		"max_emails": cfg.EffectiveMaxEmails(),
	}, http.StatusOK)
}

type promptPayload struct {
	Prompt    *string `json:"prompt"`
	Model     *string `json:"model"`
	Cutoff    *string `json:"cutoff"`
	MaxEmails *int    `json:"max_emails"`
}

func (s *Server) handleSavePrompt(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	payload, err := decodeJSON[promptPayload](w, r)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	cfg, err := s.deps.LoadConfig()
	if err != nil {
		writeJSON(w, map[string]string{"status": "config is not available"}, http.StatusInternalServerError)
		return
	}
	instructions := ""
	hasPrompt := false
	if payload.Prompt != nil {
		instructions = strings.TrimSpace(*payload.Prompt)
		if instructions == "" {
			writeJSON(w, map[string]string{"status": "empty prompt"}, http.StatusBadRequest)
			return
		}
		hasPrompt = true
	}
	if payload.Model != nil && strings.TrimSpace(*payload.Model) != "" {
		cfg.LLM.Model = strings.TrimSpace(*payload.Model)
	}
	if payload.Cutoff != nil {
		cutoff := strings.TrimSpace(*payload.Cutoff)
		if cutoff != "" {
			if _, err := time.Parse("2006-01-02", cutoff); err != nil {
				writeJSON(w, map[string]string{"status": "bad cutoff"}, http.StatusBadRequest)
				return
			}
		}
		cfg.CutoffDate = cutoff
	}
	if payload.MaxEmails != nil {
		if *payload.MaxEmails < 1 || *payload.MaxEmails > 100 {
			writeJSON(w, map[string]string{"status": "bad max_emails"}, http.StatusBadRequest)
			return
		}
		cfg.MaxEmails = *payload.MaxEmails
	}
	if hasPrompt {
		if err := s.deps.SaveInstructions(instructions); err != nil {
			writeJSON(w, map[string]string{"status": "prompt save failed", "detail": err.Error()}, http.StatusInternalServerError)
			return
		}
	}
	// The prompt form sends only the textarea. Skipping SaveConfig keeps it
	// usable before the account is filled in, when Validate would reject the
	// config. Legacy clients that send model or cutoff still go through it.
	if payload.Model != nil || payload.Cutoff != nil || payload.MaxEmails != nil {
		if err := s.deps.SaveConfig(cfg); err != nil {
			writeJSON(w, map[string]string{"status": "save failed", "detail": err.Error()}, http.StatusInternalServerError)
			return
		}
	}
	writeJSON(w, map[string]any{"status": "saved", "cutoff": cfg.CutoffDate, "max_emails": cfg.MaxEmails}, http.StatusOK)
}

type markPayload struct {
	UID string `json:"uid"`
}

func (s *Server) handleMark(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	payload, err := decodeJSON[markPayload](w, r)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	if strings.TrimSpace(payload.UID) == "" {
		writeJSON(w, map[string]string{"status": "no uid"}, http.StatusBadRequest)
		return
	}
	if s.deps.RunActive != nil && s.deps.RunActive() {
		writeJSON(w, map[string]string{"status": "busy"}, http.StatusConflict)
		return
	}
	result, err := s.deps.MarkRead(payload.UID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSON(w, map[string]string{"status": "not found"}, http.StatusNotFound)
			return
		}
		writeJSON(w, map[string]string{"status": "mark failed"}, http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{
		"status":  "ok",
		"left":    result.Left,
		"already": result.Already,
	}, http.StatusOK)
}

func (s *Server) handleMarkAll(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	if s.deps.MarkManyRead == nil {
		writeJSON(w, map[string]string{"status": "mark is not configured"}, http.StatusNotImplemented)
		return
	}
	var payload struct {
		UIDs     []string `json:"uids"`
		Revision int      `json:"revision"`
	}
	body := http.MaxBytesReader(w, r.Body, 256*1024)
	if err := json.NewDecoder(body).Decode(&payload); err != nil && !errors.Is(err, io.EOF) {
		writeJSON(w, map[string]string{"status": "bad request"}, http.StatusBadRequest)
		return
	}
	uids := normalizeUIDs(payload.UIDs)
	if len(uids) == 0 {
		writeJSON(w, map[string]string{"status": "no uids"}, http.StatusBadRequest)
		return
	}
	if len(uids) > maxMarkUIDs {
		writeJSON(w, map[string]string{"status": "too many uids"}, http.StatusBadRequest)
		return
	}
	if s.deps.RunActive != nil && s.deps.RunActive() {
		writeJSON(w, map[string]string{"status": "busy"}, http.StatusConflict)
		return
	}
	result, err := s.deps.MarkManyRead(uids, payload.Revision)
	if err != nil {
		if errors.Is(err, digest.ErrStaleRevision) {
			writeJSON(w, map[string]string{"status": "stale"}, http.StatusConflict)
			return
		}
		writeJSON(w, map[string]string{"status": "mark failed"}, http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{
		"status":   "ok",
		"left":     result.Left,
		"marked":   result.Marked,
		"already":  result.Already,
		"skipped":  result.Skipped,
		"revision": result.Revision,
	}, http.StatusOK)
}

// maxMarkUIDs bounds one selection so a malformed page cannot send a large
// body that makes the journal transaction expensive.
const maxMarkUIDs = 500

// normalizeUIDs trims and deduplicates the selection, preserving its order.
func normalizeUIDs(raw []string) []string {
	seen := make(map[string]bool, len(raw))
	uids := make([]string, 0, len(raw))
	for _, value := range raw {
		uid := strings.TrimSpace(value)
		if uid == "" || seen[uid] {
			continue
		}
		seen[uid] = true
		uids = append(uids, uid)
	}
	return uids
}

func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	if s.deps.RunActive != nil && s.deps.RunActive() {
		writeJSON(w, map[string]string{"status": "busy"}, http.StatusConflict)
		return
	}
	s.mu.Lock()
	if !s.lastRefresh.IsZero() {
		remaining := 60*time.Second - s.deps.Now().Sub(s.lastRefresh)
		if remaining > 0 {
			s.mu.Unlock()
			// Round up so a client never retries before the window ends.
			seconds := int((remaining + time.Second - 1) / time.Second)
			if seconds < 1 {
				seconds = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(seconds))
			writeJSON(w, map[string]any{"status": "cooldown", "retry_after": seconds}, http.StatusTooManyRequests)
			return
		}
	}
	s.mu.Unlock()
	if s.deps.RunAsync == nil {
		writeJSON(w, map[string]string{"status": "run is not configured"}, http.StatusInternalServerError)
		return
	}
	if err := s.deps.RunAsync(true); err != nil {
		if errors.Is(err, ErrBusy) {
			writeJSON(w, map[string]string{"status": "busy"}, http.StatusConflict)
			return
		}
		writeJSON(w, map[string]string{"status": "start failed", "detail": err.Error()}, http.StatusInternalServerError)
		return
	}
	s.mu.Lock()
	s.lastRefresh = s.deps.Now()
	s.mu.Unlock()
	writeJSON(w, map[string]string{"status": "started"}, http.StatusAccepted)
}

type selfcheckPayload struct {
	LLM bool `json:"llm"`
}

func (s *Server) handleSelfcheck(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	payload, err := decodeJSON[selfcheckPayload](w, r)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	if s.deps.Selfcheck == nil {
		writeJSON(w, map[string]string{"status": "selfcheck is not configured"}, http.StatusInternalServerError)
		return
	}
	checks := s.deps.Selfcheck(r.Context(), payload.LLM)
	allOK := true
	for _, check := range checks {
		if !check.OK {
			allOK = false
		}
	}
	writeJSON(w, map[string]any{"checks": checks, "ok": allOK}, http.StatusOK)
}

func (s *Server) handleCSS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, s.deps.CSS())
}

// handleManifest serves the PWA manifest from the root so its scope covers
// the whole app.
func (s *Server) handleManifest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(web.Manifest())
}

// handleServiceWorker serves the root-scoped service worker.
func (s *Server) handleServiceWorker(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Service-Worker-Allowed", "/")
	_, _ = w.Write(web.ServiceWorker())
}

// handleIcon serves the PNG icons referenced by the manifest.
func (s *Server) handleIcon(w http.ResponseWriter, r *http.Request) {
	var payload []byte
	switch r.URL.Path {
	case "/assets/icon-192.png":
		payload = web.Icon192()
	case "/assets/icon-512.png":
		payload = web.Icon512()
	case "/assets/icon-maskable-512.png":
		payload = web.IconMaskable()
	default:
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(payload)
}

func (s *Server) handleFavicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(s.deps.Favicon())
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	payload := map[string]any{"status": "ok", "app": "MailLens", "port": s.port, "version": s.deps.Version}
	if s.deps.Digest != nil {
		if d, err := s.deps.Digest(); err == nil {
			payload["digest"] = map[string]any{
				"generated": d.Generated,
				"total":     d.Total,
				"mode":      d.Mode,
			}
		}
	}
	writeJSON(w, payload, http.StatusOK)
}

func (s *Server) withLogging(next http.Handler) http.Handler {
	if s.deps.Logger == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := s.deps.Now()
		next.ServeHTTP(w, r)
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/assets/") || r.URL.Path == "/favicon.ico" {
			return
		}
		path := strings.Map(func(ch rune) rune {
			if ch < 0x20 || ch == 0x7f {
				return '?'
			}
			return ch
		}, r.URL.Path)
		if len(path) > 120 {
			path = path[:120]
		}
		s.deps.Logger(fmt.Sprintf("%s %s %s", r.Method, path, s.deps.Now().Sub(started)))
	})
}

// localRequest rejects foreign Origin and Host headers so a random website
// cannot change settings or start a run through the browser.
//
// Host may arrive without a port (port 80), so the hostname is parsed with a
// fallback; an empty or foreign hostname is rejected even without a port.
//
// An opaque origin ("null") is accepted only when the browser itself marks the
// request as same-origin or user-initiated. Sandboxed webviews and proxy
// renderers send it for a real same-origin navigation, while a form submitted
// from a foreign page reports cross-site.
func localRequest(r *http.Request) bool {
	hostname, ok := localHostname(r.Host)
	if !ok {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	if origin == "null" {
		site := r.Header.Get("Sec-Fetch-Site")
		return site == "same-origin" || site == "none"
	}
	parsed, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return false
	}
	originHost, ok := localHostname(parsed.Host)
	if !ok || originHost != hostname {
		return false
	}
	return true
}

// localHostname returns the lowercase hostname when it points at this machine.
func localHostname(host string) (string, bool) {
	if host == "" {
		return "", false
	}
	hostname := host
	if parsed, _, err := net.SplitHostPort(host); err == nil {
		hostname = parsed
	} else if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		hostname = strings.Trim(host, "[]")
	} else if strings.Count(host, ":") > 1 {
		// IPv6 literal without brackets cannot be verified safely.
		return "", false
	} else if strings.Contains(host, ":") {
		// "host:port" with a non-numeric port is not a valid authority.
		return "", false
	}
	hostname = strings.ToLower(strings.TrimSuffix(hostname, "."))
	switch hostname {
	case "127.0.0.1", "localhost", "::1":
		return hostname, true
	default:
		return "", false
	}
}

func decodeJSON[T any](w http.ResponseWriter, r *http.Request) (T, error) {
	var zero T
	contentType := r.Header.Get("Content-Type")
	if !strings.HasPrefix(contentType, "application/json") {
		return zero, errors.New("content type must be application/json")
	}
	body := http.MaxBytesReader(w, r.Body, 256*1024)
	decoder := json.NewDecoder(body)
	var value T
	if err := decoder.Decode(&value); err != nil {
		return zero, err
	}
	return value, nil
}

// writeDecodeError maps a body error to 413 or 400.
func writeDecodeError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeJSON(w, map[string]string{"status": "too large"}, http.StatusRequestEntityTooLarge)
		return
	}
	writeJSON(w, map[string]string{"status": "bad request"}, http.StatusBadRequest)
}

func renderDigest(d domain.Digest, p web.Presenter) string {
	return web.RenderDigestAt(d, nil, p)
}

func renderSettings(cfg config.Config, instructions, contract string, passwordSet, apiKeySet bool, apiKeyMasked, version string) string {
	return web.RenderSettingsVersion(cfg, instructions, contract, passwordSet, apiKeySet, apiKeyMasked, version)
}

func renderCheck() string {
	return web.RenderCheck()
}

func writeJSON(w http.ResponseWriter, value any, status int) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeHTML(w http.ResponseWriter, page string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, page)
}

func portFromAddr(addr string) int {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 0
	}
	value, err := strconv.Atoi(port)
	if err != nil {
		return 0
	}
	return value
}
