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
	"os/exec"
	"strings"
	"unicode/utf16"
)

// Run executes the script with powershell.exe (or the provided executable).
func Run(ctx context.Context, shell, script string) error {
	if strings.TrimSpace(shell) == "" {
		shell = "powershell.exe"
	}
	command := exec.CommandContext(ctx, shell,
		"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
		"-EncodedCommand", Encode(script),
	)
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

// Encode returns the base64 UTF-16LE representation used by -EncodedCommand.
func Encode(script string) string {
	units := utf16.Encode([]rune(script))
	payload := make([]byte, 0, len(units)*2)
	for _, unit := range units {
		payload = append(payload, byte(unit), byte(unit>>8))
	}
	return base64.StdEncoding.EncodeToString(payload)
}
