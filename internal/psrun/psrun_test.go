package psrun

import (
	"context"
	"encoding/base64"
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
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := Run(ctx, "   ", "Write-Output ok")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
}
