package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// accountFromLink returns the mailbox encoded in a digest link.
//
// Current links use /open/<id>; the query form stays supported for links
// produced before the route was introduced.
func accountFromLink(target string) string {
	parsed, err := url.Parse(target)
	if err != nil {
		return ""
	}
	if id := strings.TrimSpace(parsed.Query().Get("account")); id != "" {
		return id
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(parts) == 2 && parts[0] == "open" {
		return strings.TrimSpace(parts[1])
	}
	return ""
}

// linkWithAccount points a digest link at one mailbox on the given origin.
func linkWithAccount(base, target string) string {
	account := accountFromLink(target)
	if account == "" {
		return base
	}
	return strings.TrimRight(base, "/") + "/open/" + url.PathEscape(account)
}

// activateAccount applies the mailbox from a notification link to the running
// server before the existing window is focused.
//
// The server changes the active mailbox; the page notices the difference on
// its next focus event or poll and reloads the digest. A launcher cannot
// navigate a browser app window directly. A foreign, missing or unavailable
// target is ignored, so the click still focuses the window.
func activateAccount(target string) {
	if !isLoopbackURL(target) {
		return
	}
	id := accountFromLink(target)
	if id == "" {
		return
	}
	payload, err := json.Marshal(map[string]string{"id": id})
	if err != nil {
		return
	}
	parsed, err := url.Parse(target)
	if err != nil || parsed.Host == "" {
		return
	}
	endpoint := (&url.URL{
		Scheme: parsed.Scheme,
		Host:   parsed.Host,
		Path:   "/api/account/select",
	}).String()
	client := &http.Client{Timeout: 2 * time.Second}
	response, err := client.Post(endpoint, "application/json", bytes.NewReader(payload))
	if err != nil {
		return
	}
	_ = response.Body.Close()
}
