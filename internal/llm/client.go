// Package llm calls an OpenAI-compatible chat completions API and turns the
// answer into digest items for MailLens.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// defaultModel is used when Options.Model is empty.
	defaultModel = "deepseek-v4.1-flash"
	// defaultMaxTokens is used when Options.MaxTokens is not positive.
	defaultMaxTokens = 12000
	// defaultTimeout bounds one HTTP attempt when Options.Timeout is not
	// positive.
	defaultTimeout = 180 * time.Second
	// errorBodyLimit is the maximum number of characters of an HTTP error body
	// included in the returned error.
	errorBodyLimit = 300
	// maxResponseBytes bounds a successful response body.
	maxResponseBytes = 8 << 20
	// modelsTimeout bounds one model list request.
	modelsTimeout = 20 * time.Second
	// modelsBodyLimit bounds a successful model list response body.
	modelsBodyLimit = 1 << 20
	// userAgent identifies MailLens to the API.
	userAgent = "MailLens-Go/1.0"
	// sessionHeader groups all requests made by this application.
	sessionHeader = "maillens"
)

// ErrMissingAPIKey means the client has no key to authenticate with.
var ErrMissingAPIKey = errors.New("llm: api key is not configured")

// ErrRateLimited means the provider refused the request because of a quota or
// rate limit. The caller should stop calling the model for now and use the
// local classifier.
var ErrRateLimited = errors.New("llm: provider rate limit reached")

// ErrModelsUnsupported means the provider does not expose a JSON model list.
// The settings page falls back to manual input and preset suggestions.
var ErrModelsUnsupported = errors.New("llm: provider does not list models")

// ErrQuotaExceeded means the local daily request cap for a free provider is
// used up. The application stops calling the model and uses the local
// classifier until the next day.
var ErrQuotaExceeded = errors.New("llm: local free request limit reached")

// Options configures a Client.
type Options struct {
	// BaseURL is the API root without a trailing slash, for example
	// "https://opencode.ai/inference/go/v1".
	BaseURL string
	// APIKey is sent as a Bearer token.
	APIKey string
	// Model is the model name sent with every request. Empty means
	// defaultModel.
	Model string
	// MaxTokens is the reply budget of the first attempt. Non-positive values
	// mean defaultMaxTokens.
	MaxTokens int
	// MaxTokensCap is the absolute ceiling of any single attempt, including
	// the retry. Zero means no extra cap, so the retry may double MaxTokens.
	// A profile that declares a provider limit passes that value here.
	MaxTokensCap int
	// Timeout bounds one HTTP attempt. Non-positive values mean
	// defaultTimeout.
	Timeout time.Duration
	// Keyless allows requests without a bearer token.
	Keyless bool
	// MinInterval is the minimum pause before every HTTP attempt, including
	// the retry. Zero disables pacing.
	MinInterval time.Duration
	// ModelsUnsupported marks a provider whose GET /models does not return
	// JSON; Models then reports ErrModelsUnsupported without a request.
	ModelsUnsupported bool
	// BeforeRequest is called before every HTTP attempt. A non-nil error
	// aborts that attempt and is returned wrapped. The application uses it to
	// count and cap requests to the free provider.
	BeforeRequest func(ctx context.Context) error
}

// Usage is the token accounting reported by the API.
type Usage struct {
	// PromptTokens is the number of tokens in the prompt.
	PromptTokens int
	// CompletionTokens is the number of generated tokens.
	CompletionTokens int
	// TotalTokens is the sum reported by the API.
	TotalTokens int
}

// Result is a model answer together with its accounting data.
type Result struct {
	// Content is the assistant message text.
	Content string
	// Usage is the sum over every attempt that reached the API.
	Usage Usage
	// Cost is the sum of opencode.list_cost over every attempt, in the
	// billing units of the API.
	Cost float64
	// Model is the model reported by the API, or the configured model when the
	// response omits it.
	Model string
}

// Client is an OpenAI-compatible chat completions client. It is safe for
// concurrent use.
type Client struct {
	baseURL           string
	apiKey            string
	model             string
	maxTokens         int
	maxTokensCap      int
	http              *http.Client
	keyless           bool
	modelsUnsupported bool
	beforeRequest     func(ctx context.Context) error
	minInterval       time.Duration
	paceMu            sync.Mutex
	lastCall          time.Time
}

// New returns a client with defaults applied to zero-valued options.
func New(opts Options) *Client {
	baseURL := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	model := strings.TrimSpace(opts.Model)
	if model == "" {
		model = defaultModel
	}
	maxTokens := opts.MaxTokens
	if maxTokens <= 0 {
		maxTokens = defaultMaxTokens
	}
	maxTokensCap := opts.MaxTokensCap
	if maxTokensCap > 0 && maxTokens > maxTokensCap {
		maxTokens = maxTokensCap
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	return &Client{
		baseURL:           baseURL,
		apiKey:            strings.TrimSpace(opts.APIKey),
		model:             model,
		maxTokens:         maxTokens,
		maxTokensCap:      maxTokensCap,
		keyless:           opts.Keyless,
		modelsUnsupported: opts.ModelsUnsupported,
		beforeRequest:     opts.BeforeRequest,
		minInterval:       opts.MinInterval,
		http: &http.Client{
			Timeout: timeout,
			// A redirect must not send the bearer token and mail text to another
			// host or downgrade the connection to plain HTTP.
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) == 0 {
					return nil
				}
				if req.URL.Host != via[0].URL.Host {
					return errors.New("llm: redirect to another host refused")
				}
				if req.URL.Scheme != "https" {
					loopback := req.URL.Hostname() == "127.0.0.1" || req.URL.Hostname() == "localhost"
					if !(req.URL.Scheme == "http" && loopback) {
						return errors.New("llm: redirect downgrades to http")
					}
				}
				return nil
			},
		},
	}
}

// pace waits until the next allowed call and records the start time.
func (c *Client) pace(ctx context.Context) error {
	if c.minInterval <= 0 {
		return nil
	}
	c.paceMu.Lock()
	wait := c.minInterval - time.Since(c.lastCall)
	if wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			c.paceMu.Unlock()
			return ctx.Err()
		case <-timer.C:
		}
	}
	c.lastCall = time.Now()
	c.paceMu.Unlock()
	return nil
}

// Complete sends prompt and returns the assistant answer.
//
// When the answer is empty or was cut off by the token limit, Complete retries
// once with a larger budget, bounded by MaxTokensCap, and sums usage and cost
// over both attempts. A non-2xx response, a transport error or a malformed
// response is returned as an error; HTTP error bodies are included up to 300
// characters. When the error is not nil, the returned Result may still carry
// the content and accounting data of the attempts that reached the API.
func (c *Client) Complete(ctx context.Context, prompt string) (Result, error) {
	if c.apiKey == "" && !c.keyless {
		return Result{}, ErrMissingAPIKey
	}
	total := Result{Model: c.model}
	for attempt := 0; attempt < 2; attempt++ {
		result, retry, err := c.completeOnce(ctx, prompt, c.attemptBudget(attempt))
		total.Usage.PromptTokens += result.Usage.PromptTokens
		total.Usage.CompletionTokens += result.Usage.CompletionTokens
		total.Usage.TotalTokens += result.Usage.TotalTokens
		total.Cost += result.Cost
		if result.Model != "" {
			total.Model = result.Model
		}
		total.Content = result.Content
		if err != nil {
			return total, err
		}
		if !retry {
			return total, nil
		}
	}
	if strings.TrimSpace(total.Content) == "" {
		return total, fmt.Errorf("llm: empty completion after retry")
	}
	return total, fmt.Errorf("llm: completion still truncated after retry")
}

// attemptBudget returns the reply budget of one attempt.
//
// The retry may double the first budget, but never above MaxTokensCap: a
// provider that declared 1500 tokens must not receive 3000.
func (c *Client) attemptBudget(attempt int) int {
	budget := c.maxTokens
	for index := 1; index <= attempt; index++ {
		budget *= 2
		if c.maxTokensCap > 0 && budget > c.maxTokensCap {
			return c.maxTokensCap
		}
	}
	return budget
}

// completeOnce sends one request and reports whether the answer requires
// another attempt with a larger token budget.
//
// The pause and the BeforeRequest hook run before every attempt, so a retry
// is paced and counted exactly like the first request.
func (c *Client) completeOnce(ctx context.Context, prompt string, maxTokens int) (Result, bool, error) {
	if c.beforeRequest != nil {
		if err := c.beforeRequest(ctx); err != nil {
			return Result{}, false, fmt.Errorf("llm: request refused: %w", err)
		}
	}
	if err := c.pace(ctx); err != nil {
		return Result{}, false, err
	}
	payload, err := json.Marshal(chatRequest{
		Model:       c.model,
		Messages:    []chatMessage{{Role: "user", Content: prompt}},
		Temperature: 0,
		MaxTokens:   maxTokens,
	})
	if err != nil {
		return Result{}, false, fmt.Errorf("llm: encode request: %w", err)
	}
	request, err := http.NewRequestWithContext(
		ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(payload),
	)
	if err != nil {
		return Result{}, false, fmt.Errorf("llm: create request: %w", err)
	}
	if c.apiKey != "" {
		request.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", userAgent)
	request.Header.Set("x-opencode-session", sessionHeader)

	response, err := c.http.Do(request)
	if err != nil {
		return Result{}, false, fmt.Errorf("llm: send request: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		detail := readErrorBody(response.Body)
		if response.StatusCode == http.StatusTooManyRequests || response.StatusCode == http.StatusPaymentRequired {
			// 429 is the standard rate limit; some providers use 402 for an
			// exhausted free quota.
			if detail == "" {
				return Result{}, false, fmt.Errorf("%w: http %s", ErrRateLimited, response.Status)
			}
			return Result{}, false, fmt.Errorf("%w: http %s: %s", ErrRateLimited, response.Status, detail)
		}
		if detail == "" {
			return Result{}, false, fmt.Errorf("llm: http %s", response.Status)
		}
		return Result{}, false, fmt.Errorf("llm: http %s: %s", response.Status, detail)
	}

	data, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return Result{}, false, fmt.Errorf("llm: read response: %w", err)
	}
	if len(data) > maxResponseBytes {
		return Result{}, false, fmt.Errorf("llm: response exceeds %d bytes", maxResponseBytes)
	}
	var body chatResponse
	if err := json.Unmarshal(data, &body); err != nil {
		return Result{}, false, fmt.Errorf("llm: decode response: %w", err)
	}

	result := Result{
		Usage: Usage{
			PromptTokens:     body.Usage.PromptTokens,
			CompletionTokens: body.Usage.CompletionTokens,
			TotalTokens:      body.Usage.TotalTokens,
		},
		Model: c.model,
	}
	if body.Model != "" {
		result.Model = body.Model
	}
	if body.OpenCode.ListCost != nil {
		result.Cost = *body.OpenCode.ListCost
	}

	choice := chatChoice{}
	if len(body.Choices) > 0 {
		choice = body.Choices[0]
	}
	result.Content = choice.Message.Content
	retry := strings.EqualFold(choice.FinishReason, "length") ||
		strings.TrimSpace(result.Content) == ""
	return result, retry, nil
}

// Models returns the model identifiers the provider advertises.
//
// It calls GET <base_url>/models with the configured bearer token and accepts
// the OpenAI shape {"data":[{"id":"..."}]} as well as {"models":["..."]} and
// {"models":[{"id":"..."}]}. Empty identifiers are dropped, the rest is sorted
// and de-duplicated. One request is bounded to 20 seconds and to a 1 MiB
// response. A non-2xx status returns an error that names the status only, so
// neither the API key nor the provider body reaches the caller.
//
// A provider marked ModelsUnsupported returns ErrModelsUnsupported without a
// request. A body that is not JSON at all is classified the same way: some
// keyless endpoints answer GET /models with Markdown, and that is a missing
// feature, not a corrupt response.
func (c *Client) Models(ctx context.Context) ([]string, error) {
	if c.modelsUnsupported {
		return nil, ErrModelsUnsupported
	}
	if c.apiKey == "" && !c.keyless {
		return nil, ErrMissingAPIKey
	}
	if c.baseURL == "" {
		return nil, errors.New("llm: base url is empty")
	}
	ctx, cancel := context.WithTimeout(ctx, modelsTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/models", nil)
	if err != nil {
		return nil, fmt.Errorf("llm: create models request: %w", err)
	}
	if c.apiKey != "" {
		request.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", userAgent)
	request.Header.Set("x-opencode-session", sessionHeader)

	response, err := c.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("llm: list models: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("llm: models http %s", response.Status)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, modelsBodyLimit+1))
	if err != nil {
		return nil, fmt.Errorf("llm: read models: %w", err)
	}
	if len(data) > modelsBodyLimit {
		return nil, fmt.Errorf("llm: models response exceeds %d bytes", modelsBodyLimit)
	}
	models, err := decodeModels(data)
	if err != nil {
		return nil, err
	}
	return models, nil
}

// modelsResponse is the subset of the model list response used by the client.
type modelsResponse struct {
	Data   []modelEntry      `json:"data"`
	Models []json.RawMessage `json:"models"`
}

// modelEntry is one object-shaped entry of a model list.
type modelEntry struct {
	ID string `json:"id"`
}

// decodeModels extracts sorted, unique, non-empty model identifiers.
//
// Both response shapes are accepted: entries under "data" are objects, while
// "models" may hold plain strings or objects. Any other entry shape is an
// error, so a changed provider contract does not silently produce an empty
// suggestion list.
func decodeModels(data []byte) ([]string, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || (trimmed[0] != '{' && trimmed[0] != '[') {
		return nil, ErrModelsUnsupported
	}
	var body modelsResponse
	if err := json.Unmarshal(data, &body); err != nil {
		return nil, fmt.Errorf("llm: decode models: %w", err)
	}
	seen := make(map[string]struct{}, len(body.Data)+len(body.Models))
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		seen[id] = struct{}{}
	}
	for _, entry := range body.Data {
		add(entry.ID)
	}
	for _, raw := range body.Models {
		var id string
		if err := json.Unmarshal(raw, &id); err == nil {
			add(id)
			continue
		}
		var entry modelEntry
		if err := json.Unmarshal(raw, &entry); err != nil {
			return nil, fmt.Errorf("llm: unexpected models entry %s", raw)
		}
		add(entry.ID)
	}
	models := make([]string, 0, len(seen))
	for id := range seen {
		models = append(models, id)
	}
	sort.Strings(models)
	return models, nil
}

// readErrorBody returns a printable prefix of an HTTP error body.
func readErrorBody(reader io.Reader) string {
	data, err := io.ReadAll(io.LimitReader(reader, errorBodyLimit*4))
	if err != nil && len(data) == 0 {
		return ""
	}
	text := strings.TrimSpace(strings.ToValidUTF8(string(data), ""))
	runes := []rune(text)
	if len(runes) > errorBodyLimit {
		return string(runes[:errorBodyLimit]) + "…"
	}
	return text
}

// chatRequest is the JSON body of a chat completions request.
type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
	MaxTokens   int           `json:"max_tokens"`
}

// chatMessage is one entry of the messages array.
type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// chatChoice is one answer variant returned by the API.
type chatChoice struct {
	Message struct {
		Content string `json:"content"`
	} `json:"message"`
	FinishReason string `json:"finish_reason"`
}

// chatResponse is the subset of the API response used by the client.
type chatResponse struct {
	Model   string       `json:"model"`
	Choices []chatChoice `json:"choices"`
	Usage   struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
	OpenCode struct {
		ListCost *float64 `json:"list_cost"`
	} `json:"opencode"`
}
