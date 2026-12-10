package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLoadLANTokenCreatesAndReuses checks that the first LAN start writes a
// random token and every later start keeps it, so phone cookies stay valid.
func TestLoadLANTokenCreatesAndReuses(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	token, err := loadLANToken(configPath)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !validLANToken(token) {
		t.Fatalf("token %q is not 32 random bytes", token)
	}
	again, err := loadLANToken(configPath)
	if err != nil {
		t.Fatalf("reuse: %v", err)
	}
	if again != token {
		t.Fatalf("token rotated: %q != %q", again, token)
	}
}

// TestLoadLANTokenRejectsBrokenFile ensures a truncated token fails fast
// instead of silently weakening LAN authentication.
func TestLoadLANTokenRejectsBrokenFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, lanTokenFile)
	if err := os.WriteFile(path, []byte("short\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadLANToken(filepath.Join(dir, "config.json")); err == nil {
		t.Fatal("short token accepted")
	}
}

// TestLANLink covers IPv4 and IPv6 authorities plus the token query.
func TestLANLink(t *testing.T) {
	if got := lanLink("192.168.0.47", 47821, "abc"); got != "http://192.168.0.47:47821/?token=abc" {
		t.Fatalf("IPv4 link = %q", got)
	}
	if got := lanLink("::1", 47821, "abc"); got != "http://[::1]:47821/?token=abc" {
		t.Fatalf("IPv6 link = %q", got)
	}
}

// TestWriteLANURL stores the exact link next to config.json.
func TestWriteLANURL(t *testing.T) {
	dir := t.TempDir()
	path, err := writeLANURL(filepath.Join(dir, "config.json"), "http://192.168.0.47:47821/?token=abc")
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if strings.TrimSpace(string(data)) != "http://192.168.0.47:47821/?token=abc" {
		t.Fatalf("content = %q", data)
	}
}
