// Command maillens runs the local digest server or a single digest pass.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Fridmak/maillens/internal/app"
	"github.com/Fridmak/maillens/internal/httpapi"
	"github.com/Fridmak/maillens/internal/platform"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "maillens:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		configPath = flag.String("config", "config.json", "path to config.json")
		once       = flag.Bool("once", false, "run one digest pass and exit")
		dryRun     = flag.Bool("dry-run", false, "classify locally and write digest.dryrun.*")
		force      = flag.Bool("force", false, "ignore the minimum interval")
		noBrowser  = flag.Bool("no-browser", false, "do not open the digest page")
		port       = flag.Int("port", 47821, "local HTTP port")
		install    = flag.Bool("install-autostart", false, "create the Startup shortcut")
		remove     = flag.Bool("remove-autostart", false, "remove the Startup shortcut")
		showVer    = flag.Bool("version", false, "print the build version and exit")
		focus      = flag.Bool("focus", false, "focus the running app window")
		openOnly   = flag.Bool("open", false, "open the running UI or start the server")
		background = flag.Bool("background", false, "detach from the console and keep running")
	)
	flag.Parse()

	if *showVer {
		fmt.Println(versionInfo())
		return nil
	}
	if *focus {
		focusMailLens(flag.Args())
		return nil
	}
	if *background {
		detachConsole()
	}
	if *openOnly {
		target := fmt.Sprintf("http://127.0.0.1:%d/", *port)
		if serverRunning(target) {
			focusMailLens([]string{"maillens://open?url=" + url.QueryEscape(target)})
			return nil
		}
	}
	if err := registerProtocol(); err != nil {
		fmt.Fprintln(os.Stderr, "maillens: register protocol:", err)
	}

	application, err := app.Build(*configPath, app.WithVersion(version))
	if err != nil {
		return err
	}
	defer application.Close()

	startupDir := filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs", "Startup")
	if *install {
		if err := installAutostart(application); err != nil {
			return err
		}
		fmt.Println("Автозапуск установлен.")
		return nil
	}
	if *remove {
		if err := platform.RemoveShortcut(startupDir); err != nil {
			return err
		}
		fmt.Println("Автозапуск удалён.")
		return nil
	}

	if *once {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		result, err := application.RunOnce(ctx, *dryRun, *force)
		if errors.Is(err, app.ErrTooSoon) {
			fmt.Println("Слишком рано: прошлый запуск был меньше минимального интервала.")
			return nil
		}
		if errors.Is(err, httpapi.ErrBusy) {
			fmt.Println("Сбор уже идёт: параллельный запуск пропущен.")
			return nil
		}
		if err != nil {
			return err
		}
		fmt.Printf("Готово: писем %d, страниц %d, режим %s\n", len(result.Items), result.Pages, result.Source)
		return nil
	}

	server := application.NewServer()
	listener, err := server.Listen(*port)
	if err != nil {
		application.Log(err.Error())
		return err
	}
	actualPort := server.Port()
	application.SetPort(actualPort)
	url := fmt.Sprintf("http://127.0.0.1:%d/", actualPort)
	application.Log("serving " + url)
	fmt.Println("Открыто:", url)
	if !*noBrowser && application.Config().OpenBrowser {
		openBrowser(url)
	}

	go func() {
		if _, runErr := application.RunOnce(context.Background(), false, false); runErr != nil &&
			!errors.Is(runErr, app.ErrTooSoon) && !errors.Is(runErr, httpapi.ErrBusy) {
			application.Log("startup run: " + runErr.Error())
		}
	}()

	// Periodic collection follows the configured interval: the scheduler asks
	// the app how long is left until the next run, so a two minute interval
	// really runs every two minutes. Settings changes and finished runs wake
	// the scheduler immediately.
	go func() {
		for {
			wait := application.NextRunDelay()
			if wait < 0 {
				wait = time.Hour
			}
			if wait < time.Second {
				wait = time.Second
			}
			timer := time.NewTimer(wait)
			select {
			case <-timer.C:
			case <-application.WakeCh():
				timer.Stop()
				continue
			}
			if !application.Due() {
				continue
			}
			if err := application.RunAsync(false); err != nil && !errors.Is(err, httpapi.ErrBusy) {
				application.Log("periodic run: " + err.Error())
			}
		}
	}()

	errCh := make(chan error, 1)
	go func() { errCh <- server.Serve(listener) }()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	select {
	case err := <-errCh:
		if err != nil {
			application.Log("server: " + err.Error())
			return err
		}
	case <-stop:
		application.Log("stopped")
	}
	return listener.Close()
}

// serverRunning reports whether a MailLens server already owns the local port.
func serverRunning(base string) bool {
	client := http.Client{Timeout: time.Second}
	response, err := client.Get(base + "health")
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode == http.StatusOK
}

// openBrowser opens the digest in a standalone Edge/Chrome window when those
// browsers are installed. The --app window has no address bar or tabs; if no
// supported browser is found, the default handler opens the normal browser.
func openBrowser(url string) {
	if browser := findAppBrowser(); browser != "" {
		cmd := exec.Command(browser, "--app="+url, "--window-size=1220,900") // #nosec G204 -- browser path is resolved from fixed install locations
		if err := cmd.Start(); err == nil {
			_ = cmd.Process.Release()
			return
		}
	}
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url) // #nosec G204 -- fixed Windows handler
	if err := cmd.Start(); err != nil {
		return
	}
	_ = cmd.Process.Release()
}

// findAppBrowser returns the first installed Edge or Chrome executable.
//
// Edge is preferred because it ships with Windows. An empty result means the
// caller should use the default protocol handler.
func findAppBrowser() string {
	var candidates []string
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
		base := os.Getenv(env)
		if base == "" {
			continue
		}
		candidates = append(candidates,
			filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe"),
			filepath.Join(base, "Google", "Chrome", "Application", "chrome.exe"),
		)
	}
	for _, candidate := range candidates {
		// #nosec G703 -- candidates are fixed browser subpaths under trusted Windows install directories.
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

// installAutostart writes an ASCII launcher and points the Startup shortcut at
// cmd.exe. WScript.Shell stores shortcut strings through an ANSI API, so any
// Cyrillic path in TargetPath, Arguments or WorkingDirectory becomes "?". The
// launcher lives in %LOCALAPPDATA%\MailLens, switches the console to UTF-8
// and starts the real executable with the Unicode project paths.
func installAutostart(application *app.App) error {
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		return errors.New("LOCALAPPDATA is not set")
	}
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable: %w", err)
	}
	installDir := filepath.Join(localAppData, "MailLens")
	if err := os.MkdirAll(installDir, 0o750); err != nil { // #nosec G703 -- path under LOCALAPPDATA
		return fmt.Errorf("create install dir: %w", err)
	}
	configPath := application.ConfigPath()
	launcher := filepath.Join(installDir, "start.cmd")
	content := "@echo off\r\n" +
		"chcp 65001 >nul\r\n" +
		"cd /d \"" + application.BaseDir() + "\"\r\n" +
		"start \"\" \"" + executable + "\" --open --background --config \"" + configPath + "\"\r\n"
	if err := os.WriteFile(launcher, []byte(content), 0o600); err != nil { // #nosec G703 -- path under LOCALAPPDATA
		return fmt.Errorf("write launcher: %w", err)
	}
	startupDir := filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs", "Startup")
	commandProcessor := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	if _, err := os.Stat(commandProcessor); err != nil { // #nosec G703 -- fixed system path
		commandProcessor = "cmd.exe"
	}
	return platform.EnsureShortcutTarget(commandProcessor, `/c "`+launcher+`"`, installDir, startupDir)
}
