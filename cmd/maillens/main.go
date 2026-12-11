// Command maillens runs the local digest server or a single digest pass.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Fridmak/maillens/internal/app"
	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/httpapi"
	"github.com/Fridmak/maillens/internal/instance"
	"github.com/Fridmak/maillens/internal/platform"
	"github.com/Fridmak/maillens/internal/schedule"
	"github.com/Fridmak/maillens/internal/tray"
	"github.com/Fridmak/maillens/internal/uistate"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "maillens:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		configPath = flag.String("config", "", "path to config.json (empty: standard per-user location, created on first run)")
		once       = flag.Bool("once", false, "run one digest pass and exit")
		dryRun     = flag.Bool("dry-run", false, "classify locally and write digest.dryrun.*")
		force      = flag.Bool("force", false, "ignore the minimum interval")
		noBrowser  = flag.Bool("no-browser", false, "do not open the digest page")
		port       = flag.Int("port", 47821, "local HTTP port")
		lanAddress = flag.String("lan-address", "", "listen on this LAN IP for phones and require a token; empty keeps loopback only")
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
	target := focusTarget(flag.Args())
	if *focus {
		if serverRunning(target) {
			launchUI(flag.Args())
			return nil
		}
		// The server is gone: fall through and start it. The notification
		// target still selects its mailbox before the window opens.
	}
	if *background {
		detachConsole()
	}
	if *openOnly {
		base := resolveBaseURL(*port)
		if serverRunning(base) {
			launchUI([]string{"maillens://open?url=" + neturl.QueryEscape(base)})
			return nil
		}
	}
	cfgPath, fresh, err := resolveConfigPath(*configPath)
	if err != nil {
		return err
	}
	if err := registerProtocol(cfgPath); err != nil {
		fmt.Fprintln(os.Stderr, "maillens: register protocol:", err)
	}

	lock, acquired, lockErr := instance.Acquire(`Local\MailLens.Server`)
	if lockErr != nil {
		return lockErr
	}
	if !acquired {
		switch {
		case *once:
			// The server owns config.json and the account journals; a
			// second process would overwrite both.
			fmt.Println("MailLens уже запущен: одновременный сбор пропущен.")
			return nil
		case *install || *remove:
			fmt.Println("MailLens уже запущен: сначала закройте работающий экземпляр.")
			return nil
		case *background && !*openOnly:
			// Unlock trigger: the server already runs. Stay silent instead
			// of raising its window over the lock screen.
			return nil
		}
		return handleExistingInstance(*port, target)
	}
	defer lock.Release()

	buildOpts := []app.Option{app.WithVersion(version)}
	if fresh || configNeedsSetup(cfgPath) {
		buildOpts = append(buildOpts, app.WithLenientConfig())
	}
	application, err := app.Build(cfgPath, buildOpts...)
	if err != nil {
		return err
	}
	defer application.Close()

	startupDir := filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs", "Startup")
	if *install {
		if err := installAutostart(application); err != nil {
			return err
		}
		if err := installScheduledTask(cfgPath); err != nil {
			fmt.Fprintln(os.Stderr, "maillens: scheduled task:", err)
			fmt.Println("Автозапуск установлен, задача Планировщика не создана.")
			return nil
		}
		if err := startMenuShortcut(); err != nil {
			fmt.Fprintln(os.Stderr, "maillens: start menu shortcut:", err)
		}
		// The task covers logon and unlock, so the Startup shortcut would
		// only start a second copy at logon.
		if err := platform.RemoveShortcut(startupDir); err != nil {
			fmt.Fprintln(os.Stderr, "maillens: remove startup shortcut:", err)
		}
		fmt.Println("Автозапуск установлен.")
		return nil
	}
	if *remove {
		if err := platform.RemoveShortcut(startupDir); err != nil {
			return err
		}
		if err := removeScheduledTask(); err != nil {
			fmt.Fprintln(os.Stderr, "maillens: scheduled task:", err)
		}
		if err := removeStartMenuShortcut(); err != nil {
			fmt.Fprintln(os.Stderr, "maillens: start menu shortcut:", err)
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
	lanAddr := strings.TrimSpace(*lanAddress)
	var lanToken string
	if lanAddr != "" {
		ip := net.ParseIP(lanAddr)
		if ip == nil || ip.IsLoopback() {
			return fmt.Errorf("--lan-address must be a non-loopback IP address, got %q", lanAddr)
		}
		token, tokenErr := loadLANToken(cfgPath)
		if tokenErr != nil {
			return tokenErr
		}
		if hostErr := server.AllowHost(lanAddr); hostErr != nil {
			return hostErr
		}
		server.SetToken(token)
		server.SetLoopbackTrust(true)
		lanToken = token
	}
	listener, err := server.Listen(*port)
	if err != nil {
		application.Log(err.Error())
		base := resolveBaseURL(*port)
		if waitForServer(base, 5*time.Second) {
			focusMailLens([]string{"maillens://open?url=" + neturl.QueryEscape(linkWithAccount(base, target))})
			return nil
		}
		return err
	}
	actualPort := server.Port()
	var lanListener net.Listener
	if lanAddr != "" {
		lanListener, err = server.ListenOn(net.JoinHostPort(lanAddr, strconv.Itoa(actualPort)))
		if err != nil {
			_ = listener.Close()
			return err
		}
	}
	application.SetPort(actualPort)
	url := fmt.Sprintf("http://127.0.0.1:%d/", actualPort)
	application.Log("serving " + url)
	if lanToken != "" {
		link := lanLink(lanAddr, actualPort, lanToken)
		if path, writeErr := writeLANURL(cfgPath, link); writeErr != nil {
			application.Log("lan url: " + writeErr.Error())
		} else {
			application.Log(fmt.Sprintf("lan: http://%s/ (token in %s)", net.JoinHostPort(lanAddr, strconv.Itoa(actualPort)), path))
		}
		fmt.Println("В локальной сети:", link)
	}
	fmt.Println("Открыто:", url)

	statePath := uistate.Path()
	executable, _ := os.Executable()
	if writeErr := uistate.Write(statePath, uistate.State{
		BaseURL: url,
		PID:     os.Getpid(),
		Config:  cfgPath,
		Exe:     executable,
		Version: version,
	}); writeErr != nil {
		application.Log("ui state: " + writeErr.Error())
	}
	defer func() { _ = uistate.Remove(statePath) }()

	if account := accountFromLink(target); account != "" {
		if err := application.SetActiveAccount(account); err != nil {
			application.Log("open account: " + err.Error())
		}
	}

	trayQuit := make(chan struct{})
	trayStop, trayErr := tray.Start(tray.Options{
		Title: "MailLens",
		OnOpen: func() {
			launchUI([]string{"maillens://open?url=" + neturl.QueryEscape(url)})
		},
		OnQuit: func() {
			select {
			case <-trayQuit:
			default:
				close(trayQuit)
			}
		},
	})
	if trayErr != nil {
		application.Log("tray: " + trayErr.Error())
	} else {
		defer trayStop()
	}

	if !*noBrowser && (target != "" || application.Config().OpenBrowser) {
		// A restarted server must focus the window left from the previous
		// process instead of opening a second one. A notification opens the
		// UI even when the ordinary startup page is disabled.
		if !focusExistingWindow() {
			openBrowser(url)
		}
	}

	loopCtx, stopLoop := context.WithCancel(context.Background())
	defer stopLoop()

	// The startup pass claims the run gate before this call returns, so the
	// scheduler started below cannot run a second digest in parallel. The pass
	// itself logs per-account failures and sends their notifications.
	if runErr := application.RunStartup(); runErr != nil && !errors.Is(runErr, httpapi.ErrBusy) {
		application.Log("startup run: " + runErr.Error())
	}

	// One scheduler for the desktop: it asks the app how long is left until
	// the next run, so the configured interval is honoured exactly.
	go schedule.Loop(loopCtx, application)

	errCh := make(chan error, 2)
	go func() { errCh <- server.Serve(listener) }()
	if lanListener != nil {
		go func() { errCh <- server.Serve(lanListener) }()
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	var runErr error
	select {
	case err := <-errCh:
		if err != nil {
			application.Log("server: " + err.Error())
			runErr = err
		}
	case <-trayQuit:
		application.Log("stopped from tray")
	case <-stop:
		application.Log("stopped")
	}
	// Stop the HTTP server and wait for active handlers before the deferred
	// application.Close releases journals and the keystore.
	if err := server.Close(); err != nil && runErr == nil {
		runErr = err
	}
	_ = listener.Close()
	if lanListener != nil {
		_ = lanListener.Close()
	}
	return runErr
}

// serverRunning reports whether a MailLens server already owns base.
//
// The body is checked, not just the status: another local service on the same
// port must not make the launcher focus a random browser window. A digest link
// may carry ?account=..., so the health path is built from the origin only.
func serverRunning(base string) bool {
	client := http.Client{Timeout: 1500 * time.Millisecond}
	response, err := client.Get(healthURL(base))
	if err != nil {
		return false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return false
	}
	var health struct {
		App string `json:"app"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&health); err != nil {
		return false
	}
	return health.App == "MailLens"
}

// healthURL points at /health on the same origin, dropping a digest query.
func healthURL(base string) string {
	parsed, err := neturl.Parse(base)
	if err != nil {
		return strings.TrimRight(base, "/") + "/health"
	}
	parsed.Path = "/health"
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String()
}

// waitForServer polls base until a MailLens server answers or timeout expires.
func waitForServer(base string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if serverRunning(base) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// focusTarget extracts the loopback URL from a maillens:// argument.
func focusTarget(args []string) string {
	for _, arg := range args {
		parsed, err := neturl.Parse(arg)
		if err != nil || parsed.Scheme != "maillens" {
			continue
		}
		if raw := parsed.Query().Get("url"); isLoopbackURL(raw) {
			return raw
		}
	}
	return ""
}

// resolveConfigPath returns the effective config location and whether the
// file was just created from defaults.
//
// An explicit --config keeps the historical behavior: the file must exist,
// so a typoed path fails loudly instead of silently starting fresh. Without
// the flag the standard per-user location is used and a missing file is
// created from defaults, so a downloaded executable starts as a fresh
// install instead of exiting with a read error.
func resolveConfigPath(flagValue string) (string, bool, error) {
	if strings.TrimSpace(flagValue) != "" {
		return flagValue, false, nil
	}
	path := config.DefaultPath()
	if _, err := os.Stat(path); err == nil {
		return path, false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", false, fmt.Errorf("maillens: stat config %s: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return "", false, fmt.Errorf("maillens: create config dir: %w", err)
	}
	if err := config.Save(path, config.Default()); err != nil {
		return "", false, fmt.Errorf("maillens: create default config: %w", err)
	}
	fmt.Fprintf(os.Stderr, "maillens: created default config at %s\n", path)
	return path, true, nil
}

// configNeedsSetup reports whether the loaded config has no mailbox yet.
//
// A fresh install (or an existing default file the user has not filled in)
// must open the settings page instead of failing strict validation on the
// empty address, mirroring the mobile app's lenient startup.
func configNeedsSetup(path string) bool {
	cfg, err := config.Load(path)
	if err != nil {
		return false
	}
	_, hasActive := cfg.Active()
	return !hasActive
}

// resolveBaseURL prefers the address published by the running server.
func resolveBaseURL(port int) string {
	if state, err := uistate.Read(uistate.Path()); err == nil && state.BaseURL != "" {
		return state.BaseURL
	}
	return fmt.Sprintf("http://127.0.0.1:%d/", port)
}

// launchUI serializes focus and open requests.
//
// Two quick clicks otherwise both see "no window" and each opens one. The
// second launcher waits for the first to create its window, then focuses it.
func launchUI(args []string) {
	lock, acquired, err := instance.AcquireWait(`Local\MailLens.Launcher`, 8*time.Second)
	if err == nil && acquired {
		defer lock.Release()
	}
	focusMailLens(args)
}

// handleExistingInstance focuses the server that already holds the lock.
//
// A notification target keeps its mailbox; the link is rebuilt on the address
// the running server actually published, so a restarted port does not lose it.
func handleExistingInstance(port int, target string) error {
	base := resolveBaseURL(port)
	if !waitForServer(base, 10*time.Second) {
		return fmt.Errorf("maillens: another instance is running but did not answer on %s", base)
	}
	focusMailLens([]string{"maillens://open?url=" + neturl.QueryEscape(linkWithAccount(base, target))})
	return nil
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

// isLoopbackURL accepts only the local digest URL passed by the toast.
func isLoopbackURL(raw string) bool {
	parsed, err := neturl.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return false
	}
	switch strings.ToLower(parsed.Hostname()) {
	case "127.0.0.1", "localhost", "::1":
		return true
	default:
		return false
	}
}
