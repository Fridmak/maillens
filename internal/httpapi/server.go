// Package httpapi serves the local MailLens UI and JSON API.
package httpapi

import (
	"context"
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
	"github.com/Fridmak/maillens/internal/web"
)

// ErrBusy means a digest run already holds the lock.
var ErrBusy = errors.New("httpapi: digest run is active")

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
	DigestURL        string
	LoadConfig       func() (config.Config, error)
	SaveConfig       func(config.Config) error
	Instructions     func() (string, error)
	SaveInstructions func(text string) error
	Contract         string
	Digest           func() (domain.Digest, error)
	MarkRead         func(uid string) (digest.MarkResult, error)
	RunAsync         func(force bool) error
	RunActive        func() bool
	Selfcheck        func(ctx context.Context, includeLLM bool) []Check
	Favicon          func() []byte
	CSS              func() string
	Now              func() time.Time
	Logger           func(line string)
}

// Server is the local HTTP server.
type Server struct {
	deps        Deps
	lastRefresh time.Time
	mu          sync.Mutex
	port        int
}

// New builds a server with the given dependencies.
func New(deps Deps) *Server {
	if deps.Now == nil {
		deps.Now = time.Now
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
	err := server.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Handler returns the router, which is also convenient for httptest.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /settings", s.handleSettings)
	mux.HandleFunc("GET /check", s.handleCheck)
	mux.HandleFunc("GET /api/digest", s.handleDigest)
	mux.HandleFunc("GET /api/prompt", s.handleGetPrompt)
	mux.HandleFunc("POST /api/prompt", s.handleSavePrompt)
	mux.HandleFunc("POST /api/mark", s.handleMark)
	mux.HandleFunc("POST /api/refresh", s.handleRefresh)
	mux.HandleFunc("POST /api/selfcheck", s.handleSelfcheck)
	mux.HandleFunc("GET /assets/digest.css", s.handleCSS)
	mux.HandleFunc("GET /favicon.ico", s.handleFavicon)
	mux.HandleFunc("GET /favicon.svg", s.handleFavicon)
	mux.HandleFunc("GET /health", s.handleHealth)
	return s.withSecurity(s.withLocalGuard(s.withLogging(mux)))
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

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	d, err := s.deps.Digest()
	if err != nil {
		http.Error(w, "digest is not available", http.StatusInternalServerError)
		return
	}
	page := renderDigest(d)
	writeHTML(w, page)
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
	writeHTML(w, renderSettings(cfg, instructions, s.deps.Contract))
}

func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request) {
	writeHTML(w, renderCheck())
}

func (s *Server) handleDigest(w http.ResponseWriter, r *http.Request) {
	d, err := s.deps.Digest()
	if err != nil {
		http.Error(w, "digest is not available", http.StatusInternalServerError)
		return
	}
	writeJSON(w, d, http.StatusOK)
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
	if err := s.deps.SaveConfig(cfg); err != nil {
		writeJSON(w, map[string]string{"status": "save failed", "detail": err.Error()}, http.StatusInternalServerError)
		return
	}
	if hasPrompt {
		if err := s.deps.SaveInstructions(instructions); err != nil {
			writeJSON(w, map[string]string{"status": "prompt save failed", "detail": err.Error()}, http.StatusInternalServerError)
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
	if !s.lastRefresh.IsZero() && s.deps.Now().Sub(s.lastRefresh) < 60*time.Second {
		s.mu.Unlock()
		writeJSON(w, map[string]string{"status": "cooldown"}, http.StatusTooManyRequests)
		return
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
func localRequest(r *http.Request) bool {
	hostname, ok := localHostname(r.Host)
	if !ok {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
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

func renderDigest(d domain.Digest) string {
	return web.RenderDigest(d, nil)
}

func renderSettings(cfg config.Config, instructions, contract string) string {
	return web.RenderSettings(cfg, instructions, contract)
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
