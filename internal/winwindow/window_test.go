package winwindow

import (
	"testing"

	"github.com/Fridmak/maillens/internal/uimark"
)

// edgeInfo returns a visible Edge app-mode window with the given title.
func edgeInfo(title string) Info {
	return Info{
		Handle:  1,
		PID:     42,
		Class:   DefaultClass,
		Title:   title,
		Image:   `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		Visible: true,
	}
}

func TestPolicyMatch(t *testing.T) {
	app := uimark.Title("Дайджест почты")
	tab := app + " — Личный: Microsoft Edge"

	chrome := edgeInfo(app)
	chrome.Image = `C:\Program Files\Google\Chrome\Application\chrome.exe`

	lowercasePath := edgeInfo(app)
	lowercasePath.Image = `c:\program files (x86)\microsoft\edge\application\MSEDGE.EXE`

	foreignImage := edgeInfo(app)
	foreignImage.Image = `C:\Apps\Slack\slack.exe`

	wrongClass := edgeInfo(app)
	wrongClass.Class = "Notepad"

	hidden := edgeInfo(app)
	hidden.Visible = false

	emptyImage := edgeInfo(app)
	emptyImage.Image = ""

	noMarker := edgeInfo("Дайджест почты")

	cases := []struct {
		name string
		info Info
		want bool
	}{
		{"edge app window", edgeInfo(app), true},
		{"chrome app window", chrome, true},
		{"lowercase path", lowercasePath, true},
		{"browser tab with marker in the middle", edgeInfo(tab), false},
		{"foreign process with the same class", foreignImage, false},
		{"same class without the marker", noMarker, false},
		{"wrong class", wrongClass, false},
		{"invisible window", hidden, false},
		{"image cannot be queried", emptyImage, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := DefaultPolicy().Match(tc.info); got != tc.want {
				t.Errorf("Match(%+v) = %v, want %v", tc.info, got, tc.want)
			}
		})
	}
}

func TestPolicyMatchMinimizedWindow(t *testing.T) {
	app := edgeInfo(uimark.Title("Настройки"))
	app.Minimized = true
	if !DefaultPolicy().Match(app) {
		t.Error("a minimized app window was rejected; it can be restored")
	}
}

func TestPolicyZeroValueUsesDefaults(t *testing.T) {
	var policy Policy
	if !policy.Match(edgeInfo(uimark.Title("Проверка"))) {
		t.Error("zero-value Policy rejected an Edge app window")
	}

	firefox := edgeInfo(uimark.Title("Проверка"))
	firefox.Image = `C:\Program Files\Mozilla Firefox\firefox.exe`
	if policy.Match(firefox) {
		t.Error("zero-value Policy accepted a non-Chromium browser")
	}
}

func TestPolicyCustomSuffix(t *testing.T) {
	policy := Policy{TitleSuffix: " :: Demo"}
	custom := edgeInfo("Inbox :: Demo")
	if !policy.Match(custom) {
		t.Error("custom suffix did not match")
	}
	if policy.Match(edgeInfo(uimark.Title("Inbox"))) {
		t.Error("custom suffix matched the default marker")
	}
}

func TestPolicyCustomClassesAndImages(t *testing.T) {
	policy := Policy{
		Classes: []string{"MyAppWindow"},
		Images:  []string{"myapp.exe"},
	}
	info := Info{
		Class:   "myappwindow",
		Title:   uimark.Title("Inbox"),
		Image:   `D:\Apps\MyApp\MYAPP.EXE`,
		Visible: true,
	}
	if !policy.Match(info) {
		t.Error("custom policy rejected a matching window")
	}
	if policy.Match(edgeInfo(uimark.Title("Inbox"))) {
		t.Error("custom policy accepted an Edge window")
	}
}

func TestRankPrefersRestoredWindow(t *testing.T) {
	minimized := edgeInfo(uimark.Title("Дайджест почты"))
	minimized.Handle = 10
	minimized.Minimized = true

	visible := edgeInfo(uimark.Title("Дайджест почты"))
	visible.Handle = 20

	got, ok := Rank([]Info{minimized, visible})
	if !ok {
		t.Fatal("Rank reported no window")
	}
	if got.Handle != visible.Handle {
		t.Errorf("Rank picked handle %d, want %d", got.Handle, visible.Handle)
	}
}

func TestRankKeepsZOrderAmongRestoredWindows(t *testing.T) {
	first := edgeInfo(uimark.Title("Дайджест почты"))
	first.Handle = 30
	second := edgeInfo(uimark.Title("Дайджест почты"))
	second.Handle = 40

	got, ok := Rank([]Info{first, second})
	if !ok {
		t.Fatal("Rank reported no window")
	}
	if got.Handle != first.Handle {
		t.Errorf("Rank picked handle %d, want the first %d", got.Handle, first.Handle)
	}
}

func TestRankFallsBackToMinimizedWindow(t *testing.T) {
	first := edgeInfo(uimark.Title("Дайджест почты"))
	first.Handle = 50
	first.Minimized = true
	second := edgeInfo(uimark.Title("Дайджест почты"))
	second.Handle = 60
	second.Minimized = true

	got, ok := Rank([]Info{first, second})
	if !ok {
		t.Fatal("Rank reported no window")
	}
	if got.Handle != first.Handle {
		t.Errorf("Rank picked handle %d, want the first %d", got.Handle, first.Handle)
	}
}

func TestRankEmpty(t *testing.T) {
	info, ok := Rank(nil)
	if ok {
		t.Errorf("Rank(nil) reported %+v", info)
	}
	if info != (Info{}) {
		t.Errorf("Rank(nil) = %+v, want zero Info", info)
	}
}

func TestResultString(t *testing.T) {
	cases := map[Result]string{
		Focused:    "focused",
		Refused:    "refused",
		Gone:       "gone",
		Result(99): "Result(99)",
	}
	for result, want := range cases {
		if got := result.String(); got != want {
			t.Errorf("Result(%d).String() = %q, want %q", int(result), got, want)
		}
	}
}

func TestImageName(t *testing.T) {
	cases := map[string]string{
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`: "msedge.exe",
		"C:/Program Files/Google/Chrome/chrome.exe":              "chrome.exe",
		`msedge.exe`:        "msedge.exe",
		"":                  "",
		`C:\Program Files\`: "",
	}
	for image, want := range cases {
		if got := imageName(image); got != want {
			t.Errorf("imageName(%q) = %q, want %q", image, got, want)
		}
	}
}
