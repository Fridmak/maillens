package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAccountFromLink(t *testing.T) {
	cases := map[string]string{
		"http://127.0.0.1:47821/open/acc-test":       "acc-test",
		"http://127.0.0.1:47821/?account=acc-legacy": "acc-legacy",
		"http://127.0.0.1:47821/":                    "",
		"http://127.0.0.1:47821/open/":               "",
	}
	for target, want := range cases {
		if got := accountFromLink(target); got != want {
			t.Fatalf("accountFromLink(%q) = %q, want %q", target, got, want)
		}
	}
}

func TestLinkWithAccount(t *testing.T) {
	if got := linkWithAccount("http://127.0.0.1:47821/", "http://127.0.0.1:47821/open/acc-test"); got != "http://127.0.0.1:47821/open/acc-test" {
		t.Fatalf("account link = %q", got)
	}
	if got := linkWithAccount("http://127.0.0.1:47821/", ""); got != "http://127.0.0.1:47821/" {
		t.Fatalf("plain link = %q", got)
	}
}

func TestHealthURLDropsDigestQuery(t *testing.T) {
	if got := healthURL("http://127.0.0.1:47821/open/acc-test"); got != "http://127.0.0.1:47821/health" {
		t.Fatalf("health url = %q", got)
	}
}

func TestServerRunningAcceptsAccountLink(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			t.Errorf("path = %q, want /health", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"app":"MailLens"}`))
	}))
	defer server.Close()
	if !serverRunning(server.URL + "/open/acc-test") {
		t.Fatal("account link is not recognized as a running server")
	}
}

func TestActivateAccountPostsSelection(t *testing.T) {
	ids := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %q", r.Method)
		}
		if r.URL.Path != "/api/account/select" {
			t.Errorf("path = %q", r.URL.Path)
		}
		var payload struct {
			ID string `json:"id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode: %v", err)
		}
		ids <- payload.ID
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	activateAccount(server.URL + "/open/acc-test")
	select {
	case id := <-ids:
		if id != "acc-test" {
			t.Fatalf("selected = %q", id)
		}
	case <-time.After(time.Second):
		t.Fatal("launcher did not select the mailbox")
	}
}

func TestActivateAccountIgnoresPlainDigest(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
	}))
	defer server.Close()

	activateAccount(server.URL + "/")
	if calls != 0 {
		t.Fatalf("calls = %d, want none without an account", calls)
	}
}

func TestIsLoopbackURL(t *testing.T) {
	cases := map[string]bool{
		"http://127.0.0.1:47821/":       true,
		"http://localhost:47821/":       true,
		"http://[::1]:47821/":           true,
		"http://127.0.0.1.evil.com/":    false,
		"http://127.0.0.1@evil.com/":    false,
		"https://evil.com/?u=127.0.0.1": false,
		"ftp://127.0.0.1/":              false,
		"//127.0.0.1/":                  false,
		"javascript:alert(1)":           false,
		"":                              false,
	}
	for target, want := range cases {
		if got := isLoopbackURL(target); got != want {
			t.Fatalf("isLoopbackURL(%q) = %v, want %v", target, got, want)
		}
	}
}

func TestFocusTargetAcceptsOnlyLoopback(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "loopback url",
			args: []string{"maillens://open?url=http%3A%2F%2F127.0.0.1%3A47821%2F"},
			want: "http://127.0.0.1:47821/",
		},
		{
			name: "external url is ignored",
			args: []string{"maillens://open?url=https%3A%2F%2Fexample.com%2F"},
			want: "",
		},
		{
			name: "plain argument is ignored",
			args: []string{"https://example.com/"},
			want: "",
		},
		{
			name: "first loopback wins",
			args: []string{
				"maillens://open?url=http%3A%2F%2Flocalhost%3A47821%2F",
				"maillens://open?url=http%3A%2F%2F127.0.0.1%3A50000%2F",
			},
			want: "http://localhost:47821/",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := focusTarget(test.args); got != test.want {
				t.Fatalf("focusTarget = %q, want %q", got, test.want)
			}
		})
	}
}
