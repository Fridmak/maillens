package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// recordedRequest is one request captured by the test server.
type recordedRequest struct {
	method string
	path   string
	header http.Header
	body   []byte
}

// recorder stores requests from handler goroutines.
type recorder struct {
	mu       sync.Mutex
	requests []recordedRequest
}

// capture reads and saves a request.
func (r *recorder) capture(request *http.Request) {
	body, _ := io.ReadAll(request.Body)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requests = append(r.requests, recordedRequest{
		method: request.Method,
		path:   request.URL.Path,
		header: request.Header.Clone(),
		body:   body,
	})
}

// all returns a copy of the captured requests.
func (r *recorder) all() []recordedRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]recordedRequest(nil), r.requests...)
}

// writeJSON sends a JSON response body.
func writeJSON(writer http.ResponseWriter, body string) {
	writer.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(writer, body)
}

func TestNewDefaults(t *testing.T) {
	client := New(Options{APIKey: "test"})
	if client.model != defaultModel {
		t.Fatalf("model = %q, want %q", client.model, defaultModel)
	}
	if client.maxTokens != defaultMaxTokens {
		t.Fatalf("maxTokens = %d, want %d", client.maxTokens, defaultMaxTokens)
	}
	if client.http.Timeout != defaultTimeout {
		t.Fatalf("timeout = %s, want %s", client.http.Timeout, defaultTimeout)
	}
	if client.baseURL != "" {
		t.Fatalf("baseURL = %q, want empty", client.baseURL)
	}
}

func TestNewTrimsBaseURLAndKey(t *testing.T) {
	client := New(Options{
		BaseURL:   "  https://example.com/v1///  ",
		APIKey:    "  sk-test  ",
		Model:     "  model-x  ",
		MaxTokens: 42,
		Timeout:   3 * time.Second,
	})
	if client.baseURL != "https://example.com/v1" {
		t.Fatalf("baseURL = %q", client.baseURL)
	}
	if client.apiKey != "sk-test" {
		t.Fatalf("apiKey = %q", client.apiKey)
	}
	if client.model != "model-x" {
		t.Fatalf("model = %q", client.model)
	}
	if client.maxTokens != 42 {
		t.Fatalf("maxTokens = %d", client.maxTokens)
	}
	if client.http.Timeout != 3*time.Second {
		t.Fatalf("timeout = %s", client.http.Timeout)
	}
}

func TestCompleteAllowsNoKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writeJSON(writer, `{"choices":[{"finish_reason":"stop","message":{"content":"answer"}}]}`)
	}))
	defer server.Close()

	client := New(Options{BaseURL: server.URL, Keyless: true, Model: "free"})
	result, err := client.Complete(context.Background(), "prompt")
	if err != nil || result.Content != "answer" {
		t.Fatalf("Complete = %q, %v", result.Content, err)
	}
}

func TestCompleteSuccess(t *testing.T) {
	rec := &recorder{}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		rec.capture(request)
		writeJSON(writer, `{
			"model": "answer-model",
			"choices": [{"finish_reason": "stop", "message": {"content": "answer"}}],
			"usage": {"prompt_tokens": 11, "completion_tokens": 7, "total_tokens": 18},
			"opencode": {"list_cost": 0.0042}
		}`)
	}))
	defer server.Close()

	client := New(Options{
		BaseURL:   server.URL + "/",
		APIKey:    "sk-test",
		Model:     "request-model",
		MaxTokens: 500,
		Timeout:   5 * time.Second,
	})
	result, err := client.Complete(context.Background(), "prompt text")
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if result.Content != "answer" {
		t.Fatalf("content = %q", result.Content)
	}
	if result.Model != "answer-model" {
		t.Fatalf("model = %q", result.Model)
	}
	if result.Usage != (Usage{PromptTokens: 11, CompletionTokens: 7, TotalTokens: 18}) {
		t.Fatalf("usage = %+v", result.Usage)
	}
	if result.Cost != 0.0042 {
		t.Fatalf("cost = %v", result.Cost)
	}

	requests := rec.all()
	if len(requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(requests))
	}
	request := requests[0]
	if request.method != http.MethodPost {
		t.Fatalf("method = %q", request.method)
	}
	if request.path != "/chat/completions" {
		t.Fatalf("path = %q", request.path)
	}
	if got := request.header.Get("Authorization"); got != "Bearer sk-test" {
		t.Fatalf("Authorization = %q", got)
	}
	if got := request.header.Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := request.header.Get("User-Agent"); got != userAgent {
		t.Fatalf("User-Agent = %q", got)
	}
	if got := request.header.Get("x-opencode-session"); got != sessionHeader {
		t.Fatalf("x-opencode-session = %q", got)
	}

	var payload struct {
		Model       string  `json:"model"`
		Temperature float64 `json:"temperature"`
		MaxTokens   int     `json:"max_tokens"`
		Messages    []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(request.body, &payload); err != nil {
		t.Fatalf("decode request: %v", err)
	}
	if payload.Model != "request-model" {
		t.Fatalf("request model = %q", payload.Model)
	}
	if payload.Temperature != 0 {
		t.Fatalf("temperature = %v", payload.Temperature)
	}
	if payload.MaxTokens != 500 {
		t.Fatalf("max_tokens = %d", payload.MaxTokens)
	}
	if len(payload.Messages) != 1 ||
		payload.Messages[0].Role != "user" ||
		payload.Messages[0].Content != "prompt text" {
		t.Fatalf("messages = %+v", payload.Messages)
	}
}

func TestCompleteRetriesEmptyAnswer(t *testing.T) {
	var mu sync.Mutex
	var budgets []int
	var attempts int
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var payload struct {
			MaxTokens int `json:"max_tokens"`
		}
		_ = json.NewDecoder(request.Body).Decode(&payload)
		mu.Lock()
		attempts++
		budgets = append(budgets, payload.MaxTokens)
		attempt := attempts
		mu.Unlock()
		if attempt == 1 {
			writeJSON(writer, `{
				"model": "m",
				"choices": [{"finish_reason": "stop", "message": {"content": "   "}}],
				"usage": {"prompt_tokens": 1, "completion_tokens": 2, "total_tokens": 3},
				"opencode": {"list_cost": 0.5}
			}`)
			return
		}
		writeJSON(writer, `{
			"model": "m",
			"choices": [{"finish_reason": "stop", "message": {"content": "ok"}}],
			"usage": {"prompt_tokens": 10, "completion_tokens": 20, "total_tokens": 30},
			"opencode": {"list_cost": 1.25}
		}`)
	}))
	defer server.Close()

	client := New(Options{APIKey: "test", BaseURL: server.URL, Model: "m", MaxTokens: 100, Timeout: 5 * time.Second})
	result, err := client.Complete(context.Background(), "prompt")
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if result.Content != "ok" {
		t.Fatalf("content = %q", result.Content)
	}
	if result.Usage != (Usage{PromptTokens: 11, CompletionTokens: 22, TotalTokens: 33}) {
		t.Fatalf("usage = %+v", result.Usage)
	}
	if result.Cost != 1.75 {
		t.Fatalf("cost = %v", result.Cost)
	}
	mu.Lock()
	defer mu.Unlock()
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
	if len(budgets) != 2 || budgets[0] != 100 || budgets[1] != 200 {
		t.Fatalf("budgets = %v, want [100 200]", budgets)
	}
}

func TestCompleteRetriesTruncatedAnswer(t *testing.T) {
	var mu sync.Mutex
	var attempts int
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		mu.Lock()
		attempts++
		attempt := attempts
		mu.Unlock()
		if attempt == 1 {
			writeJSON(writer, `{
				"choices": [{"finish_reason": "length", "message": {"content": "partial"}}],
				"usage": {"prompt_tokens": 2, "completion_tokens": 1, "total_tokens": 3}
			}`)
			return
		}
		writeJSON(writer, `{
			"choices": [{"finish_reason": "stop", "message": {"content": "complete"}}],
			"usage": {"prompt_tokens": 4, "completion_tokens": 2, "total_tokens": 6}
		}`)
	}))
	defer server.Close()

	client := New(Options{APIKey: "test", BaseURL: server.URL, Model: "m", MaxTokens: 50, Timeout: 5 * time.Second})
	result, err := client.Complete(context.Background(), "prompt")
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if result.Content != "complete" {
		t.Fatalf("content = %q", result.Content)
	}
	if result.Usage != (Usage{PromptTokens: 6, CompletionTokens: 3, TotalTokens: 9}) {
		t.Fatalf("usage = %+v", result.Usage)
	}
	mu.Lock()
	defer mu.Unlock()
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
}

func TestCompleteRetryStaysInsideCap(t *testing.T) {
	var mu sync.Mutex
	var budgets []int
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var payload struct {
			MaxTokens int `json:"max_tokens"`
		}
		_ = json.NewDecoder(request.Body).Decode(&payload)
		mu.Lock()
		budgets = append(budgets, payload.MaxTokens)
		mu.Unlock()
		writeJSON(writer, `{"choices": [{"finish_reason": "length", "message": {"content": "part"}}]}`)
	}))
	defer server.Close()

	client := New(Options{
		BaseURL: server.URL, Model: "free", APIKey: "test", MaxTokens: 1500, MaxTokensCap: 1500,
		Timeout: 5 * time.Second,
	})
	if _, err := client.Complete(context.Background(), "prompt"); err == nil {
		t.Fatal("expected the truncated answer to fail after the retry")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(budgets) != 2 || budgets[0] != 1500 || budgets[1] != 1500 {
		t.Fatalf("budgets = %v, want [1500 1500]", budgets)
	}
}

func TestCompleteRetryUsesTheCapNotDouble(t *testing.T) {
	var mu sync.Mutex
	var budgets []int
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var payload struct {
			MaxTokens int `json:"max_tokens"`
		}
		_ = json.NewDecoder(request.Body).Decode(&payload)
		mu.Lock()
		budgets = append(budgets, payload.MaxTokens)
		mu.Unlock()
		writeJSON(writer, `{"choices": [{"finish_reason": "length", "message": {"content": "part"}}]}`)
	}))
	defer server.Close()

	client := New(Options{
		BaseURL: server.URL, Model: "m", APIKey: "test", MaxTokens: 1500, MaxTokensCap: 2000,
		Timeout: 5 * time.Second,
	})
	_, _ = client.Complete(context.Background(), "prompt")
	mu.Lock()
	defer mu.Unlock()
	if len(budgets) != 2 || budgets[0] != 1500 || budgets[1] != 2000 {
		t.Fatalf("budgets = %v, want [1500 2000]", budgets)
	}
}

func TestCompletePacesEveryAttempt(t *testing.T) {
	var mu sync.Mutex
	var times []time.Time
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		mu.Lock()
		times = append(times, time.Now())
		mu.Unlock()
		writeJSON(writer, `{"choices": [{"finish_reason": "stop", "message": {"content": ""}}]}`)
	}))
	defer server.Close()

	client := New(Options{
		BaseURL: server.URL, Model: "m", APIKey: "test", Timeout: 5 * time.Second,
		MinInterval: 100 * time.Millisecond,
	})
	if _, err := client.Complete(context.Background(), "prompt"); err == nil {
		t.Fatal("expected an empty completion error")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(times) != 2 {
		t.Fatalf("attempts = %d, want 2", len(times))
	}
	if gap := times[1].Sub(times[0]); gap < 90*time.Millisecond {
		t.Fatalf("retry started after %s, want the configured pause", gap)
	}
}

func TestCompleteRateLimited(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(writer, "slow down")
	}))
	defer server.Close()

	client := New(Options{APIKey: "test", BaseURL: server.URL, Model: "m", Timeout: 5 * time.Second})
	_, err := client.Complete(context.Background(), "prompt")
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("error = %v, want ErrRateLimited", err)
	}
	if !strings.Contains(err.Error(), "429") {
		t.Fatalf("error = %v, want the status", err)
	}
}

func TestCompletePaymentRequiredIsRateLimited(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusPaymentRequired)
		_, _ = io.WriteString(writer, `{"code":"FREE_LIMIT"}`)
	}))
	defer server.Close()

	client := New(Options{APIKey: "test", BaseURL: server.URL, Model: "m", Timeout: 5 * time.Second})
	if _, err := client.Complete(context.Background(), "prompt"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("error = %v, want ErrRateLimited", err)
	}
}

func TestCompleteBeforeRequestHook(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests++
		writeJSON(writer, `{"choices": [{"finish_reason": "stop", "message": {"content": "ok"}}]}`)
	}))
	defer server.Close()

	stop := errors.New("quota")
	client := New(Options{
		BaseURL: server.URL, Model: "m", APIKey: "test", Timeout: 5 * time.Second,
		BeforeRequest: func(context.Context) error { return stop },
	})
	_, err := client.Complete(context.Background(), "prompt")
	if !errors.Is(err, stop) {
		t.Fatalf("error = %v, want the hook error", err)
	}
	if requests != 0 {
		t.Fatalf("requests = %d, want 0", requests)
	}
}
func TestCompleteEmptyAnswerTwice(t *testing.T) {
	var mu sync.Mutex
	var attempts int
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		mu.Lock()
		attempts++
		mu.Unlock()
		writeJSON(writer, `{"choices": [{"finish_reason": "stop", "message": {"content": ""}}]}`)
	}))
	defer server.Close()

	client := New(Options{APIKey: "test", BaseURL: server.URL, Timeout: 5 * time.Second})
	_, err := client.Complete(context.Background(), "prompt")
	if err == nil || !strings.Contains(err.Error(), "empty completion after retry") {
		t.Fatalf("error = %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
}

func TestCompleteTruncatedTwice(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writeJSON(writer, `{"choices": [{"finish_reason": "length", "message": {"content": "part"}}]}`)
	}))
	defer server.Close()

	client := New(Options{APIKey: "test", BaseURL: server.URL, Timeout: 5 * time.Second})
	_, err := client.Complete(context.Background(), "prompt")
	if err == nil || !strings.Contains(err.Error(), "still truncated after retry") {
		t.Fatalf("error = %v", err)
	}
}

func TestCompleteHTTPError(t *testing.T) {
	body := strings.Repeat("ф", 400)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(writer, body)
	}))
	defer server.Close()

	client := New(Options{APIKey: "test", BaseURL: server.URL, Timeout: 5 * time.Second})
	_, err := client.Complete(context.Background(), "prompt")
	if err == nil {
		t.Fatal("expected an error")
	}
	message := err.Error()
	if !strings.Contains(message, "503") {
		t.Fatalf("error = %q, want status 503", message)
	}
	if !strings.Contains(message, strings.Repeat("ф", errorBodyLimit)) {
		t.Fatalf("error body was not included: %q", message)
	}
	if strings.Contains(message, strings.Repeat("ф", errorBodyLimit+1)) {
		t.Fatalf("error body exceeds %d characters: %q", errorBodyLimit, message)
	}
}

func TestCompleteHTTPErrorWithoutBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusBadGateway)
	}))
	defer server.Close()

	client := New(Options{APIKey: "test", BaseURL: server.URL, Timeout: 5 * time.Second})
	_, err := client.Complete(context.Background(), "prompt")
	if err == nil || !strings.Contains(err.Error(), "502 Bad Gateway") {
		t.Fatalf("error = %v", err)
	}
}

func TestCompleteBrokenJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writeJSON(writer, `{"choices": [`)
	}))
	defer server.Close()

	client := New(Options{APIKey: "test", BaseURL: server.URL, Timeout: 5 * time.Second})
	_, err := client.Complete(context.Background(), "prompt")
	if err == nil || !strings.Contains(err.Error(), "decode response") {
		t.Fatalf("error = %v", err)
	}
}

func TestCompleteRetryThenHTTPErrorKeepsUsage(t *testing.T) {
	var mu sync.Mutex
	var attempts int
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		mu.Lock()
		attempts++
		attempt := attempts
		mu.Unlock()
		if attempt == 1 {
			writeJSON(writer, `{
				"choices": [{"finish_reason": "stop", "message": {"content": ""}}],
				"usage": {"prompt_tokens": 1, "completion_tokens": 2, "total_tokens": 3},
				"opencode": {"list_cost": 0.25}
			}`)
			return
		}
		writer.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(writer, "boom")
	}))
	defer server.Close()

	client := New(Options{APIKey: "test", BaseURL: server.URL, Timeout: 5 * time.Second})
	result, err := client.Complete(context.Background(), "prompt")
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("error = %v", err)
	}
	if result.Usage != (Usage{PromptTokens: 1, CompletionTokens: 2, TotalTokens: 3}) {
		t.Fatalf("usage = %+v", result.Usage)
	}
	if result.Cost != 0.25 {
		t.Fatalf("cost = %v", result.Cost)
	}
}

func TestCompleteFallsBackToConfiguredModel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writeJSON(writer, `{"choices": [{"finish_reason": "stop", "message": {"content": "ok"}}]}`)
	}))
	defer server.Close()

	client := New(Options{APIKey: "test", BaseURL: server.URL, Model: "configured", Timeout: 5 * time.Second})
	result, err := client.Complete(context.Background(), "prompt")
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if result.Model != "configured" {
		t.Fatalf("model = %q", result.Model)
	}
	if result.Usage != (Usage{}) || result.Cost != 0 {
		t.Fatalf("usage = %+v, cost = %v", result.Usage, result.Cost)
	}
}

func TestCompleteRequestError(t *testing.T) {
	client := New(Options{BaseURL: "://bad", APIKey: "test", Timeout: time.Second})
	_, err := client.Complete(context.Background(), "prompt")
	if err == nil || !strings.Contains(err.Error(), "create request") {
		t.Fatalf("error = %v", err)
	}
}

func TestCompleteTimeout(t *testing.T) {
	// The client gives up after the timeout, while the handler keeps the
	// connection open until release is closed in cleanup.
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		<-release
	}))
	t.Cleanup(func() {
		close(release)
		server.Close()
	})

	client := New(Options{BaseURL: server.URL, APIKey: "test", Timeout: 25 * time.Millisecond})
	_, err := client.Complete(context.Background(), "prompt")
	if err == nil || !strings.Contains(err.Error(), "send request") {
		t.Fatalf("error = %v", err)
	}
}

func TestModelsSuccess(t *testing.T) {
	rec := &recorder{}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		rec.capture(request)
		writeJSON(writer, `{"data":[
			{"id": "model-b"},
			{"id": "model-a"},
			{"id": "model-b"},
			{"id": "   "},
			{"id": ""}
		]}`)
	}))
	defer server.Close()

	client := New(Options{BaseURL: server.URL + "/", APIKey: "sk-test", Timeout: 5 * time.Second})
	models, err := client.Models(context.Background())
	if err != nil {
		t.Fatalf("Models: %v", err)
	}
	if len(models) != 2 || models[0] != "model-a" || models[1] != "model-b" {
		t.Fatalf("models = %v", models)
	}

	requests := rec.all()
	if len(requests) != 1 {
		t.Fatalf("requests = %d", len(requests))
	}
	request := requests[0]
	if request.method != http.MethodGet || request.path != "/models" {
		t.Fatalf("request = %s %s", request.method, request.path)
	}
	if got := request.header.Get("Authorization"); got != "Bearer sk-test" {
		t.Fatalf("Authorization = %q", got)
	}
	if got := request.header.Get("Accept"); got != "application/json" {
		t.Fatalf("Accept = %q", got)
	}
	if len(request.body) != 0 {
		t.Fatalf("body = %q, want empty", request.body)
	}
}

func TestModelsAlternativeShapes(t *testing.T) {
	cases := []struct {
		name string
		body string
		want []string
	}{
		{"strings", `{"models":["z-model","a-model","a-model",""]}`, []string{"a-model", "z-model"}},
		{"objects", `{"models":[{"id":"m-model"},{"id":"b-model"}]}`, []string{"b-model", "m-model"}},
		{"both", `{"data":[{"id":"data-model"}],"models":["list-model"]}`, []string{"data-model", "list-model"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				writeJSON(writer, testCase.body)
			}))
			defer server.Close()

			client := New(Options{BaseURL: server.URL, APIKey: "sk-test", Timeout: 5 * time.Second})
			models, err := client.Models(context.Background())
			if err != nil {
				t.Fatalf("Models: %v", err)
			}
			if strings.Join(models, ",") != strings.Join(testCase.want, ",") {
				t.Fatalf("models = %v, want %v", models, testCase.want)
			}
		})
	}
}

func TestModelsEmptyList(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writeJSON(writer, `{"data":[]}`)
	}))
	defer server.Close()

	client := New(Options{BaseURL: server.URL, APIKey: "sk-test", Timeout: 5 * time.Second})
	models, err := client.Models(context.Background())
	if err != nil {
		t.Fatalf("Models: %v", err)
	}
	if len(models) != 0 {
		t.Fatalf("models = %v", models)
	}
}

func TestModelsUnauthorized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(writer, "unauthorized key sk-test")
	}))
	defer server.Close()

	client := New(Options{BaseURL: server.URL, APIKey: "sk-test", Timeout: 5 * time.Second})
	_, err := client.Models(context.Background())
	if err == nil {
		t.Fatal("expected an error")
	}
	message := err.Error()
	if !strings.Contains(message, "401") {
		t.Fatalf("error = %q, want the status", message)
	}
	if strings.Contains(message, "sk-test") || strings.Contains(message, "unauthorized") {
		t.Fatalf("error leaks the key or the body: %q", message)
	}
}

func TestModelsBrokenJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writeJSON(writer, `{"data": [`)
	}))
	defer server.Close()

	client := New(Options{BaseURL: server.URL, APIKey: "sk-test", Timeout: 5 * time.Second})
	_, err := client.Models(context.Background())
	if err == nil || !strings.Contains(err.Error(), "decode models") {
		t.Fatalf("error = %v", err)
	}
}

func TestModelsUnexpectedEntry(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writeJSON(writer, `{"models":[42]}`)
	}))
	defer server.Close()

	client := New(Options{BaseURL: server.URL, APIKey: "sk-test", Timeout: 5 * time.Second})
	_, err := client.Models(context.Background())
	if err == nil || !strings.Contains(err.Error(), "unexpected models entry") {
		t.Fatalf("error = %v", err)
	}
}

func TestModelsTooLarge(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = io.WriteString(writer, strings.Repeat("x", modelsBodyLimit+1))
	}))
	defer server.Close()

	client := New(Options{BaseURL: server.URL, APIKey: "sk-test", Timeout: 5 * time.Second})
	_, err := client.Models(context.Background())
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("error = %v", err)
	}
}

func TestModelsRefusesForeignRedirect(t *testing.T) {
	foreignCalled := make(chan struct{}, 1)
	foreign := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		foreignCalled <- struct{}{}
		writeJSON(writer, `{"data":[{"id":"leak"}]}`)
	}))
	defer foreign.Close()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		http.Redirect(writer, request, foreign.URL+"/models", http.StatusTemporaryRedirect)
	}))
	defer server.Close()

	client := New(Options{BaseURL: server.URL, APIKey: "sk-test", Timeout: 5 * time.Second})
	_, err := client.Models(context.Background())
	if err == nil || !strings.Contains(err.Error(), "redirect to another host refused") {
		t.Fatalf("error = %v", err)
	}
	select {
	case <-foreignCalled:
		t.Fatal("the key was sent to a foreign host")
	default:
	}
}

func TestModelsRequiresKey(t *testing.T) {
	client := New(Options{BaseURL: "https://example.com/v1", Timeout: time.Second})
	_, err := client.Models(context.Background())
	if !errors.Is(err, ErrMissingAPIKey) {
		t.Fatalf("error = %v, want ErrMissingAPIKey", err)
	}
}

func TestModelsUnsupportedProvider(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests++
		_, _ = io.WriteString(writer, "# Models")
	}))
	defer server.Close()

	client := New(Options{
		BaseURL: server.URL, Keyless: true, ModelsUnsupported: true, Timeout: time.Second,
	})
	if _, err := client.Models(context.Background()); !errors.Is(err, ErrModelsUnsupported) {
		t.Fatalf("error = %v, want ErrModelsUnsupported", err)
	}
	if requests != 0 {
		t.Fatalf("requests = %d, want no HTTP call", requests)
	}
}

func TestModelsMarkdownBodyIsUnsupported(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "text/markdown")
		_, _ = io.WriteString(writer, "# Available models\n\n- openai-fast\n")
	}))
	defer server.Close()

	client := New(Options{BaseURL: server.URL, Keyless: true, Timeout: time.Second})
	if _, err := client.Models(context.Background()); !errors.Is(err, ErrModelsUnsupported) {
		t.Fatalf("error = %v, want ErrModelsUnsupported", err)
	}
}

func TestModelsRequestErrors(t *testing.T) {
	empty := New(Options{APIKey: "sk-test", Timeout: time.Second})
	if _, err := empty.Models(context.Background()); err == nil || !strings.Contains(err.Error(), "base url is empty") {
		t.Fatalf("empty base url error = %v", err)
	}
	broken := New(Options{BaseURL: "://bad", APIKey: "sk-test", Timeout: time.Second})
	if _, err := broken.Models(context.Background()); err == nil || !strings.Contains(err.Error(), "create models request") {
		t.Fatalf("broken base url error = %v", err)
	}
}
