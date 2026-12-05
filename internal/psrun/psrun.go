// Package psrun executes a PowerShell script with Unicode-safe arguments.
//
// PowerShell 5.1 reads non-ASCII text from -Command using the console code
// page, so Cyrillic paths and subjects arrive as question marks. Passing the
// script through -EncodedCommand (UTF-16LE, base64) avoids that entirely.
package psrun

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

// secretEnv lists environment variables that child processes never need.
var secretEnv = map[string]bool{
	"GMAIL_APP_PASSWORD": true,
	"OPENCODE_API_KEY":   true,
	"TELEGRAM_BOT_TOKEN": true,
}

// Run executes the script with powershell.exe (or the provided executable).
func Run(ctx context.Context, shell, script string) error {
	command := exec.CommandContext(ctx, resolveShell(shell), // #nosec G204 -- fixed shell path, encoded script
		"-NoProfile", "-NonInteractive", "-EncodedCommand", Encode(script),
	)
	command.Env = sanitizedEnv(os.Environ())
	output, err := command.CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(output))
		if detail != "" {
			return fmt.Errorf("powershell: %w: %s", err, detail)
		}
		return fmt.Errorf("powershell: %w", err)
	}
	return nil
}

// resolveShell prefers the absolute Windows PowerShell path.
func resolveShell(shell string) string {
	shell = strings.TrimSpace(shell)
	if shell != "" && !strings.EqualFold(shell, "powershell.exe") {
		return shell
	}
	if root := os.Getenv("SystemRoot"); root != "" {
		candidate := filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		if _, err := os.Stat(candidate); err == nil { // #nosec G703 -- fixed system path
			return candidate
		}
	}
	if shell != "" {
		return shell
	}
	return "powershell.exe"
}

// sanitizedEnv drops credential variables from the child environment.
func sanitizedEnv(env []string) []string {
	result := make([]string, 0, len(env))
	for _, entry := range env {
		name, _, found := strings.Cut(entry, "=")
		if found && secretEnv[strings.ToUpper(name)] {
			continue
		}
		result = append(result, entry)
	}
	return result
}

// Encode returns the base64 UTF-16LE representation used by -EncodedCommand.
func Encode(script string) string {
	units := utf16.Encode([]rune(script))
	payload := make([]byte, 0, len(units)*2)
	for _, unit := range units {
		payload = append(payload, byte(unit), byte(unit>>8)) // #nosec G115 -- intentional UTF-16LE low/high byte
	}
	return base64.StdEncoding.EncodeToString(payload)
}
