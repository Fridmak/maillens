//go:build windows

package autostart

import (
	"os"
	"os/exec"
	"path/filepath"
)

// Current checks the scheduled task first and the Startup shortcut second.
//
// The installer removes the shortcut when the task is registered, so an
// installed copy normally has only the task. The shortcut remains supported
// for installations where Windows refused to create the task.
func Current() Status {
	if err := exec.Command("schtasks.exe", "/Query", "/TN", TaskName).Run(); err == nil { // #nosec G204 -- fixed binary and constant task name
		return Status{Installed: true, Detail: "задача Планировщика " + TaskName}
	}
	shortcut := filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs", "Startup", "MailLens.lnk")
	if _, err := os.Stat(shortcut); err == nil { // #nosec G703 -- fixed Startup path
		return Status{Installed: true, Detail: "ярлык в автозагрузке"}
	}
	return Status{Installed: false, Detail: "нет задачи Планировщика и ярлыка в автозагрузке"}
}
