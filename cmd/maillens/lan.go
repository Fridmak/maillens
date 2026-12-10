package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	neturl "net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	// lanTokenFile stores the LAN session token next to config.json.
	lanTokenFile = "lan-token.txt" // #nosec G101 -- a file name, not a credential
	// lanURLFile stores the ready-to-open phone link, including the token.
	lanURLFile = "lan-url.txt"
)

// loadLANToken returns the LAN token from the config directory, creating a
// random one on the first run.
//
// The token is 32 random bytes encoded as 64 hex characters. An existing file
// with any other shape is rejected instead of silently replaced: a short or
// truncated token would weaken the only authentication on the LAN, and a silent
// rotation would invalidate every phone that already has the link.
func loadLANToken(configPath string) (string, error) {
	path := filepath.Join(filepath.Dir(configPath), lanTokenFile)
	data, err := os.ReadFile(path)
	if err == nil {
		token := strings.TrimSpace(string(data))
		if !validLANToken(token) {
			return "", fmt.Errorf("lan token %s must contain 64 hex characters", path)
		}
		return token, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("read lan token: %w", err)
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate lan token: %w", err)
	}
	token := hex.EncodeToString(raw)
	if err := os.WriteFile(path, []byte(token+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("write lan token: %w", err)
	}
	return token, nil
}

// validLANToken reports whether token has the expected random shape.
func validLANToken(token string) bool {
	if len(token) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(token)
	return err == nil && len(decoded) == 32
}

// lanLink builds the one-time phone link that sets the session cookie.
func lanLink(addr string, port int, token string) string {
	return "http://" + net.JoinHostPort(addr, strconv.Itoa(port)) + "/?token=" + neturl.QueryEscape(token)
}

// writeLANURL saves the phone link next to the token and returns its path.
func writeLANURL(configPath, link string) (string, error) {
	path := filepath.Join(filepath.Dir(configPath), lanURLFile)
	if err := os.WriteFile(path, []byte(link+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("write lan url: %w", err)
	}
	return path, nil
}
