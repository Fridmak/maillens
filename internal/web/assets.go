// Package web renders the self-contained HTML pages of MailLens.
//
// Every page embeds its stylesheet and script, so it works both from the local
// HTTP server and as a file opened directly from output/. All dynamic values
// are escaped with html/template; only the embedded assets and the icon
// constants are marked as trusted markup.
package web

import (
	_ "embed"
	"encoding/base64"
	"html/template"
)

//go:embed assets/digest.css
var digestCSS string

//go:embed assets/shell.js
var shellJS string

//go:embed assets/usage.js
var usageJS string

//go:embed assets/digest.js
var digestJS string

//go:embed assets/run.js
var runJS string

//go:embed assets/manifest.webmanifest
var manifestJSON []byte

//go:embed assets/sw.js
var serviceWorkerJS []byte

//go:embed assets/icon-192.png
var icon192PNG []byte

//go:embed assets/icon-512.png
var icon512PNG []byte

//go:embed assets/icon-1024.png
var icon1024PNG []byte

//go:embed assets/icon-maskable-512.png
var iconMaskablePNG []byte

// The WOFF2 files live in assets/fonts and are served from /assets/fonts/.
// The stylesheet refers to that absolute path, so a page opened from output/
// as a file falls back to the system sans stack instead of breaking.

// CSS returns the embedded stylesheet.
//
// The server uses it to answer /assets/digest.css; RenderDigest inlines the
// same text into the page.
func CSS() string { return digestCSS }

// JS returns the embedded digest script.
//
// The script expects the /api/digest, /api/mark and /api/refresh routes of the
// local server. RenderDigest inlines the same text into the page.
func JS() string { return digestJS }

// Manifest returns the PWA manifest served at /manifest.webmanifest.
func Manifest() []byte { return cloneBytes(manifestJSON) }

// ServiceWorker returns the script served at /sw.js.
func ServiceWorker() []byte { return cloneBytes(serviceWorkerJS) }

// Icon192 returns the 192x192 PNG icon.
func Icon192() []byte { return cloneBytes(icon192PNG) }

// Icon512 returns the 512x512 PNG icon.
func Icon512() []byte { return cloneBytes(icon512PNG) }

// Icon1024 returns the 1024x1024 PNG icon used by high-density launchers.
func Icon1024() []byte { return cloneBytes(icon1024PNG) }

// IconMaskable returns the 512x512 maskable PNG icon.
func IconMaskable() []byte { return cloneBytes(iconMaskablePNG) }

// cloneBytes returns a copy so a caller cannot mutate the embedded asset.
func cloneBytes(value []byte) []byte {
	out := make([]byte, len(value))
	copy(out, value)
	return out
}

// faviconSVG is the ink-and-paper digest mark, matching the sidebar glyph.
const faviconSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">` +
	`<rect width="64" height="64" rx="14" fill="#12150f"/>` +
	`<rect x="17" y="13" width="30" height="38" rx="4" fill="#f7f4eb"/>` +
	`<path d="M23 22h18M23 30h18M23 38h12" stroke="#181c15" stroke-width="3" stroke-linecap="round"/>` +
	`<path d="M23 46h10" stroke="#c6a15b" stroke-width="3" stroke-linecap="round"/>` +
	`</svg>`

// faviconDataURI is the favicon as a data URI for the link element.
//
// Base64 avoids escaping a raw SVG inside an attribute value.
var faviconDataURI = template.URL("data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(faviconSVG))) // #nosec G203 -- trusted embedded SVG data URI

// The icon set is inline SVG: no icon font, no network request. Every glyph
// uses currentColor and a 1.6 stroke so the CSS color and size win.
const (
	iconBrand = `<svg width="22" height="22" viewBox="0 0 22 22" fill="none" stroke="currentColor" stroke-width="1.35" aria-hidden="true">` +
		`<rect x="5" y="3.5" width="12" height="15" rx="1.5"/>` +
		`<path d="M8 8h6M8 11h6M8 14h3.5" stroke-linecap="round"/></svg>`

	iconDigest = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" aria-hidden="true">` +
		`<path d="M4 5.5h16M4 12h16M4 18.5h10"/></svg>`

	iconCheckCircle = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" aria-hidden="true">` +
		`<circle cx="12" cy="12" r="8.5"/><path d="M8.4 12.2l2.4 2.4 4.6-4.9"/></svg>`

	iconSettings = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" aria-hidden="true">` +
		`<path d="M4 7h7M15 7h5M4 12h3M11 12h9M4 17h9M17 17h3"/>` +
		`<circle cx="13" cy="7" r="2"/><circle cx="8" cy="12" r="2"/><circle cx="15" cy="17" r="2"/></svg>`

	iconGmail = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true">` +
		`<rect x="3" y="5.5" width="18" height="13" rx="1.5"/><path d="M3.6 6.6l8.4 6 8.4-6"/></svg>`

	iconCheck = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">` +
		`<path d="m5 12.6 4.4 4.4L19 7.4"/></svg>`

	iconChevron = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" aria-hidden="true">` +
		`<path d="M9 6l6 6-6 6"/></svg>`

	iconChevronDown = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" aria-hidden="true">` +
		`<path d="M6 9l6 6 6-6"/></svg>`

	iconPlus = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true">` +
		`<path d="M12 5v14M5 12h14"/></svg>`

	iconSun = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" aria-hidden="true">` +
		`<circle cx="12" cy="12" r="4"/>` +
		`<path d="M12 2.5v2M12 19.5v2M4.2 4.2l1.4 1.4M18.4 18.4l1.4 1.4M2.5 12h2M19.5 12h2M4.2 19.8l1.4-1.4M18.4 5.6l1.4-1.4"/></svg>`

	iconMoon = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" aria-hidden="true">` +
		`<path d="M20 14.5A8.2 8.2 0 0 1 9.5 4a8.5 8.5 0 1 0 10.5 10.5z"/></svg>`

	iconSearch = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" aria-hidden="true">` +
		`<circle cx="10.5" cy="10.5" r="6.5"/><path d="M15.5 15.5L21 21"/></svg>`

	iconGrid = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true">` +
		`<rect x="3.5" y="3.5" width="7.5" height="7.5" rx="1"/><rect x="13" y="3.5" width="7.5" height="7.5" rx="1"/>` +
		`<rect x="3.5" y="13" width="7.5" height="7.5" rx="1"/><rect x="13" y="13" width="7.5" height="7.5" rx="1"/></svg>`

	iconList = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" aria-hidden="true">` +
		`<path d="M4 6h16M4 12h16M4 18h16"/></svg>`

	iconRefresh = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" aria-hidden="true">` +
		`<path d="M20 11a8 8 0 1 0-2.3 6.1M20 4v7h-7"/></svg>`

	iconAlert = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true">` +
		`<path d="M12 3.5l8.5 15H3.5L12 3.5z"/><path d="M12 9.5v4M12 16.4v.2"/></svg>`

	iconLock = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true">` +
		`<rect x="4" y="10" width="16" height="11" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3"/></svg>`

	iconError = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" aria-hidden="true">` +
		`<circle cx="12" cy="12" r="8.5"/><path d="M9 9l6 6M15 9l-6 6"/></svg>`

	iconMinus = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" aria-hidden="true">` +
		`<circle cx="12" cy="12" r="8.5"/><path d="M8 12h8"/></svg>`

	iconInfo = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true">` +
		`<circle cx="12" cy="12" r="8.5"/><path d="M12 8.2v.2M12 11v5"/></svg>`

	iconClose = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" aria-hidden="true">` +
		`<path d="M6 6l12 12M18 6L6 18"/></svg>`

	iconCopy = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">` +
		`<rect x="9" y="9" width="10" height="10" rx="2"/><path d="M7 15H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h7a2 2 0 0 1 2 2v1"/></svg>`
)

// icon returns trusted inline SVG markup by name.
func icon(name string) template.HTML {
	switch name {
	case "brand":
		return template.HTML(iconBrand)
	case "digest":
		return template.HTML(iconDigest)
	case "check-circle":
		return template.HTML(iconCheckCircle)
	case "settings":
		return template.HTML(iconSettings)
	case "gmail", "mail":
		return template.HTML(iconGmail)
	case "check":
		return template.HTML(iconCheck)
	case "chevron", "chevron-right":
		return template.HTML(iconChevron)
	case "chevron-down":
		return template.HTML(iconChevronDown)
	case "plus":
		return template.HTML(iconPlus)
	case "sun":
		return template.HTML(iconSun)
	case "moon":
		return template.HTML(iconMoon)
	case "search":
		return template.HTML(iconSearch)
	case "grid":
		return template.HTML(iconGrid)
	case "list":
		return template.HTML(iconList)
	case "refresh":
		return template.HTML(iconRefresh)
	case "alert":
		return template.HTML(iconAlert)
	case "lock":
		return template.HTML(iconLock)
	case "error":
		return template.HTML(iconError)
	case "minus":
		return template.HTML(iconMinus)
	case "info":
		return template.HTML(iconInfo)
	case "close":
		return template.HTML(iconClose)
	case "copy":
		return template.HTML(iconCopy)
	default:
		return ""
	}
}

// FaviconSVG returns the SVG favicon served by the /favicon.svg route.
//
// The returned slice is a copy, so a caller may modify it.
func FaviconSVG() []byte {
	out := make([]byte, len(faviconSVG))
	copy(out, faviconSVG)
	return out
}
