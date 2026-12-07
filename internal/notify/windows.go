package notify

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/Fridmak/maillens/internal/psrun"
)

// toastAppID is the AppUserModelID of Windows PowerShell.
//
// An unpackaged program cannot register its own toast identity without an
// installer, so MailLens borrows the PowerShell identity. The toast appears
// under Windows PowerShell in the notification center; this limitation is
// deliberate and documented in the README.
const toastAppID = `{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe`

// notifyTimeout bounds one PowerShell toast invocation.
//
// The Notifier interface has no context, so Notify applies its own deadline:
// a stuck Windows API call must not block a digest run forever.
const notifyTimeout = 15 * time.Second

// errNilWindows is returned when Notify is called on a nil receiver.
var errNilWindows = errors.New("notify: nil Windows notifier")

// Windows shows toast notifications through PowerShell.
//
// The zero value is usable: an empty PowerShell name falls back to
// "powershell.exe" and a nil Runner starts the real process. Tests set Runner
// to inspect the generated script without touching Windows APIs.
type Windows struct {
	// PowerShell is the executable that runs the toast script.
	PowerShell string
	// Runner executes one PowerShell script; nil means the built-in runner.
	Runner func(ctx context.Context, script string) error
}

// NewWindows returns a Windows notifier that runs powershell.exe.
func NewWindows() *Windows {
	notifier := &Windows{PowerShell: "powershell.exe"}
	notifier.Runner = notifier.runPowerShell
	return notifier
}

// Notify shows a toast with a title, a message and an optional "Открыть"
// button.
//
// Only http and https URLs become the activation target; anything else is
// dropped together with the button, so a malicious mail link cannot make the
// toast launch an arbitrary handler. The arguments are XML-escaped and never
// interpreted as PowerShell code.
func (w *Windows) Notify(title, message, url string) error {
	if w == nil {
		return errNilWindows
	}
	runner := w.Runner
	if runner == nil {
		runner = w.runPowerShell
	}
	ctx, cancel := context.WithTimeout(context.Background(), notifyTimeout)
	defer cancel()
	if err := runner(ctx, toastScript(title, message, url)); err != nil {
		return fmt.Errorf("notify: show toast: %w", err)
	}
	return nil
}

// runPowerShell executes script with the configured PowerShell executable.
func (w *Windows) runPowerShell(ctx context.Context, script string) error {
	return psrun.Run(ctx, w.PowerShell, script)
}

// toastScript builds the PowerShell program that shows one toast.
//
// The XML carries the title, the message and the protocol activation URL.
// Escape order matters: the XML entities are produced first and the resulting
// text contains no apostrophes, so embedding it in a single-quoted PowerShell
// string is safe.
func toastScript(title, message, url string) string {
	title = singleLine(title)
	if title == "" {
		title = "MailLens"
	}
	message = singleLine(message)
	link := toastLink(url)

	var xml strings.Builder
	xml.WriteString("<toast")
	if link != "" {
		xml.WriteString(` activationType="protocol" launch="`)
		xml.WriteString(xmlEscape(link))
		xml.WriteString(`"`)
	}
	xml.WriteString(`><visual><binding template="ToastGeneric">`)
	xml.WriteString("<text>")
	xml.WriteString(xmlEscape(title))
	xml.WriteString("</text>")
	if message != "" {
		xml.WriteString("<text>")
		xml.WriteString(xmlEscape(message))
		xml.WriteString("</text>")
	}
	xml.WriteString("</binding></visual>")
	if link != "" {
		xml.WriteString(`<actions><action content="Открыть" activationType="protocol" arguments="`)
		xml.WriteString(xmlEscape(link))
		xml.WriteString(`"/></actions>`)
	}
	xml.WriteString("<audio silent=\"true\"/></toast>")

	var script strings.Builder
	script.WriteString("$ErrorActionPreference = 'Stop'\n")
	script.WriteString("[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null\n")
	script.WriteString("[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] | Out-Null\n")
	script.WriteString("$xml = New-Object Windows.Data.Xml.Dom.XmlDocument\n")
	script.WriteString("$xml.LoadXml(")
	script.WriteString(psQuote(xml.String()))
	script.WriteString(")\n")
	script.WriteString("$toast = New-Object Windows.UI.Notifications.ToastNotification $xml\n")
	// A fixed tag and group make Windows replace the previous MailLens toast
	// instead of piling every batch into the notification center.
	script.WriteString("$toast.Tag = 'mail'\n")
	script.WriteString("$toast.Group = 'maillens'\n")
	script.WriteString("[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier(")
	script.WriteString(psQuote(toastAppID))
	script.WriteString(").Show($toast)\n")
	return script.String()
}

// xmlEscape replaces the five XML metacharacters with entities.
func xmlEscape(value string) string {
	var out strings.Builder
	out.Grow(len(value))
	for _, r := range value {
		switch r {
		case '&':
			out.WriteString("&amp;")
		case '<':
			out.WriteString("&lt;")
		case '>':
			out.WriteString("&gt;")
		case '"':
			out.WriteString("&quot;")
		case '\'':
			out.WriteString("&apos;")
		default:
			out.WriteRune(r)
		}
	}
	return out.String()
}

// psQuote wraps value in single quotes and doubles embedded apostrophes.
//
// xmlEscape already turns apostrophes into &apos;, so the doubling is a second
// safety net rather than the primary protection.
func psQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

// singleLine collapses line breaks and tabs into spaces and drops other
// control characters.
//
// XML 1.0 forbids most control characters, and toast text is rendered on one
// or two lines by Windows. Keeping the payload on one line also keeps the
// PowerShell string literal simple.
func singleLine(value string) string {
	var out strings.Builder
	out.Grow(len(value))
	for _, r := range value {
		switch {
		case r == '\r' || r == '\n' || r == '\t':
			out.WriteRune(' ')
		case r < 0x20:
			// Drop control characters that XML cannot represent.
		default:
			out.WriteRune(r)
		}
	}
	return strings.TrimSpace(out.String())
}

// toastLink turns a loopback digest URL into the maillens:// handler, so a
// toast click focuses the running app window instead of opening a browser.
// External http(s) links stay untouched.
func toastLink(raw string) string {
	text := strings.TrimSpace(raw)
	if !validToastURL(text) {
		return ""
	}
	parsed, err := url.Parse(text)
	if err != nil {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	if parsed.Scheme == "http" && (host == "127.0.0.1" || host == "localhost" || host == "::1") {
		return "maillens://open?url=" + url.QueryEscape(text)
	}
	return text
}

// validToastURL reports whether url can be a protocol activation target.
//
// Only absolute http and https URLs are accepted. Relative paths, file URLs
// and custom schemes return false.
func validToastURL(raw string) bool {
	text := strings.TrimSpace(raw)
	if text == "" {
		return false
	}
	parsed, err := url.Parse(text)
	if err != nil {
		return false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return false
	}
	return parsed.Host != ""
}
