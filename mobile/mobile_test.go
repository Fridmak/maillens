package mobile

import (
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/config"
)

// startTestApp boots MailLens in a temporary directory and stops it when the
// test ends.
func startTestApp(t *testing.T) *App {
	t.Helper()
	instance, err := Start(t.TempDir())
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(instance.Stop)
	return instance
}

// get performs one request and returns the response body.
func get(t *testing.T, client *http.Client, target string, header map[string]string) (*http.Response, string) {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	for name, value := range header {
		request.Header.Set(name, value)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return response, string(body)
}

func TestStartCreatesConfigAndServes(t *testing.T) {
	dir := t.TempDir()
	instance, err := Start(dir)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer instance.Stop()

	if instance.URL() == "" || instance.Token() == "" {
		t.Fatalf("url=%q token=%q", instance.URL(), instance.Token())
	}
	if instance.Port() <= 0 {
		t.Fatalf("port=%d", instance.Port())
	}
	parsed, err := url.Parse(instance.URL())
	if err != nil || parsed.Hostname() != "127.0.0.1" {
		t.Fatalf("url=%q err=%v", instance.URL(), err)
	}
	cfg, err := config.Load(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if cfg.Email != "" {
		t.Fatalf("fresh config has email %q", cfg.Email)
	}
}

func TestServerRejectsRequestsWithoutToken(t *testing.T) {
	instance := startTestApp(t)
	client := &http.Client{Timeout: 5 * time.Second}

	response, _ := get(t, client, instance.URL()+"health", nil)
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("status=%d", response.StatusCode)
	}
	response, _ = get(t, client, instance.URL()+"health", map[string]string{"X-Maillens-Token": "wrong"})
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong token status=%d", response.StatusCode)
	}
}

func TestBootstrapTokenSetsSessionCookie(t *testing.T) {
	instance := startTestApp(t)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 5 * time.Second, Jar: jar}

	response, body := get(t, client, instance.URL()+"health", map[string]string{"X-Maillens-Token": instance.Token()})
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%q", response.StatusCode, body)
	}
	cookies := jar.Cookies(mustURL(t, instance.URL()))
	found := false
	for _, cookie := range cookies {
		if cookie.Name == "maillens_session" && cookie.Value == instance.Token() {
			found = true
		}
	}
	if !found {
		t.Fatalf("session cookie not stored: %v", cookies)
	}

	// The next request works without the bootstrap header.
	response, body = get(t, client, instance.URL()+"health", nil)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("cookie request status=%d body=%q", response.StatusCode, body)
	}
}

func TestStartRejectsEmptyDir(t *testing.T) {
	if _, err := Start("   "); err == nil {
		t.Fatal("expected error for empty data dir")
	}
}

func TestLoadLocation(t *testing.T) {
	yekaterinburg := loadLocation("Asia/Yekaterinburg", 0)
	if yekaterinburg.String() != "Asia/Yekaterinburg" {
		t.Fatalf("zone=%q", yekaterinburg.String())
	}
	if _, offset := time.Date(2026, 7, 1, 12, 0, 0, 0, yekaterinburg).Zone(); offset != 5*3600 {
		t.Fatalf("offset=%d", offset)
	}
	fixed := loadLocation("GMT+05:00", 0)
	if _, offset := time.Date(2026, 7, 1, 12, 0, 0, 0, fixed).Zone(); offset != 5*3600 {
		t.Fatalf("fixed offset=%d", offset)
	}
	if loadLocation("Not/AZone", 0) != time.UTC {
		t.Fatal("unknown zone must fall back to UTC")
	}
	fallback := loadLocation("Not/AZone", 330)
	if _, offset := time.Date(2026, 7, 1, 12, 0, 0, 0, fallback).Zone(); offset != 330*60 {
		t.Fatalf("fallback offset=%d", offset)
	}
	if loadLocation("  ", 0) != time.UTC {
		t.Fatal("empty zone must fall back to UTC")
	}
}

func TestStartInUsesTimeZone(t *testing.T) {
	instance, err := StartIn(t.TempDir(), "Asia/Yekaterinburg")
	if err != nil {
		t.Fatalf("StartIn: %v", err)
	}
	defer instance.Stop()
	if instance.URL() == "" {
		t.Fatal("empty URL")
	}
}

func TestStartRemovesStaleLock(t *testing.T) {
	dir := t.TempDir()
	lock := filepath.Join(dir, "run.lock")
	if err := os.WriteFile(lock, []byte("123"), 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(lock, past, past); err != nil {
		t.Fatal(err)
	}
	instance, err := Start(dir)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer instance.Stop()
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Fatalf("stale lock still exists: %v", err)
	}
}

func TestStartRemovesAccountLocks(t *testing.T) {
	dir := t.TempDir()
	accountDir := filepath.Join(dir, "accounts", "acc-1")
	if err := os.MkdirAll(accountDir, 0o700); err != nil {
		t.Fatal(err)
	}
	accountLock := filepath.Join(accountDir, "run.lock")
	rootLock := filepath.Join(dir, "run.lock")
	for _, path := range []string{accountLock, rootLock} {
		if err := os.WriteFile(path, []byte("123"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// The locks are fresh: only an unconditional startup cleanup removes them.
	instance, err := Start(dir)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer instance.Stop()
	for _, path := range []string{accountLock, rootLock} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("lock %s still exists: %v", path, err)
		}
	}
}

func TestStopIsIdempotentAndClosesListener(t *testing.T) {
	instance := startTestApp(t)
	instance.Stop()
	instance.Stop()

	client := &http.Client{Timeout: 2 * time.Second}
	request, err := http.NewRequest(http.MethodGet, instance.URL()+"health", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Maillens-Token", instance.Token())
	if response, err := client.Do(request); err == nil {
		response.Body.Close()
		t.Fatalf("listener still answers: %d", response.StatusCode)
	}
}

func TestStartUsesExistingConfig(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default()
	cfg.Email = "user@example.com"
	cfg.MaxEmails = 3
	if err := config.Save(filepath.Join(dir, "config.json"), cfg); err != nil {
		t.Fatal(err)
	}
	// The password file is intentionally absent: lenient startup still works.
	instance, err := Start(dir)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer instance.Stop()
	accounts := instance.application.Config().Accounts
	if len(accounts) != 1 || accounts[0].Email != cfg.Email {
		t.Fatalf("accounts=%+v", accounts)
	}
	if _, err := os.Stat(filepath.Join(dir, "accounts", accounts[0].ID, "maillens.db")); err != nil {
		t.Fatalf("journal: %v", err)
	}
}

// recordingNotifier captures the notifications sent to Java.
type recordingNotifier struct {
	titles []string
	bodies []string
	urls   []string
}

// Notify records one call.
func (r *recordingNotifier) Notify(title, body, url string) {
	r.titles = append(r.titles, title)
	r.bodies = append(r.bodies, body)
	r.urls = append(r.urls, url)
}

func TestAndroidNotifierForwards(t *testing.T) {
	recorder := &recordingNotifier{}
	notifier := androidNotifier{notifier: recorder}
	if err := notifier.Notify("title", "body", "https://example.com/"); err != nil {
		t.Fatalf("Notify: %v", err)
	}
	if len(recorder.titles) != 1 || recorder.titles[0] != "title" ||
		recorder.bodies[0] != "body" || recorder.urls[0] != "https://example.com/" {
		t.Fatalf("recorded = %#v", recorder)
	}
}

func TestAndroidNotifierWithoutCallback(t *testing.T) {
	var notifier androidNotifier
	if err := notifier.Notify("title", "body", ""); err != nil {
		t.Fatalf("Notify: %v", err)
	}
}

// fakeCipher is a deterministic SecretCipher for the adapter tests. It is a
// test double only: production always binds the Android Keystore class.
type fakeCipher struct {
	err error
}

// Seal implements SecretCipher.
func (f fakeCipher) Seal(plaintext []byte) ([]byte, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make([]byte, len(plaintext))
	for index, value := range plaintext {
		out[index] = value ^ 0x5a
	}
	return out, nil
}

// Open implements SecretCipher.
func (f fakeCipher) Open(ciphertext []byte) ([]byte, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make([]byte, len(ciphertext))
	for index, value := range ciphertext {
		out[index] = value ^ 0x5a
	}
	return out, nil
}

func TestCipherBoxRoundTrip(t *testing.T) {
	box := cipherBox{cipher: fakeCipher{}}
	sealed, err := box.Seal([]byte("secret"))
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	opened, err := box.Open(sealed)
	if err != nil || string(opened) != "secret" {
		t.Fatalf("open = %q, %v", opened, err)
	}
}

func TestCipherBoxErrors(t *testing.T) {
	if _, err := (cipherBox{}).Seal([]byte("x")); err == nil {
		t.Fatal("a nil cipher sealed a value")
	}
	if _, err := (cipherBox{}).Open([]byte("x")); err == nil {
		t.Fatal("a nil cipher opened a value")
	}
	broken := cipherBox{cipher: fakeCipher{err: errors.New("keystore locked")}}
	if _, err := broken.Seal([]byte("x")); err == nil {
		t.Fatal("a broken cipher sealed a value")
	}
	if _, err := broken.Open([]byte("x")); err == nil {
		t.Fatal("a broken cipher opened a value")
	}
	if secretBoxForCipher(nil) != nil {
		t.Fatal("a nil cipher must not produce a box")
	}
}

func TestStartVersionedUsesExternalCipher(t *testing.T) {
	instance, err := StartVersioned(t.TempDir(), "UTC", 0, nil, fakeCipher{}, "1.0")
	if err != nil {
		t.Fatalf("StartVersioned: %v", err)
	}
	defer instance.Stop()
	if instance.URL() == "" {
		t.Fatal("empty URL")
	}
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}
