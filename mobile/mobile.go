// Package mobile exposes the MailLens server to the Android app.
//
// gomobile bind turns Start into a Java entry point. The returned App carries
// the loopback URL, the bootstrap token and the lifecycle methods; the Android
// WebView opens URL with the token header and keeps the resulting session
// cookie for the asset and API requests.
package mobile

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	// Android may not ship the IANA database, so embed it for LoadLocation.
	_ "time/tzdata"

	"github.com/Fridmak/maillens/internal/app"
	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/httpapi"
	"github.com/Fridmak/maillens/internal/notify"
	"github.com/Fridmak/maillens/internal/schedule"
	"github.com/Fridmak/maillens/internal/secretbox"
)

// Notifier receives user-facing notifications from background runs.
//
// The Android app implements this interface and turns every call into a
// system notification. gomobile bind generates the Java interface and the
// proxy that carries the call back into Java.
type Notifier interface {
	// Notify shows one notification with a title, a body and an optional
	// http(s) URL to open.
	Notify(title, body, url string)
}

// SecretCipher seals and opens one secret at a time with Android Keystore.
//
// The Java app implements this interface; gomobile bind generates the proxy.
// Go never reaches the Keystore directly, so the key stays non-exportable in
// the Android security hardware. Seal returns a fresh ciphertext and Open
// returns a fresh plaintext; both must fail instead of returning partial data.
type SecretCipher interface {
	// Seal encrypts plaintext.
	Seal(plaintext []byte) ([]byte, error)
	// Open decrypts a value produced by Seal.
	Open(ciphertext []byte) ([]byte, error)
}

// errExternalCipher is returned when Android starts without a Java cipher.
var errExternalCipher = errors.New("mobile: external cipher required")

// stopWaitTimeout bounds how long a new instance waits for the previous
// App.Stop before it reports a startup error instead of hanging.
const stopWaitTimeout = 15 * time.Second

// liveInstances reserves the single mobile server slot in this process.
//
// Android restarts the service in the same Go runtime. Starting a second
// server while the previous one is still winding down would open two SQLite
// journals and let the new instance delete the run lock of the old digest, so
// StartVersioned waits for Stop to finish before it touches the data dir.
var liveInstances struct {
	mu   sync.Mutex
	busy bool
	done chan struct{}
}

// claimInstance reserves the single mobile server slot, waiting for an
// in-flight Stop to complete.
//
// It returns an error only when the previous instance does not stop within
// stopWaitTimeout; a caller that leaks an App without Stop therefore cannot
// block startup forever.
func claimInstance() error {
	timer := time.NewTimer(stopWaitTimeout)
	defer timer.Stop()
	for {
		liveInstances.mu.Lock()
		if !liveInstances.busy {
			liveInstances.busy = true
			liveInstances.done = make(chan struct{})
			liveInstances.mu.Unlock()
			return nil
		}
		done := liveInstances.done
		liveInstances.mu.Unlock()
		select {
		case <-done:
		case <-timer.C:
			return errors.New("mobile: previous instance did not stop")
		}
	}
}

// releaseInstance frees the slot after Stop has closed the server.
func releaseInstance() {
	liveInstances.mu.Lock()
	defer liveInstances.mu.Unlock()
	if !liveInstances.busy {
		return
	}
	liveInstances.busy = false
	close(liveInstances.done)
	liveInstances.done = nil
}

// cipherBox adapts the bound Java cipher to secretbox.Box.
type cipherBox struct {
	cipher SecretCipher
}

// Seal forwards one plaintext to the Java cipher.
func (b cipherBox) Seal(plaintext []byte) ([]byte, error) {
	if b.cipher == nil {
		return nil, errExternalCipher
	}
	sealed, err := b.cipher.Seal(plaintext)
	if err != nil {
		return nil, fmt.Errorf("mobile: seal secret: %w", err)
	}
	if len(sealed) == 0 {
		return nil, errors.New("mobile: cipher returned empty ciphertext")
	}
	return sealed, nil
}

// Open forwards one ciphertext to the Java cipher.
func (b cipherBox) Open(ciphertext []byte) ([]byte, error) {
	if b.cipher == nil {
		return nil, errExternalCipher
	}
	opened, err := b.cipher.Open(ciphertext)
	if err != nil {
		return nil, fmt.Errorf("mobile: open secret: %w", err)
	}
	return opened, nil
}

// secretBoxForCipher returns the adapter for a Java cipher.
//
// A nil cipher yields nil so the platform default applies: DPAPI on the
// Windows test host and the explicit "external cipher required" error on
// Android. The mobile entry point never substitutes a fake box in production.
func secretBoxForCipher(cipher SecretCipher) secretbox.Box {
	if cipher == nil {
		return nil
	}
	return cipherBox{cipher: cipher}
}

// App is a running MailLens instance bound to the Android application.
type App struct {
	application  *app.App
	server       *httpapi.Server
	listener     net.Listener
	url          string
	token        string
	stop         chan struct{}
	stopOnce     sync.Once
	scheduleDone chan struct{}
	serveDone    chan struct{}
	mu           sync.Mutex
	closed       bool
	registered   bool
}

// Start boots MailLens from dataDir and serves it on an ephemeral loopback
// port.
//
// The directory is created when missing. A missing config.json is replaced by
// defaults; the server still starts when the account is not filled in yet, so
// the WebView can show the settings page. The Android app passes
// Context.getFilesDir(). The returned App must be stopped to release the
// journal and the listener.
func Start(dataDir string) (*App, error) {
	return StartAt(dataDir, "", 0)
}

// StartIn boots MailLens with the given IANA time zone.
//
// Android reports Go's time.Local as UTC, so the clock is pinned to the
// phone's zone; otherwise "today" and "yesterday" labels shift by the device
// offset. An empty or unknown zone falls back to UTC.
func StartIn(dataDir, timeZone string) (*App, error) {
	return StartAt(dataDir, timeZone, 0)
}

// StartAt boots MailLens with a time zone and a fallback UTC offset in
// minutes.
//
// Android may hide its packed tzdata from the Go runtime, so the Java side
// passes the current offset as a fallback. The IANA zone still wins when it
// loads, because it carries daylight saving rules.
func StartAt(dataDir, timeZone string, offsetMinutes int) (*App, error) {
	return StartWithNotifier(dataDir, timeZone, offsetMinutes, nil)
}

// StartWithNotifier boots MailLens like StartAt and sends run notifications
// to the Java notifier.
//
// A nil notifier discards notifications. The notifier may be called from a Go
// background goroutine, so the Java implementation must be safe to call off
// the UI thread.
func StartWithNotifier(dataDir, timeZone string, offsetMinutes int, notifier Notifier) (*App, error) {
	return StartVersioned(dataDir, timeZone, offsetMinutes, notifier, nil, "1.0")
}

// StartVersioned boots MailLens with the Android version name reported by
// /health.
//
// The Java side passes BuildConfig.VERSION_NAME, so the health payload names
// the installed APK rather than a hard-coded placeholder. An empty version
// falls back to "1.0".
//
// cipher is the Android Keystore implementation. A nil cipher is accepted only
// by non-Android hosts (the Go tests); on Android app.Build fails with
// "external cipher required" instead of falling back to plaintext.
//
// Only one instance may run per process. A second call waits for the previous
// Stop and then opens a fresh server, so a quick stop-to-start cycle cannot run
// two servers or delete the lock of the digest that is still winding down.
func StartVersioned(dataDir, timeZone string, offsetMinutes int, notifier Notifier, cipher SecretCipher, version string) (*App, error) {
	if err := claimInstance(); err != nil {
		return nil, err
	}
	instance, err := startVersioned(dataDir, timeZone, offsetMinutes, notifier, cipher, version)
	if err != nil {
		releaseInstance()
		return nil, err
	}
	instance.registered = true
	return instance, nil
}

// startVersioned builds the server after the single-instance slot is claimed.
func startVersioned(dataDir, timeZone string, offsetMinutes int, notifier Notifier, cipher SecretCipher, version string) (*App, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("mobile: data dir is empty")
	}
	absolute, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("mobile: resolve data dir: %w", err)
	}
	if err := os.MkdirAll(absolute, 0o700); err != nil {
		return nil, fmt.Errorf("mobile: create data dir: %w", err)
	}
	cfgPath := filepath.Join(absolute, "config.json")
	if _, err := os.Stat(cfgPath); errors.Is(err, os.ErrNotExist) {
		if err := config.Save(cfgPath, config.Default()); err != nil {
			return nil, fmt.Errorf("mobile: create config: %w", err)
		}
	} else if err != nil {
		return nil, fmt.Errorf("mobile: stat config: %w", err)
	}

	// Android kills the process without a graceful shutdown. The app owns its
	// private data dir, so a leftover lock is always from a dead process.
	if err := removeRunLocks(absolute); err != nil {
		return nil, err
	}

	location := loadLocation(timeZone, offsetMinutes)
	clock := func() time.Time { return time.Now().In(location) }
	options := []app.Option{
		app.WithLenientConfig(),
		app.WithNotifier(androidNotifier{notifier: notifier}),
		app.WithClock(clock),
		app.WithLocation(location),
		app.WithVersion(version),
	}
	if box := secretBoxForCipher(cipher); box != nil {
		options = append(options, app.WithSecretBox(box))
	}
	application, err := app.Build(cfgPath, options...)
	if err != nil {
		return nil, err
	}
	server := application.NewServer()
	token, err := newToken()
	if err != nil {
		_ = application.Close()
		return nil, err
	}
	server.SetToken(token)
	listener, err := server.Listen(0)
	if err != nil {
		_ = application.Close()
		return nil, err
	}
	port := server.Port()
	application.SetPort(port)

	instance := &App{
		application:  application,
		server:       server,
		listener:     listener,
		url:          fmt.Sprintf("http://127.0.0.1:%d/", port),
		token:        token,
		stop:         make(chan struct{}),
		scheduleDone: make(chan struct{}),
		serveDone:    make(chan struct{}),
	}
	go func() {
		defer close(instance.serveDone)
		if serveErr := server.Serve(listener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			application.Log("mobile server: " + serveErr.Error())
		}
	}()

	// Run once when at least one mailbox is already configured. The startup
	// pass claims the busy flag synchronously, so the periodic loop that starts
	// below cannot begin a second digest in parallel. An incomplete active
	// setup must not block another ready mailbox; the all-account pass handles
	// every due account.
	if instance.configured() && application.Config().MinIntervalMinutes > 0 {
		if err := application.RunStartup(); err != nil && !errors.Is(err, httpapi.ErrBusy) {
			application.Log("mobile startup run: " + err.Error())
		}
	}
	go instance.schedule()
	return instance, nil
}

// removeRunLocks deletes run locks left by a killed Android process.
//
// A run lock lives next to its account journal (accounts/<id>/run.lock); the
// root run.lock is kept for older layouts. The caller holds the single-instance
// slot and StartVersioned runs only after the previous App.Stop has returned,
// so no digest can still own these files: every lock found here is from a dead
// process and must not block the fresh instance. A lock that cannot be removed
// fails startup instead of leaving the app permanently busy.
func removeRunLocks(dataDir string) error {
	root := filepath.Join(dataDir, "run.lock")
	if err := os.Remove(root); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("mobile: remove run lock %s: %w", root, err)
	}
	accountLocks, err := filepath.Glob(filepath.Join(dataDir, "accounts", "*", "run.lock"))
	if err != nil {
		return fmt.Errorf("mobile: find account run locks: %w", err)
	}
	for _, path := range accountLocks {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("mobile: remove run lock %s: %w", path, err)
		}
	}
	return nil
}

// configured reports whether at least one enabled mailbox can run.
//
// The active profile may be incomplete while another mailbox is ready, so the
// background loop must not be disabled by the selected account alone.
func (a *App) configured() bool {
	if a.application == nil {
		return false
	}
	cfg := a.application.Config()
	if cfg.Validate() != nil {
		return false
	}
	return a.application.AnyAccountReady()
}

// schedule starts a digest run when the configured interval has elapsed.
//
// The shared loop asks the app how long is left until the next run, so a two
// minute interval is honoured instead of waiting for a fixed tick. Settings
// changes and finished runs wake it through the app channel, and a missing
// configuration keeps it idle until the user fills the settings page.
func (a *App) schedule() {
	defer close(a.scheduleDone)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-a.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	schedule.Loop(ctx, scheduledApp{app: a})
}

// scheduledApp adapts the mobile instance to schedule.Controller.
type scheduledApp struct {
	app *App
}

// Due reports whether a run can start with the current configuration.
func (s scheduledApp) Due() bool {
	return s.app.configured() && s.app.application.Due()
}

// NextRunDelay reports the wait before the next check.
//
// An unconfigured instance retries in thirty seconds: saving the settings
// also wakes the loop, and the short delay covers a password file that was
// fixed outside the app.
func (s scheduledApp) NextRunDelay() time.Duration {
	if !s.app.configured() {
		return 30 * time.Second
	}
	return s.app.application.NextRunDelay()
}

// WakeCh forwards the application wake-ups.
func (s scheduledApp) WakeCh() <-chan struct{} {
	return s.app.application.WakeCh()
}

// Run checks every enabled mailbox that is due.
//
// It uses the same all-account pass as the desktop scheduler. The previous
// RunAsync call only ran the selected mailbox, while Due and NextRunDelay
// already considered every enabled account.
func (s scheduledApp) Run() error {
	if err := s.app.application.Run(); err != nil && !errors.Is(err, httpapi.ErrBusy) {
		s.app.application.Log("mobile periodic run: " + err.Error())
		return err
	}
	return nil
}

// androidNotifier adapts the bound Java callback to the app notifier.
type androidNotifier struct {
	notifier Notifier
}

// Notify forwards one notification to Java. A missing callback is a no-op.
func (n androidNotifier) Notify(title, message, url string) error {
	if n.notifier != nil {
		n.notifier.Notify(title, message, url)
	}
	return nil
}

var _ notify.Notifier = androidNotifier{}

// URL returns the loopback address of the UI, with a trailing slash.
func (a *App) URL() string { return a.url }

// Token returns the one-time session token the WebView sends in the
// X-Maillens-Token header on its first load.
func (a *App) Token() string { return a.token }

// Port returns the ephemeral loopback port.
func (a *App) Port() int {
	if a.listener == nil {
		return 0
	}
	if addr, ok := a.listener.Addr().(*net.TCPAddr); ok {
		return addr.Port
	}
	return 0
}

// Stop cancels the current digest, closes the listener and the journal.
// Calling it twice is safe.
//
// Cancelling the run context happens before the scheduler is awaited: a digest
// blocked on IMAP or the model would otherwise keep the service stopping until
// its thirty-minute timeout. Close still waits for the cancelled run to finish
// before SQLite and the Keystore are released.
func (a *App) Stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return
	}
	a.closed = true
	if a.registered {
		a.registered = false
		defer releaseInstance()
	}
	a.stopOnce.Do(func() {
		if a.stop != nil {
			close(a.stop)
		}
	})
	if a.application != nil {
		a.application.CancelRuns()
	}
	if a.scheduleDone != nil {
		<-a.scheduleDone
	}
	if a.server != nil {
		_ = a.server.Close()
	}
	if a.listener != nil {
		_ = a.listener.Close()
	}
	if a.serveDone != nil {
		<-a.serveDone
	}
	if a.application != nil {
		_ = a.application.Close()
	}
}

// newToken returns 128 bits of randomness as the session secret.
func newToken() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("mobile: generate token: %w", err)
	}
	return hex.EncodeToString(buf[:]), nil
}

// loadLocation resolves an IANA zone or a fixed GMT offset reported by
// Android. Unknown values fall back to the Java offset, then to UTC.
func loadLocation(name string, offsetMinutes int) *time.Location {
	name = strings.TrimSpace(name)
	if name == "" || strings.EqualFold(name, "local") {
		return time.UTC
	}
	if location, err := time.LoadLocation(name); err == nil {
		return location
	}
	for _, prefix := range []string{"GMT", "UTC"} {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		offset := strings.TrimSpace(strings.TrimPrefix(name, prefix))
		if parsed, err := time.Parse("-07:00", offset); err == nil {
			_, seconds := parsed.Zone()
			return time.FixedZone(name, seconds)
		}
	}
	if offsetMinutes != 0 {
		return time.FixedZone(name, offsetMinutes*60)
	}
	return time.UTC
}
