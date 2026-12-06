//go:build !windows

package autostart

// Current reports that autostart is not used on this platform.
func Current() Status {
	return Status{Installed: true, Detail: "не используется на этой платформе"}
}
