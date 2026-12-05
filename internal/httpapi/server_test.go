package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/digest"
	"github.com/Fridmak/maillens/internal/domain"
)

type depsFixture struct {
	savedPrompt  string
	savedConfig  config.Config
	markUID      string
	runCalls     int
	runBusy      bool
	runErr       error
	selfcheckLLM bool
	digestValue  domain.Digest
	digestErr    error
	markErr      error
	markResult   digest.MarkResult
}

func newServer(t *testing.T) (*Server, *depsFixture) {
	t.Helper()
	fixture := &depsFixture{
		digestValue: domain.Digest{
			Generated: "2026-12-05T20:00:00Z",
			Revision:  4,
			Total:     1,
			Items: []domain.Item{{
				Index: 1, UID: "42", Subject: "Письмо", Importance: domain.ImportanceHigh,
				Category: domain.CategoryQuestion, Date: "Fri, 05 Dec 2026 10:00:00 +0500",
			}},
		},
		markResult: digest.MarkResult{Left: 0},
	}
	deps := Deps{
		Version:   "test",
		DigestURL: "http://127.0.0.1:47821/",
		LoadConfig: func() (config.Config, error) {
			if fixture.savedConfig.Email != "" {
				return fixture.savedConfig, nil
			}
			cfg := config.Default()
			cfg.Email = "user@example.com"
			cfg.LLM.Model = "test-model"
			return cfg, nil
		},
		SaveConfig: func(cfg config.Config) error {
			fixture.savedConfig = cfg
			return nil
		},
		Instructions: func() (string, error) { return "инструкция", nil },
		SaveInstructions: func(text string) error {
			fixture.savedPrompt = text
			return nil
		},
		Contract: "ФОРМАТ ОТВЕТА",
		Digest: func() (domain.Digest, error) {
			return fixture.digestValue, fixture.digestErr
		},
		MarkRead: func(uid string) (digest.MarkResult, error) {
			fixture.markUID = uid
			return fixture.markResult, fixture.markErr
		},
		RunAsync: func(force bool) error {
			fixture.runCalls++
			return fixture.runErr
		},
		RunActive: func() bool { return fixture.runBusy },
		Selfcheck: func(_ context.Context, includeLLM bool) []Check {
			fixture.selfcheckLLM = includeLLM
			return []Check{{Name: "config", OK: true, Detail: "ok"}}
		},
		Favicon: func() []byte { return []byte("<svg/>") },
		CSS:     func() string { return "body{}" },
		Now:     func() time.Time { return time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC) },
	}
	return New(deps), fixture
}

func do(t *testing.T, server *Server, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	return recorder
}

func TestIndexAndDigest(t *testing.T) {
	server, _ := newServer(t)
	page := do(t, server, http.MethodGet, "/", "", nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "Дайджест") {
		t.Fatalf("index: %d", page.Code)
	}
	payload := do(t, server, http.MethodGet, "/api/digest", "", nil)
	if payload.Code != http.StatusOK {
		t.Fatalf("digest status: %d", payload.Code)
	}
	var digestValue domain.Digest
	if err := json.Unmarshal(payload.Body.Bytes(), &digestValue); err != nil {
		t.Fatalf("digest json: %v", err)
	}
	if digestValue.Total != 1 || digestValue.Revision != 4 {
		t.Fatalf("digest=%+v", digestValue)
	}
}

func TestSettingsAndPrompt(t *testing.T) {
	server, fixture := newServer(t)
	page := do(t, server, http.MethodGet, "/settings", "", nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "Настройки") {
		t.Fatalf("settings: %d", page.Code)
	}
	prompt := do(t, server, http.MethodGet, "/api/prompt", "", nil)
	if prompt.Code != http.StatusOK || !strings.Contains(prompt.Body.String(), "инструкция") {
		t.Fatalf("prompt: %d", prompt.Code)
	}

	body := `{"prompt":"новая инструкция","cutoff":"2026-12-05","max_emails":20,"model":"m2"}`
	if response := do(t, server, http.MethodPost, "/api/prompt", body, nil); response.Code != http.StatusOK {
		t.Fatalf("save: %d %s", response.Code, response.Body.String())
	}
	if fixture.savedPrompt != "новая инструкция" || fixture.savedConfig.CutoffDate != "2026-12-05" {
		t.Fatalf("not saved: %+v", fixture)
	}
	if fixture.savedConfig.MaxEmails != 20 || fixture.savedConfig.LLM.Model != "m2" {
		t.Fatalf("config not saved: %+v", fixture.savedConfig)
	}

	if response := do(t, server, http.MethodPost, "/api/prompt", `{"cutoff":"05.12.2026"}`, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("bad cutoff: %d", response.Code)
	}
	if response := do(t, server, http.MethodPost, "/api/prompt", `{"prompt":"  "}`, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("empty prompt: %d", response.Code)
	}
	if response := do(t, server, http.MethodPost, "/api/prompt", `{"max_emails":101}`, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("bad max: %d", response.Code)
	}
	foreign := do(t, server, http.MethodPost, "/api/prompt", `{"cutoff":""}`, map[string]string{"Origin": "http://evil.example"})
	if foreign.Code != http.StatusForbidden {
		t.Fatalf("foreign origin: %d", foreign.Code)
	}
}

func TestMarkRead(t *testing.T) {
	server, fixture := newServer(t)
	if response := do(t, server, http.MethodPost, "/api/mark", `{"uid":"42"}`, nil); response.Code != http.StatusOK {
		t.Fatalf("mark: %d %s", response.Code, response.Body.String())
	}
	if fixture.markUID != "42" {
		t.Fatalf("uid=%q", fixture.markUID)
	}
	if response := do(t, server, http.MethodPost, "/api/mark", `{}`, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("no uid: %d", response.Code)
	}
	fixture.markErr = os.ErrNotExist
	if response := do(t, server, http.MethodPost, "/api/mark", `{"uid":"404"}`, nil); response.Code != http.StatusNotFound {
		t.Fatalf("not found: %d", response.Code)
	}
	fixture.markErr = nil
	fixture.runBusy = true
	if response := do(t, server, http.MethodPost, "/api/mark", `{"uid":"42"}`, nil); response.Code != http.StatusConflict {
		t.Fatalf("busy: %d", response.Code)
	}
}

func TestRefreshCooldownAndBusy(t *testing.T) {
	server, fixture := newServer(t)
	if response := do(t, server, http.MethodPost, "/api/refresh", "", nil); response.Code != http.StatusAccepted {
		t.Fatalf("first refresh: %d", response.Code)
	}
	if response := do(t, server, http.MethodPost, "/api/refresh", "", nil); response.Code != http.StatusTooManyRequests {
		t.Fatalf("cooldown: %d", response.Code)
	}

	server2, fixture2 := newServer(t)
	fixture2.runBusy = true
	if response := do(t, server2, http.MethodPost, "/api/refresh", "", nil); response.Code != http.StatusConflict {
		t.Fatalf("busy: %d", response.Code)
	}

	server3, fixture3 := newServer(t)
	fixture3.runErr = ErrBusy
	if response := do(t, server3, http.MethodPost, "/api/refresh", "", nil); response.Code != http.StatusConflict {
		t.Fatalf("run busy: %d", response.Code)
	}

	server4, fixture4 := newServer(t)
	fixture4.runErr = errors.New("boom")
	if response := do(t, server4, http.MethodPost, "/api/refresh", "", nil); response.Code != http.StatusInternalServerError {
		t.Fatalf("run error: %d", response.Code)
	}
	if fixture.runCalls != 1 {
		t.Fatalf("run calls=%d", fixture.runCalls)
	}
}

func TestSelfcheck(t *testing.T) {
	server, fixture := newServer(t)
	response := do(t, server, http.MethodPost, "/api/selfcheck", `{"llm":true}`, nil)
	if response.Code != http.StatusOK || !fixture.selfcheckLLM {
		t.Fatalf("selfcheck: %d", response.Code)
	}
	if !strings.Contains(response.Body.String(), "\"ok\":true") {
		t.Fatalf("body=%s", response.Body.String())
	}
	if response := do(t, server, http.MethodPost, "/api/selfcheck", `{`, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("bad json: %d", response.Code)
	}
}

func TestAssetsAndHealth(t *testing.T) {
	server, _ := newServer(t)
	css := do(t, server, http.MethodGet, "/assets/digest.css", "", nil)
	if css.Code != http.StatusOK || !strings.Contains(css.Header().Get("Content-Type"), "text/css") {
		t.Fatalf("css: %d", css.Code)
	}
	icon := do(t, server, http.MethodGet, "/favicon.svg", "", nil)
	if icon.Code != http.StatusOK || !strings.HasPrefix(icon.Body.String(), "<svg") {
		t.Fatalf("favicon: %d", icon.Code)
	}
	health := do(t, server, http.MethodGet, "/health", "", nil)
	if health.Code != http.StatusOK || !strings.Contains(health.Body.String(), "MailLens") {
		t.Fatalf("health: %d", health.Code)
	}
}

func TestLocalRequest(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/", io.NopCloser(strings.NewReader("{}")))
	request.Host = "127.0.0.1:47821"
	if !localRequest(request) {
		t.Fatal("local request rejected")
	}
	request.Header.Set("Origin", "http://evil.example")
	if localRequest(request) {
		t.Fatal("foreign origin accepted")
	}
	request.Header.Del("Origin")
	request.Host = "evil.example:47821"
	if localRequest(request) {
		t.Fatal("foreign host accepted")
	}
}

func TestDecodeJSONRejectsPlainText(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"uid":"1"}`))
	request.Header.Set("Content-Type", "text/plain")
	if _, err := decodeJSON[markPayload](request); err == nil {
		t.Fatal("expected content type error")
	}
}

func TestServerListenAndServe(t *testing.T) {
	server, _ := newServer(t)
	listener, err := server.Listen(0)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	if server.Port() == 0 {
		t.Fatal("port not stored")
	}
	go func() {
		_ = server.Serve(listener)
	}()
	response, err := http.Get("http://" + listener.Addr().String() + "/health")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status=%d", response.StatusCode)
	}
	_ = listener.Close()
}
