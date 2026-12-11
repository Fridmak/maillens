package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Fridmak/maillens/internal/config"
)

func TestResolveConfigPathExplicitValuePassesThrough(t *testing.T) {
	got, fresh, err := resolveConfigPath(`C:\somewhere\custom.json`)
	if err != nil || got != `C:\somewhere\custom.json` || fresh {
		t.Fatalf("resolveConfigPath(explicit) = %q fresh=%v %v", got, fresh, err)
	}
	if _, statErr := os.Stat(got); !os.IsNotExist(statErr) {
		t.Fatalf("explicit missing config must not be created, stat err = %v", statErr)
	}
}

func TestResolveConfigPathCreatesDefaultInStandardLocation(t *testing.T) {
	base := t.TempDir()
	t.Setenv("LOCALAPPDATA", filepath.Join(base, "LocalAppData"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "xdg"))

	path, fresh, err := resolveConfigPath("")
	if err != nil {
		t.Fatalf("resolveConfigPath: %v", err)
	}
	if !fresh {
		t.Fatal("first resolve did not report a freshly created config")
	}
	if !strings.HasSuffix(path, filepath.Join("MailLens", "config.json")) {
		t.Fatalf("path = %q, want .../MailLens/config.json", path)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("created config does not load: %v", err)
	}
	if len(cfg.Accounts) != 0 {
		t.Fatalf("default config has %d accounts, want none", len(cfg.Accounts))
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	again, freshAgain, err := resolveConfigPath("")
	if err != nil || again != path || freshAgain {
		t.Fatalf("second resolve = %q fresh=%v %v", again, freshAgain, err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("second resolve rewrote the existing config")
	}
	if !configNeedsSetup(path) {
		t.Fatal("fresh default config does not report the setup state")
	}
}
