package platform

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Fridmak/maillens/internal/psrun"
)

// Names created in the project directory and in the Startup folder.
const (
	shortcutName   = "MailLens.lnk"
	executableName = "maillens.exe"
	configName     = "config.json"
)

// shortcutTimeout bounds one PowerShell shortcut invocation.
//
// EnsureShortcut has no context parameter, so it applies its own deadline: a
// stuck COM call must not block the startup path forever.
const shortcutTimeout = 30 * time.Second

// Runner executes one PowerShell script.
//
// Tests replace it with a function that records the script instead of starting
// a process.
type Runner func(ctx context.Context, script string) error

// Autostart manages the MailLens shortcut in the Windows Startup folder.
//
// The zero value is usable: an empty PowerShell name falls back to
// "powershell.exe" and a nil Runner starts the real process.
type Autostart struct {
	// PowerShell is the executable that creates the shortcut.
	PowerShell string
	// Runner executes one PowerShell script; nil means the built-in runner.
	Runner Runner
}

// NewAutostart returns an Autostart that runs powershell.exe.
func NewAutostart() *Autostart {
	autostart := &Autostart{PowerShell: "powershell.exe"}
	autostart.Runner = autostart.runPowerShell
	return autostart
}

// EnsureShortcut creates MailLens.lnk in startupDir.
//
// The shortcut starts projectDir\maillens.exe with
// --config "projectDir\config.json" and the project directory as the working
// directory. The target file does not have to exist yet: the shortcut is
// created during installation, before the first build is copied. Missing
// startupDir parents are created.
//
// Relative paths are resolved against the current directory, because a
// shortcut must store an absolute target. Both directories must be non-empty.
func EnsureShortcut(projectDir, startupDir string) error {
	return NewAutostart().EnsureShortcut(projectDir, startupDir)
}

// EnsureShortcutTarget creates a Startup shortcut for an explicit executable.
//
// WScript.Shell stores strings through an ANSI API on this machine: any path
// with Cyrillic characters turns into question marks. Callers must pass ASCII
// values for target, arguments and working directory.
func EnsureShortcutTarget(target, arguments, workDir, startupDir string) error {
	return NewAutostart().EnsureShortcutTarget(target, arguments, workDir, startupDir)
}

// EnsureShortcutTarget creates a shortcut for one explicit executable.
func (a *Autostart) EnsureShortcutTarget(target, arguments, workDir, startupDir string) error {
	if strings.TrimSpace(target) == "" {
		return errors.New("platform: target path is empty")
	}
	startup, err := filepath.Abs(strings.TrimSpace(startupDir))
	if err != nil {
		return fmt.Errorf("platform: resolve startup directory %q: %w", startupDir, err)
	}
	if strings.TrimSpace(workDir) == "" {
		return errors.New("platform: working directory is required")
	}
	if !asciiOnly(target) || !asciiOnly(arguments) || !asciiOnly(workDir) || !asciiOnly(startup) {
		return errors.New("platform: shortcut values must be ASCII; use the ASCII launcher")
	}
	if err := os.MkdirAll(startup, 0o750); err != nil {
		return fmt.Errorf("platform: create startup directory %s: %w", startup, err)
	}
	shortcut := filepath.Join(startup, shortcutName)
	runner := a.Runner
	if runner == nil {
		runner = a.runPowerShell
	}
	ctx, cancel := context.WithTimeout(context.Background(), shortcutTimeout)
	defer cancel()
	if err := runner(ctx, shortcutScript(shortcut, target, arguments, workDir)); err != nil {
		return fmt.Errorf("platform: create startup shortcut %s: %w", shortcut, err)
	}
	return nil
}

// EnsureShortcut creates the Startup shortcut with this Autostart runner.
func (a *Autostart) EnsureShortcut(projectDir, startupDir string) error {
	project, startup, err := resolveDirs(projectDir, startupDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(startup, 0o750); err != nil {
		return fmt.Errorf("platform: create startup directory %s: %w", startup, err)
	}
	shortcut := filepath.Join(startup, shortcutName)
	target := filepath.Join(project, executableName)
	if _, statErr := os.Stat(target); statErr != nil {
		distTarget := filepath.Join(project, "dist", executableName)
		if _, distErr := os.Stat(distTarget); distErr == nil {
			target = distTarget
		}
	}
	config := filepath.Join(project, configName)
	arguments := `--config "` + config + `"`
	if !asciiOnly(project) || !asciiOnly(target) || !asciiOnly(config) {
		return errors.New("platform: Windows shortcut values must be ASCII; use the ASCII launcher")
	}
	runner := a.Runner
	if runner == nil {
		runner = a.runPowerShell
	}
	ctx, cancel := context.WithTimeout(context.Background(), shortcutTimeout)
	defer cancel()
	if err := runner(ctx, shortcutScript(shortcut, target, arguments, project)); err != nil {
		return fmt.Errorf("platform: create startup shortcut %s: %w", shortcut, err)
	}
	return nil
}

// RemoveShortcut deletes MailLens.lnk from startupDir.
//
// A missing shortcut is not an error, so the function is safe to call during
// every install and uninstall. An empty startupDir is rejected.
func RemoveShortcut(startupDir string) error {
	return NewAutostart().RemoveShortcut(startupDir)
}

// RemoveShortcut deletes the Startup shortcut managed by this Autostart.
func (a *Autostart) RemoveShortcut(startupDir string) error {
	text := strings.TrimSpace(startupDir)
	if text == "" {
		return errors.New("platform: startup directory is empty")
	}
	shortcut := filepath.Join(filepath.Clean(text), shortcutName)
	if err := os.Remove(shortcut); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("platform: remove startup shortcut %s: %w", shortcut, err)
	}
	return nil
}

// resolveDirs validates the two directories and makes them absolute.
func resolveDirs(projectDir, startupDir string) (project, startup string, err error) {
	if strings.TrimSpace(projectDir) == "" {
		return "", "", errors.New("platform: project directory is empty")
	}
	if strings.TrimSpace(startupDir) == "" {
		return "", "", errors.New("platform: startup directory is empty")
	}
	project, err = filepath.Abs(strings.TrimSpace(projectDir))
	if err != nil {
		return "", "", fmt.Errorf("platform: resolve project directory %q: %w", projectDir, err)
	}
	startup, err = filepath.Abs(strings.TrimSpace(startupDir))
	if err != nil {
		return "", "", fmt.Errorf("platform: resolve startup directory %q: %w", startupDir, err)
	}
	return project, startup, nil
}

// shortcutScript builds the PowerShell program that writes the .lnk file.
//
// Every value must be ASCII: WScript.Shell stores strings through an ANSI API
// and turns Cyrillic into question marks. The caller puts a Unicode launcher
// under an ASCII path (for example %LOCALAPPDATA%\MailLens) and points the
// shortcut there.
func shortcutScript(shortcut, target, arguments, workDir string) string {
	var script strings.Builder
	script.WriteString("$ErrorActionPreference = 'Stop'\n")
	script.WriteString("$shell = New-Object -ComObject WScript.Shell\n")
	script.WriteString("$shortcut = $shell.CreateShortcut(")
	script.WriteString(psQuote(shortcut))
	script.WriteString(")\n")
	script.WriteString("$shortcut.TargetPath = ")
	script.WriteString(psQuote(target))
	script.WriteString("\n")
	script.WriteString("$shortcut.Arguments = ")
	script.WriteString(psQuote(arguments))
	script.WriteString("\n")
	script.WriteString("$shortcut.WorkingDirectory = ")
	script.WriteString(psQuote(workDir))
	script.WriteString("\n")
	script.WriteString("$shortcut.WindowStyle = 7\n")
	script.WriteString("$shortcut.Description = 'MailLens'\n")
	script.WriteString("$shortcut.Save()\n")
	return script.String()
}

// psQuote wraps value in single quotes and doubles embedded apostrophes.
func psQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

// asciiOnly reports whether every character is ASCII.
func asciiOnly(value string) bool {
	for _, ch := range value {
		if ch > 127 {
			return false
		}
	}
	return true
}

// runPowerShell executes script with the configured PowerShell executable.
func (a *Autostart) runPowerShell(ctx context.Context, script string) error {
	return psrun.Run(ctx, a.PowerShell, script)
}
