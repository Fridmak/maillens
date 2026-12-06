// Package autostart reports how MailLens is started at logon.
package autostart

// TaskName is the per-user scheduled task that starts MailLens after logon and
// after the workstation is unlocked.
const TaskName = "MailLens"

// Status describes the mechanism that starts MailLens automatically.
type Status struct {
	// Installed reports whether MailLens starts at logon.
	Installed bool
	// Detail names the mechanism or what is missing.
	Detail string
}
