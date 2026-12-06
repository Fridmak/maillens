package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCheckAtComparesVersions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Accept"); got != "application/vnd.github+json" {
			t.Errorf("accept = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v1.2.2","html_url":"https://github.com/Fridmak/maillens/releases/tag/v1.2.2"}`))
	}))
	defer server.Close()

	result, err := CheckAt(context.Background(), server.Client(), server.URL, "v1.2.1")
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if !result.Update || result.Latest != "v1.2.2" || result.Current != "v1.2.1" {
		t.Fatalf("result = %+v", result)
	}
}

func TestCheckAtReportsCurrentAndDevBuilds(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"v1.2.2","html_url":"https://github.com/Fridmak/maillens/releases/tag/v1.2.2"}`))
	}))
	defer server.Close()

	for _, current := range []string{"v1.2.2", "dev", ""} {
		result, err := CheckAt(context.Background(), server.Client(), server.URL, current)
		if err != nil {
			t.Fatalf("current %q: %v", current, err)
		}
		if result.Update {
			t.Fatalf("current %q reported an update", current)
		}
	}
}

func TestCheckAtRejectsBadResponses(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
	}{
		{"status", http.StatusBadGateway, `{}`},
		{"body", http.StatusOK, `{`},
		{"empty", http.StatusOK, `{}`},
		{"foreign url", http.StatusOK, `{"tag_name":"v1.2.2","html_url":"https://example.com/release"}`},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			if _, err := CheckAt(context.Background(), server.Client(), server.URL, "v1.2.1"); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestVersionParts(t *testing.T) {
	cases := map[string]bool{
		"v1.2.3":  true,
		"1.2.3":   true,
		"1.2.3-1": true,
		"dev":     false,
		"":        false,
		"v":       false,
		"1..2":    false,
	}
	for value, ok := range cases {
		if _, got := versionParts(value); got != ok {
			t.Fatalf("versionParts(%q) ok = %v, want %v", value, got, ok)
		}
	}
}
