// Package autostart reports how MailLens is started at logon.
package autostart

// TaskName is the per-user scheduled task that starts MailLens after logon
// and opens its window.
const TaskName = "MailLens"

// TaskNameUnlock is the per-user scheduled task that ensures the background
// server runs after the workstation is unlocked, without opening a window.
const TaskNameUnlock = TaskName + "Unlock"

// Status describes the mechanism that starts MailLens automatically.
type Status struct {
	// Installed reports whether MailLens starts at logon.
	Installed bool
	// Detail names the mechanism or what is missing.
	Detail string
}
