package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/llm"
)

// TestLLMAdapterKeepsUsageOfFailedAttempt proves that the digest receives the
// tokens and cost a failed call already spent at the provider.
func TestLLMAdapterKeepsUsageOfFailedAttempt(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{
			"choices": [{"finish_reason": "stop", "message": {"content": ""}}],
			"usage": {"prompt_tokens": 6, "completion_tokens": 4, "total_tokens": 10},
			"opencode": {"list_cost": 0.02}
		}`))
	}))
	defer server.Close()

	adapter := llmAdapter{client: llm.New(llm.Options{
		BaseURL: server.URL, Model: "test-model", APIKey: "test-key", Timeout: 5 * time.Second,
	})}
	completion, err := adapter.Complete(context.Background(), "prompt")
	if err == nil {
		t.Fatal("expected the empty answer to fail after the retry")
	}
	if completion.Tokens != 20 || completion.Cost != 0.04 {
		t.Fatalf("usage=%d tokens, %v cost, want both attempts counted", completion.Tokens, completion.Cost)
	}
}
