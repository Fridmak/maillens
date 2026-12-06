// Package update checks the latest published MailLens release.
package update

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// latestReleaseURL is the GitHub endpoint checked for a newer build.
const latestReleaseURL = "https://api.github.com/repos/Fridmak/maillens/releases/latest"

// Result describes the latest release compared with the running build.
type Result struct {
	// Current is the running version, as reported by the build.
	Current string `json:"current"`
	// Latest is the tag of the latest published release.
	Latest string `json:"latest"`
	// URL opens the release page with the download links.
	URL string `json:"url"`
	// Update is true when Latest is newer than a numeric Current.
	Update bool `json:"update"`
}

// Check queries GitHub for the latest MailLens release.
//
// The caller supplies the client so timeouts stay in the application layer.
// A malformed response, a non-2xx status or a release without a tag and page
// URL is an error.
func Check(ctx context.Context, client *http.Client, current string) (Result, error) {
	return CheckAt(ctx, client, latestReleaseURL, current)
}

// CheckAt is Check against a custom endpoint, used by tests.
func CheckAt(ctx context.Context, client *http.Client, endpoint, current string) (Result, error) {
	if client == nil {
		client = http.DefaultClient
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Result{}, fmt.Errorf("update: request: %w", err)
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "MailLens/"+strings.TrimSpace(current))
	response, err := client.Do(request)
	if err != nil {
		return Result{}, fmt.Errorf("update: request: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Result{}, fmt.Errorf("update: github status %d", response.StatusCode)
	}
	var payload struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return Result{}, fmt.Errorf("update: decode: %w", err)
	}
	latest := strings.TrimSpace(payload.TagName)
	page := strings.TrimSpace(payload.HTMLURL)
	if latest == "" || page == "" {
		return Result{}, fmt.Errorf("update: release has no tag or page")
	}
	parsed, err := url.Parse(page)
	if err != nil || parsed.Scheme != "https" || parsed.Host != "github.com" {
		return Result{}, fmt.Errorf("update: unexpected release URL %q", page)
	}
	return Result{
		Current: strings.TrimSpace(current),
		Latest:  latest,
		URL:     page,
		Update:  newer(latest, current),
	}, nil
}

// newer reports whether latest is a strictly newer numeric version.
//
// A development build has no numeric version; it never claims an update, so
// the page can still show the latest release without pretending to compare.
func newer(latest, current string) bool {
	left, ok := versionParts(latest)
	if !ok {
		return false
	}
	right, ok := versionParts(current)
	if !ok {
		return false
	}
	size := len(left)
	if len(right) > size {
		size = len(right)
	}
	for i := 0; i < size; i++ {
		var a, b int
		if i < len(left) {
			a = left[i]
		}
		if i < len(right) {
			b = right[i]
		}
		if a != b {
			return a > b
		}
	}
	return false
}

// versionParts parses v1.2.3 into [1, 2, 3].
func versionParts(value string) ([]int, bool) {
	value = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(value, "v"), "V"))
	if value == "" || value == "dev" {
		return nil, false
	}
	parts := strings.Split(value, ".")
	result := make([]int, 0, len(parts))
	for _, part := range parts {
		digits := part
		for index, runeValue := range part {
			if runeValue < '0' || runeValue > '9' {
				digits = part[:index]
				break
			}
		}
		if digits == "" {
			return nil, false
		}
		number, err := strconv.Atoi(digits)
		if err != nil || number < 0 {
			return nil, false
		}
		result = append(result, number)
	}
	return result, true
}
