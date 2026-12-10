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
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/digest"
	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/llmprovider"
	"github.com/Fridmak/maillens/internal/update"
	"github.com/Fridmak/maillens/internal/web"
)

// ErrBusy means a digest run already holds the lock.
var ErrBusy = errors.New("httpapi: digest run is active")

// ErrAccountNotFound means the requested mailbox is not configured.
var ErrAccountNotFound = errors.New("httpapi: mail account is not found")

// ErrInvalidInput marks a rejected configuration or form value. Mutations that
// return it are answered with 400 instead of 500.
var ErrInvalidInput = errors.New("httpapi: invalid input")

// ErrStorage marks a failed config, keystore or data-file write. Mutations
// that return it are answered with 500 even when the user input was valid.
var ErrStorage = errors.New("httpapi: storage failure")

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

// ProviderTest is the result of one connection check.
type ProviderTest struct {
	// Provider is the display name of the tested profile.
	Provider string `json:"provider"`
	// Model is the configured model identifier.
	Model string `json:"model"`
	// Reply is the trimmed model answer.
	Reply string `json:"reply"`
	// ElapsedMS is the round trip in milliseconds.
	ElapsedMS int64 `json:"elapsed_ms"`
}

// QuotaStatus is the local free-provider usage shown in the settings page.
type QuotaStatus struct {
	// Date is the local day the counter belongs to.
	Date string `json:"date"`
	// Requests is the number of model requests attempted today.
	Requests int `json:"requests"`
	// Limit is the safe local cap derived from the vendor limit.
	Limit int `json:"limit"`
	// Notified reports that the once-a-day warning was sent.
	Notified bool `json:"notified"`
	// Exhausted reports that the local cap is used up.
	Exhausted bool `json:"exhausted"`
	// Blocked reports a temporary provider pause after 429/402.
	Blocked bool `json:"blocked"`
	// BlockedUntil is the pause end in RFC3339 form, empty when not blocked.
	BlockedUntil string `json:"blocked_until,omitempty"`
}

// UsageToday is the model usage of the current local day.
type UsageToday struct {
	// Date is the local day in YYYY-MM-DD form.
	Date string `json:"date"`
	// Tokens is the number of completion tokens recorded in usage.log.
	Tokens int `json:"tokens"`
	// Runs is the number of completed digest runs that called the model.
	Runs int `json:"runs"`
	// Emails is the number of messages sent to the model.
	Emails int `json:"emails"`
	// Cost is the reported provider cost, when the provider returns one.
	Cost float64 `json:"cost"`
}

// UsageProvider is one provider profile with its share of today's usage.
type UsageProvider struct {
	// ID is the provider profile identifier, empty when the model is unknown.
	ID string `json:"id"`
	// Name is the profile display name or the model identifier as a fallback.
	Name string `json:"name"`
	// Model is the model identifier recorded in usage.log.
	Model string `json:"model"`
	// Tokens is the completion tokens spent by this model today.
	Tokens int `json:"tokens"`
	// Runs is the number of runs that used this model today.
	Runs int `json:"runs"`
	// Active reports the profile currently selected for future requests.
	Active bool `json:"active"`
}

// UsageLastRun describes the latest recorded digest run.
type UsageLastRun struct {
	// Time is the run time in RFC3339 form.
	Time string `json:"time"`
	// Tokens is the completion tokens spent by that run.
	Tokens int `json:"tokens"`
	// Model is the model identifier used by that run.
	Model string `json:"model"`
}

// UsageLimits describes the shared daily token budget.
type UsageLimits struct {
	// Tokens is the configured daily completion-token limit, zero when unset.
	Tokens int `json:"tokens"`
	// TokenPercent is the used share of the limit, rounded to one decimal.
	TokenPercent float64 `json:"token_percent"`
}

// UsageStatus is the read-only model usage shown by the redesigned pages.
//
// It is aggregated across every mailbox because the daily token budget is
// shared by the process. No prompt, subject or address is included.
type UsageStatus struct {
	Today          UsageToday      `json:"today"`
	Limits         UsageLimits     `json:"limits"`
	Providers      []UsageProvider `json:"providers"`
	Quota          QuotaStatus     `json:"quota"`
	LastRun        *UsageLastRun   `json:"last_run,omitempty"`
	NextRunSeconds int64           `json:"next_run_seconds"`
}

// Deps is the set of callbacks the server needs. They are injected so the
// transport layer stays free of IMAP, LLM and file layout details.
type Deps struct {
	Version          string
	UpdateCheck      func(ctx context.Context) (update.Result, error)
	LoadConfig       func() (config.Config, error)
	MutateConfig     func(mutate func(*config.Config) error) error
	SaveConfig       func(config.Config) error
	SaveSetup        func(config.Config, string, string) error
	SaveSettings     func(mutate func(*config.Config) error, password, apiKey string) error
	SecretStatus     func() (passwordSet, apiKeySet bool)
	SecretStatusFor  func(accountID string) (passwordSet, apiKeySet bool)
	SecretProblem    func() string
	AddAccount       func(email, host, password string, privateMode bool) (config.Account, error)
	UpdateAccount    func(id, email, host, password string) error
	RemoveAccount    func(id string) error
	SetActiveAccount func(id string) error
	MaskedAPIKey     func() string
	// ProviderKey reports whether one provider has a stored key and its mask.
	ProviderKey func(id string) (keySet bool, keyMasked string)
	// AddProvider stores a new profile and returns it with the final id.
	AddProvider func(llmprovider.Profile, string) (llmprovider.Profile, error)
	// UpdateProvider changes one profile; an empty key keeps the stored one.
	UpdateProvider func(llmprovider.Profile, string) error
	// RemoveProvider deletes one profile and its key.
	RemoveProvider func(id string) error
	// SetActiveProvider switches the provider used for requests.
	SetActiveProvider func(id string) error
	// TestProvider sends one completion through a stored profile.
	TestProvider func(ctx context.Context, id string) (ProviderTest, error)
	// PrivateDefault reports the private-mode default for a new mailbox.
	PrivateDefault func() bool
	// Quota reports the local free-provider usage.
	Quota func() QuotaStatus
	// Usage reports the shared daily model usage across every mailbox.
	Usage            func() UsageStatus
	Models           func(ctx context.Context) ([]string, error)
	Instructions     func() (string, error)
	SaveInstructions func(text string) error
	Contract         string
	Digest           func() (domain.Digest, error)
	// DigestWithAccount returns the digest together with the mailbox it was
	// built for, so the page label and the cards cannot drift apart.
	DigestWithAccount func() (domain.Digest, string, error)
	// MarkRead marks one card of the selected mailbox; an empty account id
	// means the active one.
	MarkRead func(accountID, uid string) (digest.MarkResult, error)
	// MarkManyRead marks an explicit selection of the selected mailbox; an
	// empty account id means the active one.
	MarkManyRead func(accountID string, req digest.MarkRequest) (digest.MarkResult, error)
	RunAsync     func(force bool) error
	RunActive    func() bool
	// RunActiveAccount reports a run for one mailbox; an empty id means the
	// active one.
	RunActiveAccount func(accountID string) bool
	Selfcheck        func(ctx context.Context, includeLLM bool) []Check
	Favicon          func() []byte
	CSS              func() string
	Now              func() time.Time
	Location         func() *time.Location
	Logger           func(line string)
}

// Server is the local HTTP server.
type Server struct {
	deps          Deps
	lastRefresh   time.Time
	mu            sync.Mutex
	port          int
	token         string
	trustLoopback bool
	hostsMu       sync.RWMutex
	lanHosts      map[string]struct{}
	httpMu        sync.Mutex
	httpServer    *http.Server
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
	return s.ListenOn(net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
}

// ListenOn starts the server on addr and returns the listener.
//
// The desktop passes 127.0.0.1 by default. LAN mode passes one explicit
// interface address, never 0.0.0.0, so a VPN or a second adapter does not
// expose the UI by accident. The port in addr may be zero; Port reports the
// actual one afterwards.
func (s *Server) ListenOn(addr string) (net.Listener, error) {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("httpapi: listen %s: %w", addr, err)
	}
	s.port = portFromAddr(listener.Addr().String())
	return listener, nil
}

// Serve serves requests until the listener is closed.
//
// LAN mode calls Serve for the loopback listener and the LAN listener. Both
// share one http.Server, so Close stops them together and active handlers are
// drained once.
func (s *Server) Serve(listener net.Listener) error {
	s.httpMu.Lock()
	if s.httpServer == nil {
		s.httpServer = &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	}
	server := s.httpServer
	s.httpMu.Unlock()
	err := server.Serve(listener)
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
// device could otherwise read the digest. LAN mode uses the same check because
// every device on the network could otherwise read the mailbox. The token is
// accepted from the X-Maillens-Token header, from the ?token= query once, or
// from the HttpOnly session cookie; the query bootstrap sets the cookie and
// redirects to the same path without the token. An empty token disables the
// check, which keeps the loopback-only desktop server unchanged.
func (s *Server) SetToken(token string) {
	s.token = token
}

// SetLoopbackTrust lets requests from 127.0.0.1 skip the token check.
//
// Only the desktop enables it, and only together with a token for LAN clients:
// the local browser must open the page without a token, while a multi-app
// Android device must keep the token even on loopback. The default is false.
func (s *Server) SetLoopbackTrust(trusted bool) {
	s.trustLoopback = trusted
}

// AllowHost permits one extra Host header value for LAN mode.
//
// The value must be a bare host or host:port. Loopback names are always
// allowed and need no registration. The configured LAN address is the only
// non-loopback authority accepted, which keeps DNS rebinding blocked even when
// the server listens beyond loopback.
func (s *Server) AllowHost(host string) error {
	name, ok := parseHostname(host)
	if !ok {
		return fmt.Errorf("httpapi: invalid host %q", host)
	}
	if isLoopbackHostname(name) {
		return nil
	}
	s.hostsMu.Lock()
	defer s.hostsMu.Unlock()
	if s.lanHosts == nil {
		s.lanHosts = make(map[string]struct{})
	}
	s.lanHosts[name] = struct{}{}
	return nil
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
	mux.HandleFunc("GET /api/usage", s.handleUsage)
	mux.HandleFunc("POST /api/settings", s.handleSaveSettings)
	mux.HandleFunc("POST /api/account/select", s.handleAccountSelect)
	mux.HandleFunc("POST /api/account/add", s.handleAccountAdd)
	mux.HandleFunc("POST /api/account/remove", s.handleAccountRemove)
	mux.HandleFunc("GET /api/accounts", s.handleAccounts)
	mux.HandleFunc("POST /api/provider/select", s.handleProviderSelect)
	mux.HandleFunc("POST /api/provider/add", s.handleProviderAdd)
	mux.HandleFunc("POST /api/provider/update", s.handleProviderUpdate)
	mux.HandleFunc("POST /api/provider/remove", s.handleProviderRemove)
	mux.HandleFunc("POST /api/provider/test", s.handleProviderTest)
	mux.HandleFunc("POST /api/provider/models", s.handleProviderModels)
	mux.HandleFunc("GET /api/models", s.handleModels)
	mux.HandleFunc("GET /api/update", s.handleUpdate)
	mux.HandleFunc("GET /api/prompt", s.handleGetPrompt)
	mux.HandleFunc("POST /api/prompt", s.handleSavePrompt)
	mux.HandleFunc("POST /api/mark", s.handleMark)
	mux.HandleFunc("POST /api/mark-all", s.handleMarkAll)
	mux.HandleFunc("POST /api/refresh", s.handleRefresh)
	mux.HandleFunc("POST /api/selfcheck", s.handleSelfcheck)
	mux.HandleFunc("GET /assets/digest.css", s.handleCSS)
	mux.HandleFunc("GET /assets/fonts/{name}", s.handleFont)
	mux.HandleFunc("GET /assets/icon-192.png", s.handleIcon)
	mux.HandleFunc("GET /assets/icon-512.png", s.handleIcon)
	mux.HandleFunc("GET /assets/icon-1024.png", s.handleIcon)
	mux.HandleFunc("GET /assets/icon-maskable-512.png", s.handleIcon)
	mux.HandleFunc("GET /manifest.webmanifest", s.handleManifest)
	mux.HandleFunc("GET /sw.js", s.handleServiceWorker)
	mux.HandleFunc("GET /favicon.ico", s.handleFavicon)
	mux.HandleFunc("GET /favicon.svg", s.handleFavicon)
	mux.HandleFunc("GET /health", s.handleHealth)
	return s.withSecurity(s.withToken(s.withLocalGuard(s.withLogging(mux))))
}

// withToken requires the session cookie or the bootstrap token when a token
// is configured. The first accepted request stores the token in an HttpOnly
// cookie; the comparison is constant time. Loopback requests skip the check
// only when SetLoopbackTrust was called, which the desktop does for its own
// browser.
func (s *Server) withToken(next http.Handler) http.Handler {
	if s.token == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie(sessionCookie); err == nil && tokenEqual(cookie.Value, s.token) {
			next.ServeHTTP(w, r)
			return
		}
		if s.trustLoopback && remoteIsLoopback(r.RemoteAddr) {
			next.ServeHTTP(w, r)
			return
		}
		if tokenEqual(r.Header.Get(tokenHeader), s.token) {
			setSessionCookie(w, s.token)
			next.ServeHTTP(w, r)
			return
		}
		if tokenEqual(r.URL.Query().Get("token"), s.token) {
			setSessionCookie(w, s.token)
			target := *r.URL
			query := target.Query()
			query.Del("token")
			target.RawQuery = query.Encode()
			http.Redirect(w, r, target.RequestURI(), http.StatusSeeOther)
			return
		}
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
	})
}

// setSessionCookie stores the session token for later requests. Secure is not
// set because LAN mode uses plain HTTP; HttpOnly and SameSite still keep the
// cookie away from page scripts and cross-site requests.
func setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- loopback or trusted-LAN HTTP; HttpOnly and SameSite are set
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

// remoteIsLoopback reports whether the TCP peer is this machine.
func remoteIsLoopback(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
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
		if !s.localRequest(r) {
			writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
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
	return requestAllowed(r, nil)
}

// localRequest accepts the loopback authorities plus every host registered
// with AllowHost. The extra hosts exist only for LAN mode; without them the
// check is identical to the loopback-only guard.
func (s *Server) localRequest(r *http.Request) bool {
	s.hostsMu.RLock()
	defer s.hostsMu.RUnlock()
	return requestAllowed(r, s.lanHosts)
}

func requestAllowed(r *http.Request, extra map[string]struct{}) bool {
	hostname, ok := parseHostname(r.Host)
	if !ok {
		return false
	}
	if !isLoopbackHostname(hostname) {
		if _, allowed := extra[hostname]; !allowed {
			return false
		}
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
	originHost, ok := parseHostname(parsed.Host)
	if !ok || originHost != hostname {
		return false
	}
	return true
}

// parseHostname returns the lowercase hostname of a Host or Origin authority.
func parseHostname(host string) (string, bool) {
	if host == "" {
		return "", false
	}
	hostname := host
	if parsed, port, err := net.SplitHostPort(host); err == nil {
		if parsed == "" {
			return "", false
		}
		if _, portErr := strconv.ParseUint(port, 10, 16); portErr != nil {
			return "", false
		}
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
	return strings.ToLower(strings.TrimSuffix(hostname, ".")), true
}

// isLoopbackHostname reports whether the name addresses this machine.
func isLoopbackHostname(hostname string) bool {
	switch hostname {
	case "127.0.0.1", "localhost", "::1":
		return true
	default:
		return false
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

func renderDigest(d domain.Digest, p web.Presenter) string {
	return web.RenderDigestAt(d, nil, p)
}

func renderSettings(cfg config.Config, instructions, contract string, passwordSet, apiKeySet bool, apiKeyMasked, secretProblem, version string) string {
	return web.RenderSettingsWithProblem(cfg, instructions, contract, passwordSet, apiKeySet, apiKeyMasked, secretProblem, version)
}

func renderCheck() string {
	return web.RenderCheck()
}
