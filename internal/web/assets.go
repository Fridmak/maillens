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

//go:embed assets/icon-maskable-512.png
var iconMaskablePNG []byte

// CSS returns the embedded digest stylesheet.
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

// IconMaskable returns the 512x512 maskable PNG icon.
func IconMaskable() []byte { return cloneBytes(iconMaskablePNG) }

// cloneBytes returns a copy so a caller cannot mutate the embedded asset.
func cloneBytes(value []byte) []byte {
	out := make([]byte, len(value))
	copy(out, value)
	return out
}

// faviconSVG is the blue envelope with a red unread dot, matching the Python
// version of MailLens.
const faviconSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">` +
	`<rect width="64" height="64" rx="14" fill="#2563eb"/>` +
	`<rect x="12" y="18" width="40" height="28" rx="5" fill="#ffffff"/>` +
	`<path d="M14 21l18 13 18-13" fill="none" stroke="#2563eb" stroke-width="4" stroke-linecap="round" stroke-linejoin="round"/>` +
	`<circle cx="52" cy="14" r="10" fill="#dc2626"/>` +
	`</svg>`

// faviconDataURI is the favicon as a data URI for the link element.
//
// Base64 avoids escaping a raw SVG inside an attribute value.
var faviconDataURI = template.URL("data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(faviconSVG))) // #nosec G203 -- trusted embedded SVG data URI

// iconGmail is the envelope glyph used by "Открыть в Gmail".
const iconGmail = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" ` +
	`stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="3" y="5.5" width="18" height="13" rx="3"></rect>` +
	`<path d="m4.5 8 7.5 5 7.5-5"></path></svg>`

// iconCheck is the checkmark glyph used by "Прочитано".
const iconCheck = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" ` +
	`stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m5 12.6 4.4 4.4L19 7.4"></path></svg>`

// iconChevron is the disclosure glyph shared by cards and history rows.
const iconChevron = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" ` +
	`stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m6 9.5 6 6 6-6"></path></svg>`

// icon returns trusted inline SVG markup by name.
func icon(name string) template.HTML {
	switch name {
	case "gmail":
		return template.HTML(iconGmail)
	case "check":
		return template.HTML(iconCheck)
	case "chevron":
		return template.HTML(iconChevron)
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
