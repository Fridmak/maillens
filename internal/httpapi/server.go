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
	return s.withLogging(mux)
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
	payload, err := decodeJSON[promptPayload](r)
	if err != nil {
		writeJSON(w, map[string]string{"status": "bad request"}, http.StatusBadRequest)
		return
	}
	cfg, err := s.deps.LoadConfig()
	if err != nil {
		writeJSON(w, map[string]string{"status": "config is not available"}, http.StatusInternalServerError)
		return
	}
	if payload.Prompt != nil {
		text := strings.TrimSpace(*payload.Prompt)
		if text == "" {
			writeJSON(w, map[string]string{"status": "empty prompt"}, http.StatusBadRequest)
			return
		}
		if err := s.deps.SaveInstructions(text); err != nil {
			writeJSON(w, map[string]string{"status": "save failed", "detail": err.Error()}, http.StatusInternalServerError)
			return
		}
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
	payload, err := decodeJSON[markPayload](r)
	if err != nil || strings.TrimSpace(payload.UID) == "" {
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
	s.lastRefresh = s.deps.Now()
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
	payload, err := decodeJSON[selfcheckPayload](r)
	if err != nil {
		writeJSON(w, map[string]string{"status": "bad request"}, http.StatusBadRequest)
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
		s.deps.Logger(fmt.Sprintf("%s %s %s", r.Method, r.URL.Path, s.deps.Now().Sub(started)))
	})
}

// localRequest rejects foreign Origin and Host headers so a random website
// cannot change settings or start a run through the browser.
func localRequest(r *http.Request) bool {
	host := r.Host
	allowed := map[string]bool{}
	if host != "" {
		allowed[host] = true
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		parsed, err := url.Parse(origin)
		if err != nil {
			return false
		}
		if parsed.Host != host {
			return false
		}
	}
	if host == "" {
		return false
	}
	hostname, _, err := net.SplitHostPort(host)
	if err == nil && hostname != "127.0.0.1" && hostname != "localhost" {
		return false
	}
	return true
}

func decodeJSON[T any](r *http.Request) (T, error) {
	var zero T
	contentType := r.Header.Get("Content-Type")
	if !strings.HasPrefix(contentType, "application/json") {
		return zero, errors.New("content type must be application/json")
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, 256*1024))
	var value T
	if err := decoder.Decode(&value); err != nil {
		return zero, err
	}
	return value, nil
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
