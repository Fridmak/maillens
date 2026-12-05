package psrun

import (
	"context"
	"encoding/base64"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func TestEncodePreservesCyrillic(t *testing.T) {
	script := "$shortcut.TargetPath = 'C:\\Users\\Пользователь\\MailLens\\maillens.exe'"
	encoded := Encode(script)
	payload, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(payload)%2 != 0 {
		t.Fatalf("odd payload length %d", len(payload))
	}
	units := make([]uint16, 0, len(payload)/2)
	for i := 0; i < len(payload); i += 2 {
		units = append(units, uint16(payload[i])|uint16(payload[i+1])<<8)
	}
	decoded := string(utf16.Decode(units))
	if decoded != script {
		t.Fatalf("round trip mismatch:\n got %q\nwant %q", decoded, script)
	}
	if !strings.Contains(decoded, "Пользователь") {
		t.Fatal("cyrillic was lost")
	}
}

func TestRunHonoursCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Run(ctx, "powershell.exe", "Write-Output 1"); err == nil {
		t.Fatal("canceled context must fail")
	}
}

func TestRunUsesDefaultShell(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("PowerShell runs only on Windows")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := Run(ctx, "   ", "Write-Output ok")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
}

func TestSanitizedEnvDropsSecrets(t *testing.T) {
	env := []string{
		"PATH=C:\\Windows",
		"GMAIL_APP_PASSWORD=secret",
		"OPENCODE_API_KEY=key",
		"TELEGRAM_BOT_TOKEN=token",
		"HOME=C:\\Users\\user",
	}
	cleaned := sanitizedEnv(env)
	joined := strings.Join(cleaned, "\n")
	for _, secret := range []string{"GMAIL_APP_PASSWORD", "OPENCODE_API_KEY", "TELEGRAM_BOT_TOKEN"} {
		if strings.Contains(joined, secret) {
			t.Fatalf("%s leaked into child env", secret)
		}
	}
	if !strings.Contains(joined, "PATH=") || !strings.Contains(joined, "HOME=") {
		t.Fatal("safe variables were dropped")
	}
}

func TestResolveShellPrefersAbsolutePath(t *testing.T) {
	shell := resolveShell("powershell.exe")
	if shell == "" {
		t.Fatal("empty shell")
	}
	if !strings.HasSuffix(strings.ToLower(shell), "powershell.exe") {
		t.Fatalf("shell=%q", shell)
	}
	if custom := resolveShell("/bin/sh"); custom != "/bin/sh" {
		t.Fatalf("custom shell=%q", custom)
	}
}
