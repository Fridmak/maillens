//go:build windows

package main

import (
	"context"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"

	"github.com/Fridmak/maillens/internal/autostart"
	"github.com/Fridmak/maillens/internal/psrun"
	"github.com/Fridmak/maillens/internal/winwindow"
)

//go:embed maillens.ico
var appIcon []byte

var (
	kernel32        = syscall.NewLazyDLL("kernel32.dll")
	procFreeConsole = kernel32.NewProc("FreeConsole")
)

// detachConsole releases the console window so the server keeps running
// without a visible terminal.
func detachConsole() {
	procFreeConsole.Call()
}

// focusMailLens raises an existing app window or opens one when none exists.
//
// A window is never opened merely because activation was refused: Windows can
// block SetForegroundWindow for a background process, and opening a second
// window in that case is the duplicate the user complained about. The window
// flashes in the taskbar instead.
func focusMailLens(args []string) {
	// The protocol handler is a console binary; detach immediately so its
	// console window does not steal focus from the app window.
	procFreeConsole.Call()
	target := "http://127.0.0.1:47821/"
	for _, arg := range args {
		parsed, err := url.Parse(arg)
		if err != nil || parsed.Scheme != "maillens" {
			continue
		}
		if raw := parsed.Query().Get("url"); isLoopbackURL(raw) {
			target = raw
		}
	}
	activateAccount(target)
	if focusExistingWindow() {
		return
	}
	openBrowser(target)
}

// legacyTitleSuffix matches windows opened by versions before the marker was
// unified. A browser tab always appends its own suffix, so an exact legacy
// suffix still identifies our app window.
const legacyTitleSuffix = " - MailLens"

// focusExistingWindow restores and raises the MailLens app window.
//
// It reports true when a window was found, even if Windows refused to put it
// in front: the caller must not open another window in that case.
func focusExistingWindow() bool {
	windows, err := winwindow.Enumerate()
	if err != nil {
		return false
	}
	target, ok := pickWindow(windows, winwindow.DefaultPolicy())
	if !ok {
		target, ok = pickWindow(windows, winwindow.Policy{TitleSuffix: legacyTitleSuffix})
	}
	if !ok {
		return false
	}
	switch winwindow.Activate(target) {
	case winwindow.Focused, winwindow.Refused:
		return true
	default:
		return false
	}
}

// pickWindow filters and ranks the candidates of one policy.
func pickWindow(windows []winwindow.Info, policy winwindow.Policy) (winwindow.Info, bool) {
	candidates := make([]winwindow.Info, 0, len(windows))
	for _, window := range windows {
		if policy.Match(window) {
			candidates = append(candidates, window)
		}
	}
	return winwindow.Rank(candidates)
}

// installScheduledTask registers the logon task (opens the window) and the
// unlock task (ensures the background server only, silently).
//
// Creating a task for the current user usually works without elevation; when
// Windows refuses it, the caller keeps the Startup shortcut and reports the
// problem instead of failing the whole installation.
func installScheduledTask(configPath string) error {
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable: %w", err)
	}
	absolute, err := filepath.Abs(configPath)
	if err != nil {
		return fmt.Errorf("resolve config path: %w", err)
	}
	configPath = absolute
	if strings.TrimSpace(configPath) == "" {
		return fmt.Errorf("config path is empty")
	}
	dir, err := os.MkdirTemp("", "maillens-task-*")
	if err != nil {
		return fmt.Errorf("create temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	for _, task := range []struct {
		name   string
		unlock bool
	}{
		{autostart.TaskName, false},
		{autostart.TaskNameUnlock, true},
	} {
		xml, err := scheduledTaskXML(executable, configPath, task.unlock)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, task.name+".xml")
		if err := os.WriteFile(path, encodeUTF16(xml), 0o600); err != nil {
			return fmt.Errorf("write task xml: %w", err)
		}
		if err := createTask(task.name, path); err != nil {
			return err
		}
	}
	return nil
}

// createTask registers one scheduled task from its XML definition file.
func createTask(name, path string) error {
	output, err := exec.Command("schtasks.exe", "/Create", "/TN", name, "/XML", path, "/F").CombinedOutput() // #nosec G204 -- fixed binary and constant task name
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

// removeScheduledTask deletes both scheduled tasks, ignoring missing ones.
func removeScheduledTask() error {
	for _, name := range []string{autostart.TaskName, autostart.TaskNameUnlock} {
		if err := deleteTask(name); err != nil {
			return err
		}
	}
	return nil
}

// deleteTask deletes one scheduled task, ignoring a missing one.
func deleteTask(name string) error {
	output, err := exec.Command("schtasks.exe", "/Delete", "/TN", name, "/F").CombinedOutput() // #nosec G204 -- fixed binary and constant task name
	if err != nil {
		text := strings.ToLower(string(output))
		if strings.Contains(text, "cannot find") || strings.Contains(text, "не удается найти") {
			return nil
		}
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

// scheduledTaskXML builds one task definition: the logon task opens the
// window, the unlock task only ensures the background server runs.
func scheduledTaskXML(executable, configPath string, unlock bool) (string, error) {
	user := os.Getenv("USERDOMAIN") + `\` + os.Getenv("USERNAME")
	if strings.TrimSpace(os.Getenv("USERNAME")) == "" {
		return "", fmt.Errorf("USERNAME is not set")
	}
	escape := func(value string) string {
		replacer := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
		return replacer.Replace(value)
	}
	trigger := `<LogonTrigger><Enabled>true</Enabled><UserId>%s</UserId></LogonTrigger>`
	arguments := `--open --background --config "%s"`
	if unlock {
		trigger = `<SessionStateChangeTrigger><Enabled>true</Enabled><StateChange>SessionUnlock</StateChange><UserId>%s</UserId></SessionStateChangeTrigger>`
		arguments = `--background --config "%s"`
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.4" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo><Description>MailLens background mail check</Description></RegistrationInfo>
  <Triggers>
    `+trigger+`
  </Triggers>
  <Principals><Principal id="Author"><UserId>%s</UserId><LogonType>InteractiveToken</LogonType><RunLevel>LeastPrivilege</RunLevel></Principal></Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <StartWhenAvailable>true</StartWhenAvailable>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
  </Settings>
  <Actions Context="Author"><Exec><Command>%s</Command><Arguments>`+arguments+`</Arguments></Exec></Actions>
</Task>
`, escape(user), escape(user), escape(executable), escape(configPath)), nil
}

// encodeUTF16 returns the XML as UTF-16LE with a byte order mark, which is what
// schtasks expects for the /XML form.
func encodeUTF16(text string) []byte {
	runes := utf16.Encode([]rune(text))
	out := make([]byte, 2+len(runes)*2)
	out[0] = 0xFF
	out[1] = 0xFE
	for i, value := range runes {
		binary.LittleEndian.PutUint16(out[2+i*2:], value)
	}
	return out
}

// The config path is recorded so a toast can start the server after a reboot
// instead of opening a dead page.
// startMenuShortcut registers MailLens in the Start menu.
//
// Flow Launcher and the Windows app list only show Start menu shortcuts, not
// arbitrary executables. The shortcut points at the ASCII launcher and copies
// the executable icon next to it, so neither the shortcut nor its icon depends
// on a Cyrillic project path.
func startMenuShortcut() error {
	launcher, iconPath, err := launcherPaths()
	if err != nil {
		return err
	}
	programs := filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs`)
	if strings.TrimSpace(os.Getenv("APPDATA")) == "" {
		return fmt.Errorf("APPDATA is not set")
	}
	if err := os.MkdirAll(programs, 0o750); err != nil { // #nosec G703 -- per-user Start menu directory from APPDATA
		return fmt.Errorf("create Start menu directory: %w", err)
	}
	shortcut := filepath.Join(programs, "MailLens.lnk")
	if err := os.MkdirAll(filepath.Dir(iconPath), 0o750); err != nil {
		return fmt.Errorf("create icon directory: %w", err)
	}
	if err := os.WriteFile(iconPath, appIcon, 0o644); err != nil {
		return fmt.Errorf("write icon: %w", err)
	}
	script := fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$shell = New-Object -ComObject WScript.Shell
$link = $shell.CreateShortcut(%s)
$link.TargetPath = "$env:SystemRoot\System32\cmd.exe"
$link.Arguments = '/c "%s"'
$link.WorkingDirectory = %s
$link.IconLocation = %s
$link.Description = 'MailLens'
$link.WindowStyle = 7
$link.Save()
`,
		psQuote(shortcut), launcher, psQuote(filepath.Dir(launcher)), psQuote(iconPath+",0"))
	return psrun.Run(context.Background(), "powershell.exe", script)
}

// removeStartMenuShortcut deletes the Start menu entry.
func removeStartMenuShortcut() error {
	programs := filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs`)
	path := filepath.Join(programs, "MailLens.lnk")
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) { // #nosec G703 -- fixed shortcut name under the user's Start menu
		return fmt.Errorf("remove Start menu shortcut: %w", err)
	}
	return nil
}

// launcherPaths returns the ASCII launcher and icon locations.
func launcherPaths() (launcher, icon string, err error) {
	base := filepath.Join(os.Getenv("LOCALAPPDATA"), "MailLens")
	if strings.TrimSpace(os.Getenv("LOCALAPPDATA")) == "" {
		return "", "", fmt.Errorf("LOCALAPPDATA is not set")
	}
	return filepath.Join(base, "start.cmd"), filepath.Join(base, "maillens.ico"), nil
}

// psQuote wraps a value in a PowerShell single-quoted string.
func psQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

// registerProtocol points the toast handler at this executable.
//
// The config path is recorded so a toast can start the server after a reboot
// instead of opening a dead page.
func registerProtocol(configPath string) error {
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable: %w", err)
	}
	command := fmt.Sprintf(`"%s" --focus --config "%s" "%%1"`, executable, configPath)
	steps := [][]string{
		{"add", `HKCU\Software\Classes\maillens`, "/ve", "/d", "URL:MailLens", "/f"},
		{"add", `HKCU\Software\Classes\maillens`, "/v", "URL Protocol", "/d", "", "/f"},
		{"add", `HKCU\Software\Classes\maillens\shell\open\command`, "/ve", "/d", command, "/f"},
	}
	for _, step := range steps {
		output, err := exec.Command("reg.exe", step...).CombinedOutput() // #nosec G204 -- fixed binary, args are built from the executable path
		if err != nil {
			return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(output)))
		}
	}
	return nil
}
