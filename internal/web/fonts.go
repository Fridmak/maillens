package web

import (
	"embed"
	"strings"
)

// fontFS holds the local text faces used by the Reading Room design.
//
// The files are served by the local HTTP server; the standalone digest opened
// from output/ falls back to Georgia and Segoe UI because a file:// page cannot
// fetch /assets. Keeping the fonts as separate files avoids adding hundreds of
// kilobytes of base64 to every generated page.
//
//go:embed assets/fonts/*.woff2
var fontFS embed.FS

// fontNames is the allow-list of embedded faces.
//
// A map instead of a filesystem lookup keeps the handler from accepting
// traversal attempts such as ../../config.json.
var fontNames = map[string]bool{
	"manrope-cyr-ext.woff2": true,
	"manrope-cyr.woff2":     true,
	"manrope-lat.woff2":     true,
	"serif4-cyr-ext.woff2":  true,
	"serif4-cyr.woff2":      true,
	"serif4-lat.woff2":      true,
}

// Font returns one embedded WOFF2 face by its bare file name.
//
// The second result is false for an unknown name. The returned slice is owned
// by the caller; the embed filesystem returns a copy.
func Font(name string) ([]byte, bool) {
	name = strings.TrimSpace(name)
	if !fontNames[name] {
		return nil, false
	}
	payload, err := fontFS.ReadFile("assets/fonts/" + name)
	if err != nil {
		return nil, false
	}
	return payload, true
}
