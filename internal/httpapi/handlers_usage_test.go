package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestUsageEndpointReturnsAggregateCounts(t *testing.T) {
	server, fixture := newServer(t)
	fixture.usage = UsageStatus{
		Today:          UsageToday{Date: "2026-12-07", Tokens: 2140, Runs: 2, Emails: 6},
		Limits:         UsageLimits{Tokens: 95000, TokenPercent: 2.3},
		Providers:      []UsageProvider{{ID: "free", Name: "Бесплатный", Model: "openai-fast", Tokens: 2140, Runs: 2}},
		NextRunSeconds: 720,
	}

	response := do(t, server, http.MethodGet, "/api/usage", "", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var payload UsageStatus
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Today.Tokens != 2140 || payload.Today.Runs != 2 {
		t.Fatalf("today = %+v", payload.Today)
	}
	if payload.Limits.TokenPercent != 2.3 || payload.NextRunSeconds != 720 {
		t.Fatalf("limits/next = %+v/%d", payload.Limits, payload.NextRunSeconds)
	}
	if len(payload.Providers) != 1 || payload.Providers[0].ID != "free" {
		t.Fatalf("providers = %+v", payload.Providers)
	}
}

func TestUsageEndpointWithoutCallbackReturnsEmptyStatus(t *testing.T) {
	server, _ := newServer(t)
	server.deps.Usage = nil

	response := do(t, server, http.MethodGet, "/api/usage", "", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
	var payload UsageStatus
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Today.Tokens != 0 || payload.Providers != nil {
		t.Fatalf("payload = %+v", payload)
	}
}
