package notify

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// captureRunner returns a Windows notifier that records the script.
func captureRunner(script *string, calls *int) *Windows {
	return &Windows{
		PowerShell: "powershell.exe",
		Runner: func(_ context.Context, value string) error {
			*script = value
			*calls++
			return nil
		},
	}
}

func TestWindowsNotifyBuildsToastScript(t *testing.T) {
	var script string
	calls := 0
	notifier := captureRunner(&script, &calls)
	err := notifier.Notify(
		`Почта & "<O'Reilly>"`,
		"Строка 1\nСтрока 2",
		"https://example.com/a?b=1&c=2",
	)
	if err != nil {
		t.Fatalf("Notify returned an error: %v", err)
	}
	if calls != 1 {
		t.Fatalf("runner called %d times, want 1", calls)
	}
	markers := []string{
		"ToastNotificationManager",
		"ToastGeneric",
		"$xml.LoadXml(",
		"$toast.Tag = 'mail'",
		"$toast.Group = 'maillens'",
		`activationType="protocol"`,
		`launch="https://example.com/a?b=1&amp;c=2"`,
		`<action content="Открыть" activationType="protocol" arguments="https://example.com/a?b=1&amp;c=2"/>`,
		"Почта &amp; &quot;&lt;O&apos;Reilly&gt;&quot;",
		"Строка 1 Строка 2",
		toastAppID,
	}
	for _, marker := range markers {
		if !strings.Contains(script, marker) {
			t.Errorf("toast script is missing %q", marker)
		}
	}
	if strings.Contains(script, "O'Reilly") {
		t.Error("apostrophe is not escaped in the toast script")
	}
	if strings.Contains(script, "Строка 1\nСтрока 2") {
		t.Error("message line break is not collapsed")
	}
}

func TestWindowsNotifyLoopbackUsesAppProtocol(t *testing.T) {
	var script string
	calls := 0
	notifier := captureRunner(&script, &calls)
	if err := notifier.Notify("Почта", "Открыть", "http://127.0.0.1:47821/"); err != nil {
		t.Fatalf("Notify: %v", err)
	}
	want := `launch="maillens://open?url=http%3A%2F%2F127.0.0.1%3A47821%2F"`
	if !strings.Contains(script, want) {
		t.Fatalf("toast script does not use the app protocol: %s", script)
	}
	if strings.Contains(script, `launch="http://127.0.0.1`) {
		t.Fatal("toast still launches the browser URL")
	}
}

func TestWindowsNotifyWithoutURL(t *testing.T) {
	var script string
	calls := 0
	notifier := captureRunner(&script, &calls)
	if err := notifier.Notify("Заголовок", "Текст", ""); err != nil {
		t.Fatalf("Notify returned an error: %v", err)
	}
	if strings.Contains(script, "launch=") {
		t.Error("toast without a URL contains a launch attribute")
	}
	if strings.Contains(script, "<actions>") {
		t.Error("toast without a URL contains an action button")
	}
	if !strings.Contains(script, "<text>Заголовок</text>") {
		t.Error("toast script is missing the title")
	}
}

func TestWindowsNotifyDropsUnsafeURL(t *testing.T) {
	var script string
	calls := 0
	notifier := captureRunner(&script, &calls)
	if err := notifier.Notify("Заголовок", "Текст", "javascript:alert(1)"); err != nil {
		t.Fatalf("Notify returned an error: %v", err)
	}
	if strings.Contains(script, "javascript:") {
		t.Error("javascript URL leaked into the toast script")
	}
	if strings.Contains(script, "<actions>") {
		t.Error("unsafe URL still produced an action button")
	}
}

func TestWindowsNotifyFallsBackToTitle(t *testing.T) {
	var script string
	calls := 0
	notifier := captureRunner(&script, &calls)
	if err := notifier.Notify("   ", "", ""); err != nil {
		t.Fatalf("Notify returned an error: %v", err)
	}
	if !strings.Contains(script, "<text>MailLens</text>") {
		t.Error("empty title does not fall back to MailLens")
	}
}

func TestWindowsNotifyReturnsRunnerError(t *testing.T) {
	notifier := &Windows{
		Runner: func(context.Context, string) error { return errors.New("runner broke") },
	}
	err := notifier.Notify("Заголовок", "Текст", "https://example.com/")
	if err == nil {
		t.Fatal("Notify hid the runner error")
	}
	if !strings.Contains(err.Error(), "runner broke") {
		t.Errorf("error %q does not mention the runner failure", err)
	}
	if !strings.Contains(err.Error(), "show toast") {
		t.Errorf("error %q has no context", err)
	}
}

func TestWindowsNotifyNilReceiver(t *testing.T) {
	var notifier *Windows
	if err := notifier.Notify("Заголовок", "Текст", ""); !errors.Is(err, errNilWindows) {
		t.Errorf("Notify on nil = %v, want errNilWindows", err)
	}
}

func TestNewWindowsDefaults(t *testing.T) {
	notifier := NewWindows()
	if notifier.PowerShell != "powershell.exe" {
		t.Errorf("PowerShell = %q", notifier.PowerShell)
	}
	if notifier.Runner == nil {
		t.Error("NewWindows left Runner nil")
	}
}

func TestRunPowerShellHonoursCanceledContext(t *testing.T) {
	notifier := &Windows{PowerShell: "  "}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := notifier.runPowerShell(ctx, "Write-Output 1")
	if err == nil {
		t.Fatal("canceled context did not fail the runner")
	}
	if !strings.Contains(err.Error(), "powershell") {
		t.Errorf("error %q has no context", err)
	}
}

func TestValidToastURL(t *testing.T) {
	cases := map[string]bool{
		"":                          false,
		"   ":                       false,
		"https://example.com/":      true,
		"http://127.0.0.1:47821/":   true,
		"javascript:alert(1)":       false,
		"file:///C:/temp/report.md": false,
		"http:///missing-host":      false,
		"http://[::1":               false,
		"/settings":                 false,
	}
	for raw, want := range cases {
		if got := validToastURL(raw); got != want {
			t.Errorf("validToastURL(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestNoop(t *testing.T) {
	var notifier Notifier = Noop{}
	if err := notifier.Notify("Заголовок", "Текст", "https://example.com/"); err != nil {
		t.Errorf("Noop.Notify returned an error: %v", err)
	}
}
