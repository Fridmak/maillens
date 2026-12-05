package platform

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureShortcutBuildsScript(t *testing.T) {
	project := filepath.Join(t.TempDir(), "O'Brien project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatalf("create project directory: %v", err)
	}
	startup := filepath.Join(t.TempDir(), "Microsoft", "Windows", "Start Menu", "Programs", "Startup")
	var script string
	autostart := &Autostart{Runner: func(_ context.Context, value string) error {
		script = value
		return nil
	}}
	if err := autostart.EnsureShortcut(project, startup); err != nil {
		t.Fatalf("EnsureShortcut returned an error: %v", err)
	}
	if info, err := os.Stat(startup); err != nil || !info.IsDir() {
		t.Fatalf("startup directory was not created: %v", err)
	}
	shortcut := filepath.Join(startup, "MailLens.lnk")
	target := filepath.Join(project, "maillens.exe")
	config := filepath.Join(project, "config.json")
	markers := []string{
		"WScript.Shell",
		"CreateShortcut(" + psQuote(shortcut) + ")",
		"$shortcut.TargetPath = " + psQuote(target),
		"$shortcut.Arguments = " + psQuote(`--config "`+config+`"`),
		"$shortcut.WorkingDirectory = " + psQuote(project),
		"$shortcut.Save()",
		"$ErrorActionPreference = 'Stop'",
	}
	for _, marker := range markers {
		if !strings.Contains(script, marker) {
			t.Errorf("shortcut script is missing %q", marker)
		}
	}
	if !strings.Contains(script, "O''Brien project") {
		t.Error("apostrophe in the project path is not escaped")
	}
	if strings.Contains(script, "O'Brien project") {
		t.Error("raw apostrophe leaked into the shortcut script")
	}
	if !strings.Contains(script, `--config "`) {
		t.Error("config path is not quoted inside Arguments")
	}
}

func TestEnsureShortcutUsesDistTarget(t *testing.T) {
	project := t.TempDir()
	if err := os.MkdirAll(filepath.Join(project, "dist"), 0o755); err != nil {
		t.Fatalf("create dist: %v", err)
	}
	exe := filepath.Join(project, "dist", "maillens.exe")
	if err := os.WriteFile(exe, []byte("MZ"), 0o755); err != nil {
		t.Fatalf("create exe: %v", err)
	}
	startup := filepath.Join(t.TempDir(), "Startup")
	var script string
	autostart := &Autostart{Runner: func(_ context.Context, value string) error {
		script = value
		return nil
	}}
	if err := autostart.EnsureShortcut(project, startup); err != nil {
		t.Fatalf("EnsureShortcut: %v", err)
	}
	if !strings.Contains(script, psQuote(exe)) {
		t.Fatal("dist executable was not picked as the target")
	}
}

func TestEnsureShortcutRejectsNonASCII(t *testing.T) {
	project := filepath.Join(t.TempDir(), "Рабочий стол")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatalf("create project: %v", err)
	}
	autostart := &Autostart{Runner: func(context.Context, string) error {
		t.Error("runner must not be called for a non-ASCII path")
		return nil
	}}
	if err := autostart.EnsureShortcut(project, filepath.Join(t.TempDir(), "Startup")); err == nil {
		t.Fatal("expected ASCII validation error")
	}
}

func TestEnsureShortcutRunnerError(t *testing.T) {
	autostart := &Autostart{Runner: func(context.Context, string) error {
		return errors.New("runner broke")
	}}
	err := autostart.EnsureShortcut(t.TempDir(), t.TempDir())
	if err == nil {
		t.Fatal("EnsureShortcut hid the runner error")
	}
	if !strings.Contains(err.Error(), "runner broke") {
		t.Errorf("error %q does not mention the runner failure", err)
	}
	if !strings.Contains(err.Error(), "create startup shortcut") {
		t.Errorf("error %q has no context", err)
	}
}

func TestEnsureShortcutValidation(t *testing.T) {
	autostart := &Autostart{Runner: func(context.Context, string) error {
		t.Error("runner was called for invalid input")
		return nil
	}}
	if err := autostart.EnsureShortcut("", t.TempDir()); err == nil {
		t.Error("EnsureShortcut accepted an empty project directory")
	}
	if err := autostart.EnsureShortcut("  ", t.TempDir()); err == nil {
		t.Error("EnsureShortcut accepted a blank project directory")
	}
	if err := autostart.EnsureShortcut(t.TempDir(), ""); err == nil {
		t.Error("EnsureShortcut accepted an empty startup directory")
	}
}

func TestRemoveShortcut(t *testing.T) {
	startup := t.TempDir()
	shortcut := filepath.Join(startup, "MailLens.lnk")
	if err := os.WriteFile(shortcut, []byte("stub"), 0o600); err != nil {
		t.Fatalf("create shortcut stub: %v", err)
	}
	if err := RemoveShortcut(startup); err != nil {
		t.Fatalf("RemoveShortcut returned an error: %v", err)
	}
	if _, err := os.Stat(shortcut); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("shortcut still exists after RemoveShortcut: %v", err)
	}
	if err := RemoveShortcut(startup); err != nil {
		t.Errorf("second RemoveShortcut returned an error: %v", err)
	}
	if err := RemoveShortcut(""); err == nil {
		t.Error("RemoveShortcut accepted an empty startup directory")
	}
	if err := RemoveShortcut("   "); err == nil {
		t.Error("RemoveShortcut accepted a blank startup directory")
	}
}

func TestNewAutostartDefaults(t *testing.T) {
	autostart := NewAutostart()
	if autostart.PowerShell != "powershell.exe" {
		t.Errorf("PowerShell = %q", autostart.PowerShell)
	}
	if autostart.Runner == nil {
		t.Error("NewAutostart left Runner nil")
	}
}

func TestAutostartRunPowerShellHonoursCanceledContext(t *testing.T) {
	autostart := &Autostart{PowerShell: "  "}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := autostart.runPowerShell(ctx, "Write-Output 1")
	if err == nil {
		t.Fatal("canceled context did not fail the runner")
	}
	if !strings.Contains(err.Error(), "powershell") {
		t.Errorf("error %q has no context", err)
	}
}
