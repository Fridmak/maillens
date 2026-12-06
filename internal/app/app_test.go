package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/digest"
	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/httpapi"
	"github.com/Fridmak/maillens/internal/llm"
)

type fakeMailbox struct {
	uids     []string
	messages map[string]domain.Message
}

func (f *fakeMailbox) SelectINBOX(context.Context) (string, error) { return "1", nil }
func (f *fakeMailbox) SearchUnseenSince(context.Context, time.Time) ([]string, error) {
	return f.uids, nil
}
func (f *fakeMailbox) Fetch(_ context.Context, uid string) (domain.Message, error) {
	return f.messages[uid], nil
}
func (f *fakeMailbox) Close() error { return nil }

type fakeModel struct{ err error }

func (f fakeModel) Complete(context.Context, string) (digest.Completion, error) {
	if f.err != nil {
		return digest.Completion{}, f.err
	}
	return digest.Completion{Content: "ok", Tokens: 3}, nil
}

type fakeNotifier struct{ calls int }

func (f *fakeNotifier) Notify(string, string, string) error {
	f.calls++
	return nil
}

func fakeParse(_ string, messages []domain.Message) ([]domain.Item, error) {
	items := make([]domain.Item, 0, len(messages))
	for index, message := range messages {
		items = append(items, domain.Item{
			Index: index + 1, UID: message.UID, MessageID: message.MessageID,
			Subject: message.Subject, From: message.From, Date: message.DateRaw,
			Importance: domain.ImportanceHigh, Category: domain.CategoryQuestion,
			Summary: "суть", Link: message.Link,
		})
	}
	return items, nil
}

func fakeLocal(messages []domain.Message) []domain.Item {
	items, _ := fakeParse("", messages)
	return items
}

type fixture struct {
	app      *App
	cfgPath  string
	dir      string
	now      *time.Time
	mailbox  *fakeMailbox
	notifier *fakeNotifier
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	passwordPath := filepath.Join(dir, "password")
	if err := os.WriteFile(passwordPath, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(dir, "key")
	if err := os.WriteFile(keyPath, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	cfg.Email = "user@example.com"
	cfg.PasswordFile = passwordPath
	cfg.LLM.APIKeyFile = keyPath
	cfg.LLM.APIKeyEnv = "MAILDIGEST_TEST_MISSING"
	cfgPath := filepath.Join(dir, "config.json")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	mailbox := &fakeMailbox{
		uids: []string{"u1"},
		messages: map[string]domain.Message{
			"u1": {
				UID: "u1", MessageID: "<m1@example.com>", From: "HR <hr@example.com>",
				Subject: "Приглашение", DateRaw: "Fri, 05 Dec 2026 10:00:00 +0500",
				Date: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC),
				Body: "Приглашаем вас на собеседование.", Link: "https://mail.google.com/x",
			},
		},
	}
	notifier := &fakeNotifier{}
	now := time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC)
	nowValue := &now

	application, err := Build(cfgPath,
		WithDialMailbox(func(context.Context) (digest.Mailbox, error) { return mailbox, nil }),
		WithModel(fakeModel{}),
		WithNotifier(notifier),
		WithClock(func() time.Time { return *nowValue }),
		WithParseItems(fakeParse),
		WithLocalClassifier(fakeLocal),
	)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	f := &fixture{app: application, cfgPath: cfgPath, dir: dir, now: nowValue, mailbox: mailbox, notifier: notifier}
	t.Cleanup(func() { _ = application.Close() })
	return f
}

func TestBuildRejectsInvalidConfig(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg := config.Default()
	cfg.Email = ""
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(cfgPath); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestRunOnceAndInterval(t *testing.T) {
	f := newFixture(t)
	result, err := f.app.RunOnce(context.Background(), false, false)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(result.Items) != 1 {
		t.Fatalf("items=%d", len(result.Items))
	}
	if _, err := os.Stat(f.app.Paths().DigestJSON); err != nil {
		t.Fatalf("digest: %v", err)
	}
	count, countErr := f.app.activeRuntime().journal.Count(context.Background())
	if countErr != nil || count != 1 {
		t.Fatalf("journal: %v entries=%d", countErr, count)
	}
	if validity, _ := f.app.activeRuntime().journal.UIDValidity(context.Background()); validity != "1" {
		t.Fatalf("uidvalidity=%q", validity)
	}
	if _, err := f.app.RunOnce(context.Background(), false, false); !errors.Is(err, ErrTooSoon) {
		t.Fatalf("expected ErrTooSoon, got %v", err)
	}
	*f.now = f.now.Add(5 * time.Hour)
	if _, err := f.app.RunOnce(context.Background(), false, false); err != nil {
		t.Fatalf("run after interval: %v", err)
	}
}

func TestSchedulerFollowsConfiguredInterval(t *testing.T) {
	f := newFixture(t)
	cfg := f.app.Config()
	cfg.MinIntervalMinutes = 2
	if err := f.app.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}

	if !f.app.Due() {
		t.Fatal("expected a run when nothing has run yet")
	}
	if _, err := f.app.RunOnce(context.Background(), false, false); err != nil {
		t.Fatalf("run: %v", err)
	}
	if f.app.Due() {
		t.Fatal("run repeated inside the interval")
	}
	if delay := f.app.NextRunDelay(); delay <= time.Minute || delay > 2*time.Minute {
		t.Fatalf("delay=%v, want up to two minutes", delay)
	}

	*f.now = f.now.Add(90 * time.Second)
	if f.app.Due() {
		t.Fatal("run started before two minutes")
	}

	*f.now = f.now.Add(40 * time.Second)
	if !f.app.Due() {
		t.Fatal("run did not become due after two minutes")
	}
	if delay := f.app.NextRunDelay(); delay != 0 {
		t.Fatalf("delay=%v, want 0", delay)
	}

	// A run that finds no new mail must still count as an attempt, otherwise
	// the scheduler would consider itself permanently overdue.
	if _, err := f.app.RunOnce(context.Background(), false, false); err != nil {
		t.Fatalf("empty run: %v", err)
	}
	if f.app.Due() {
		t.Fatal("empty run left the scheduler due")
	}
	if delay := f.app.NextRunDelay(); delay <= time.Minute {
		t.Fatalf("delay=%v after an empty run", delay)
	}
}

func TestSchedulerBacksOffAfterFailure(t *testing.T) {
	f := newFixture(t)
	cfg := f.app.Config()
	cfg.MinIntervalMinutes = 2
	if err := f.app.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}

	_ = f.app.activeRuntime().runState.Failure(errors.New("test failure"))
	if f.app.Due() {
		t.Fatal("run repeated right after a failure")
	}
	if delay := f.app.NextRunDelay(); delay < 4*time.Minute {
		t.Fatalf("delay=%v, want the failure backoff", delay)
	}

	*f.now = f.now.Add(6 * time.Minute)
	if !f.app.Due() {
		t.Fatal("no retry after the failure backoff")
	}
	_ = f.app.activeRuntime().runState.Success()
}

func TestSaveConfigWakesScheduler(t *testing.T) {
	f := newFixture(t)
	select {
	case <-f.app.WakeCh():
		t.Fatal("unexpected wake before saving")
	default:
	}
	if err := f.app.SaveConfig(f.app.Config()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-f.app.WakeCh():
	default:
		t.Fatal("saving the config did not wake the scheduler")
	}
}

func TestRunOnceBusy(t *testing.T) {
	f := newFixture(t)
	lock := f.app.activeRuntime().lockPath
	if err := os.WriteFile(lock, []byte("123"), 0o600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(lock)
	if _, err := f.app.RunOnce(context.Background(), false, true); !errors.Is(err, httpapi.ErrBusy) {
		t.Fatalf("expected ErrBusy, got %v", err)
	}
}

func TestDigestAppliesCutoff(t *testing.T) {
	f := newFixture(t)
	d := domain.Digest{
		Generated: "2026-12-05T18:00:00Z", Revision: 1, Total: 2,
		Note: "Показаны только письма с 2026-12-05.",
		Items: []domain.Item{
			{Index: 1, Subject: "old", Date: "Wed, 02 Dec 2026 10:00:00 +0500"},
			{Index: 2, Subject: "new", Date: "Fri, 05 Dec 2026 10:00:00 +0500"},
		},
	}
	payload, _ := json.Marshal(d)
	if err := os.MkdirAll(filepath.Dir(f.app.Paths().DigestJSON), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.app.Paths().DigestJSON, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := f.app.Config()
	cfg.CutoffDate = "2026-12-05"
	if err := f.app.SaveConfig(cfg); err != nil {
		t.Fatalf("save config: %v", err)
	}
	loaded, err := f.app.Digest()
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	if loaded.Total != 1 || loaded.Items[0].Subject != "new" {
		t.Fatalf("cutoff not applied: %+v", loaded.Items)
	}
	if loaded.Cutoff != "2026-12-05" {
		t.Fatalf("digest cutoff=%q, want the saved value", loaded.Cutoff)
	}
	if !strings.Contains(loaded.Note, "только письма") {
		t.Fatalf("note=%q", loaded.Note)
	}

	cfg.CutoffDate = "2026-12-04"
	if err := f.app.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	changed, err := f.app.Digest()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(changed.Note, "2026-12-05") || !strings.Contains(changed.Note, "2026-12-04") {
		t.Fatalf("note did not follow the new cutoff: %q", changed.Note)
	}

	cfg.CutoffDate = "2027-01-01"
	if err := f.app.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	empty, err := f.app.Digest()
	if err != nil {
		t.Fatal(err)
	}
	if empty.Total != 0 || !strings.Contains(empty.Note, "Писем с") {
		t.Fatalf("empty cutoff: total=%d note=%q", empty.Total, empty.Note)
	}
	if empty.Cutoff != "2027-01-01" {
		t.Fatalf("empty cutoff=%q, want the saved value", empty.Cutoff)
	}

	cfg.CutoffDate = ""
	if err := f.app.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	unfiltered, err := f.app.Digest()
	if err != nil {
		t.Fatal(err)
	}
	if unfiltered.Cutoff != "" || unfiltered.Total != 2 {
		t.Fatalf("cleared cutoff: cutoff=%q total=%d", unfiltered.Cutoff, unfiltered.Total)
	}
	if strings.Contains(unfiltered.Note, "точкой отсчёта") ||
		strings.Contains(unfiltered.Note, "Показаны только письма") {
		t.Fatalf("stale cutoff note=%q", unfiltered.Note)
	}
}

func TestMarkReadThroughApp(t *testing.T) {
	f := newFixture(t)
	d := domain.Digest{
		Generated: "2026-12-05T18:00:00Z", Revision: 1, Total: 1,
		Items: []domain.Item{{
			Index: 1, UID: "42", MessageID: "<m42@x>", Subject: "Письмо",
			Importance: domain.ImportanceHigh, Category: domain.CategoryQuestion,
			Summary: "суть", Date: "Fri, 05 Dec 2026 10:00:00 +0500",
		}},
	}
	payload, _ := json.Marshal(d)
	if err := os.MkdirAll(filepath.Dir(f.app.Paths().DigestJSON), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.app.Paths().DigestJSON, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.MarkRead("42"); err != nil {
		t.Fatalf("mark: %v", err)
	}
	second, err := f.app.MarkRead("42")
	if err != nil || second.Already == 0 {
		t.Fatalf("second mark: %+v err=%v", second, err)
	}
	if _, err := f.app.MarkRead("404"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected not found, got %v", err)
	}
}

func TestDigestURLForAccount(t *testing.T) {
	application := &App{digestURL: "http://127.0.0.1:47821/"}
	if got := application.digestURLFor("acc-test"); got != "http://127.0.0.1:47821/open/acc-test" {
		t.Fatalf("account url = %q", got)
	}
	if got := application.digestURLFor(""); got != "http://127.0.0.1:47821/" {
		t.Fatalf("base url = %q", got)
	}
	if got := application.digestURLFor("a/b"); got != "http://127.0.0.1:47821/open/a%2Fb" {
		t.Fatalf("escaped account url = %q", got)
	}
}

func TestFailureTitleNamesMailbox(t *testing.T) {
	if got := failureTitle("user@example.com"); got != "Ошибка сбора: user@example.com" {
		t.Fatalf("title = %q", got)
	}
	if got := failureTitle(""); got != "MailLens: ошибка сбора" {
		t.Fatalf("fallback = %q", got)
	}
}

func TestSelfcheck(t *testing.T) {
	f := newFixture(t)
	startup := filepath.Join(f.dir, "Startup")
	if err := os.MkdirAll(startup, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("APPDATA", f.dir)
	if err := os.MkdirAll(filepath.Join(f.dir, "Microsoft", "Windows", "Start Menu", "Programs", "Startup"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.dir, "Microsoft", "Windows", "Start Menu", "Programs", "Startup", "MailLens.lnk"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.RunOnce(context.Background(), false, true); err != nil {
		t.Fatalf("run: %v", err)
	}
	checks := f.app.Selfcheck(context.Background(), false)
	if len(checks) < 9 {
		t.Fatalf("checks=%d", len(checks))
	}
	found := map[string]bool{}
	for _, check := range checks {
		found[check.Name] = check.OK
	}
	for _, name := range []string{"config.json", "Почты", "Пароль", "IMAP", "Ключ API", "Промпт", "Активный аккаунт", "Дайджест", "Журнал SQLite", "Запись в output"} {
		ok, exists := found[name]
		if !exists {
			t.Fatalf("missing check %q", name)
		}
		if !ok {
			t.Fatalf("check %q failed", name)
		}
	}
}

func TestImportLegacyState(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default()
	cfg.Email = "user@example.com"
	cfgPath := filepath.Join(dir, "config.json")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	statePayload := `{"uidvalidity":"9","seen":[{"uid":"legacy","message_id":"<legacy@x>","subject":"Из JSON","date":"Fri, 05 Dec 2026 10:00:00 +0500","importance":"высокая","category":"вопрос","processed":"2026-12-05T19:00:00Z"}]}`
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(statePayload), 0o600); err != nil {
		t.Fatal(err)
	}
	application, err := Build(cfgPath)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer application.Close()

	count, err := application.activeRuntime().journal.Count(context.Background())
	if err != nil || count != 1 {
		t.Fatalf("journal count=%d err=%v", count, err)
	}
	if validity, _ := application.activeRuntime().journal.UIDValidity(context.Background()); validity != "9" {
		t.Fatalf("uidvalidity=%q", validity)
	}
	history, err := application.activeRuntime().journal.History(context.Background(), 5)
	if err != nil || len(history) != 1 || history[0].Subject != "Из JSON" {
		t.Fatalf("history=%+v err=%v", history, err)
	}
}

func TestSaveConfigValidation(t *testing.T) {
	f := newFixture(t)
	cfg := f.app.Config()
	cfg.Accounts = nil
	cfg.Email = ""
	if err := f.app.SaveConfig(cfg); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestSaveSetupWritesCredentials(t *testing.T) {
	t.Setenv("GMAIL_APP_PASSWORD", "")
	t.Setenv("OPENCODE_API_KEY", "")
	f := newFixture(t)
	cfg := f.app.Config()
	cfg.Accounts[0].PasswordFile = ""
	cfg.LLM.APIKeyFile = ""
	cfg.LLM.APIKeyEnv = "MAILDIGEST_TEST_MISSING"
	if err := f.app.SaveConfig(cfg); err != nil {
		t.Fatalf("save config: %v", err)
	}
	if passwordSet, apiKeySet := f.app.SecretStatus(); passwordSet || apiKeySet {
		t.Fatalf("status before save: password=%v api_key=%v", passwordSet, apiKeySet)
	}

	if err := f.app.SaveSetup(cfg, "app-password", "api-key"); err != nil {
		t.Fatalf("save setup: %v", err)
	}
	passwordPath := filepath.Join(f.app.dataDir, "credentials", "gmail-"+f.app.Config().Accounts[0].ID+".password")
	apiKeyPath := filepath.Join(f.app.dataDir, "credentials", "api.key")
	password, err := os.ReadFile(passwordPath)
	if err != nil || string(password) != "app-password" {
		t.Fatalf("password file=%q err=%v", password, err)
	}
	apiKey, err := os.ReadFile(apiKeyPath)
	if err != nil || string(apiKey) != "api-key" {
		t.Fatalf("api key file=%q err=%v", apiKey, err)
	}
	// Windows reports a synthesized file mode, so the permission bits are
	// only meaningful on Unix-like systems.
	if runtime.GOOS != "windows" {
		for _, path := range []string{passwordPath, apiKeyPath} {
			info, statErr := os.Stat(path)
			if statErr != nil {
				t.Fatalf("stat %s: %v", path, statErr)
			}
			if perm := info.Mode().Perm(); perm != 0o600 {
				t.Errorf("%s mode=%o, want 600", path, perm)
			}
		}
	}

	saved := f.app.Config()
	if saved.Accounts[0].PasswordFile != passwordPath || saved.LLM.APIKeyFile != apiKeyPath {
		t.Fatalf("config paths: %q %q", saved.Accounts[0].PasswordFile, saved.LLM.APIKeyFile)
	}
	loaded, err := config.Load(f.cfgPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if loaded.Accounts[0].PasswordFile != passwordPath || loaded.LLM.APIKeyFile != apiKeyPath {
		t.Fatalf("stored config paths: %q %q", loaded.Accounts[0].PasswordFile, loaded.LLM.APIKeyFile)
	}
	passwordSet, apiKeySet := f.app.SecretStatus()
	if !passwordSet || !apiKeySet {
		t.Fatalf("status after save: password=%v api_key=%v", passwordSet, apiKeySet)
	}

	if err := f.app.SaveSetup(saved, "", ""); err != nil {
		t.Fatalf("save setup without secrets: %v", err)
	}
	password, err = os.ReadFile(passwordPath)
	if err != nil || string(password) != "app-password" {
		t.Fatalf("password file changed to %q: %v", password, err)
	}
	if after := f.app.Config(); after.Accounts[0].PasswordFile != passwordPath || after.LLM.APIKeyFile != apiKeyPath {
		t.Fatalf("empty secrets dropped the paths: %+v", after)
	}
}

func TestSaveSetupRejectsInvalidConfig(t *testing.T) {
	f := newFixture(t)
	cfg := f.app.Config()
	cfg.Accounts = nil
	cfg.Email = ""
	cfg.LLM.APIKeyFile = ""
	if err := f.app.SaveSetup(cfg, "app-password", "api-key"); err == nil {
		t.Fatal("expected validation error")
	}
	if _, err := os.Stat(filepath.Join(f.app.dataDir, "credentials")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid config wrote credential files: %v", err)
	}
	loaded, err := config.Load(f.cfgPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if accounts := loaded.Accounts; len(accounts) != 1 || accounts[0].Email != "user@example.com" {
		t.Fatalf("config was changed after a rejected save: %+v", loaded)
	}
}

func TestSettingsAndModelsThroughServer(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default()
	cfg.Email = "user@example.com"
	cfg.LLM.APIKeyFile = ""
	cfg.LLM.APIKeyEnv = "MAILDIGEST_TEST_MISSING"
	cfgPath := filepath.Join(dir, "config.json")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	application, err := Build(cfgPath, WithModelLister(func(context.Context, config.Config) ([]string, error) {
		return []string{"model-a", "model-b"}, nil
	}))
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer application.Close()
	// A recent run keeps the background start after a settings save on the
	// interval check, so the test never dials IMAP.
	usage := `{"last_run":"` + time.Now().UTC().Format(time.RFC3339) + `"}`
	if err := os.WriteFile(application.Paths().UsageJSON, []byte(usage), 0o600); err != nil {
		t.Fatal(err)
	}

	handler := application.NewServer().Handler()
	call := func(method, path, body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		request.Host = "127.0.0.1:47821"
		if body != "" {
			request.Header.Set("Content-Type", "application/json")
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}

	save := call(http.MethodPost, "/api/settings", `{
		"email": "user@example.com",
		"password": "app-password",
		"api_key": "api-key",
		"llm": {"model": "model-2"}
	}`)
	if save.Code != http.StatusOK {
		t.Fatalf("save settings: %d %s", save.Code, save.Body.String())
	}
	passwordPath := filepath.Join(application.dataDir, "credentials", "gmail.password")
	apiKeyPath := filepath.Join(application.dataDir, "credentials", "api.key")
	reloaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if len(reloaded.Accounts) != 1 || reloaded.Accounts[0].PasswordFile == "" || reloaded.LLM.APIKeyFile != apiKeyPath {
		t.Fatalf("stored paths: %+v %q", reloaded.Accounts, reloaded.LLM.APIKeyFile)
	}
	if reloaded.LLM.Model != "model-2" {
		t.Fatalf("stored model=%q", reloaded.LLM.Model)
	}
	if passwordSet, apiKeySet := application.SecretStatus(); !passwordSet || !apiKeySet {
		t.Fatalf("statuses: password=%v api_key=%v", passwordSet, apiKeySet)
	}

	settings := call(http.MethodGet, "/api/settings", "")
	if settings.Code != http.StatusOK {
		t.Fatalf("get settings: %d", settings.Code)
	}
	if !strings.Contains(settings.Body.String(), `"password_set":true`) ||
		!strings.Contains(settings.Body.String(), `"api_key_set":true`) {
		t.Fatalf("settings do not report the saved secrets: %s", settings.Body.String())
	}
	if !strings.Contains(settings.Body.String(), `"model":"model-2"`) {
		t.Fatalf("settings do not report the saved model: %s", settings.Body.String())
	}

	models := call(http.MethodGet, "/api/models", "")
	if models.Code != http.StatusOK || !strings.Contains(models.Body.String(), `"model-a"`) {
		t.Fatalf("models: %d %s", models.Code, models.Body.String())
	}
	for _, response := range []*httptest.ResponseRecorder{save, settings, models} {
		body := response.Body.String()
		if strings.Contains(body, "app-password") || strings.Contains(body, "MAILDIGEST_TEST_MISSING") {
			t.Fatalf("response leaks a secret: %s", body)
		}
		if strings.Contains(body, passwordPath) || strings.Contains(body, apiKeyPath) {
			t.Fatalf("response leaks a secret path: %s", body)
		}
	}
}

func TestModelsUsesCurrentConfig(t *testing.T) {
	var seen config.Config
	dir := t.TempDir()
	cfg := config.Default()
	cfg.Email = "user@example.com"
	cfg.LLM.Model = "model-before"
	cfgPath := filepath.Join(dir, "config.json")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	application, err := Build(cfgPath, WithModelLister(func(_ context.Context, current config.Config) ([]string, error) {
		seen = current
		return []string{"model-a", "model-before"}, nil
	}))
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer application.Close()

	models, err := application.Models(context.Background())
	if err != nil {
		t.Fatalf("models: %v", err)
	}
	if len(models) != 2 || models[1] != "model-before" {
		t.Fatalf("models = %v", models)
	}
	if seen.LLM.Model != "model-before" {
		t.Fatalf("lister saw model %q", seen.LLM.Model)
	}

	// A settings save must be visible to the next listing without a restart.
	updated := application.Config()
	updated.LLM.Model = "model-after"
	if err := application.SaveConfig(updated); err != nil {
		t.Fatalf("save config: %v", err)
	}
	if _, err := application.Models(context.Background()); err != nil {
		t.Fatalf("models after save: %v", err)
	}
	if seen.LLM.Model != "model-after" {
		t.Fatalf("lister saw stale model %q", seen.LLM.Model)
	}
}

func TestModelsRequiresAPIKey(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default()
	cfg.Email = "user@example.com"
	cfg.LLM.APIKeyEnv = "MAILDIGEST_TEST_MISSING"
	cfg.LLM.APIKeyFile = ""
	cfgPath := filepath.Join(dir, "config.json")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	application, err := Build(cfgPath)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer application.Close()

	models, err := application.Models(context.Background())
	if err == nil || !errors.Is(err, llm.ErrMissingAPIKey) {
		t.Fatalf("models=%v error=%v, want ErrMissingAPIKey", models, err)
	}
	if strings.Contains(err.Error(), "MAILDIGEST_TEST_MISSING") {
		t.Fatalf("error leaks the key source: %v", err)
	}
}

func TestRunAsyncWhileActive(t *testing.T) {
	f := newFixture(t)
	if err := os.WriteFile(f.app.activeRuntime().lockPath, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.app.activeRuntime().lockPath)
	if err := f.app.RunAsync(false); !errors.Is(err, httpapi.ErrBusy) {
		t.Fatalf("expected busy, got %v", err)
	}
}

func TestLogWritesFile(t *testing.T) {
	f := newFixture(t)
	f.app.Log("hello")
	payload, err := os.ReadFile(filepath.Join(f.dir, "dashboard.log"))
	if err != nil {
		t.Fatalf("log: %v", err)
	}
	if !strings.Contains(string(payload), "hello") {
		t.Fatalf("log=%q", payload)
	}
}

func TestBuildWithLenientConfig(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	if err := config.Save(cfgPath, config.Default()); err != nil {
		t.Fatal(err)
	}
	application, err := Build(cfgPath, WithLenientConfig())
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer application.Close()
	if application.Config().Email != "" {
		t.Fatalf("email=%q", application.Config().Email)
	}
	if len(application.Selfcheck(context.Background(), false)) == 0 {
		t.Fatal("selfcheck returned no rows")
	}
}

func TestMaskedAPIKey(t *testing.T) {
	f := newFixture(t)
	cfg := f.app.Config()
	cfg.LLM.APIKeyEnv = "MAILLENS_MISSING_KEY"
	if err := f.app.SaveSetup(cfg, "", "sk-1234567890abcdefghij"); err != nil {
		t.Fatalf("save setup: %v", err)
	}
	masked := f.app.MaskedAPIKey()
	if masked != "sk-1...ghij" {
		t.Fatalf("masked=%q", masked)
	}
	if strings.Contains(masked, "1234567890") {
		t.Fatalf("mask reveals the secret body: %q", masked)
	}
}

func TestServerFromApp(t *testing.T) {
	f := newFixture(t)
	if _, err := f.app.RunOnce(context.Background(), false, true); err != nil {
		t.Fatalf("run: %v", err)
	}
	handler := f.app.NewServer().Handler()
	if handler == nil {
		t.Fatal("nil handler")
	}
	if f.app.BaseDir() != f.dir {
		t.Fatalf("base dir=%q", f.app.BaseDir())
	}
	if f.app.DigestURL() == "" || f.app.Contract() == "" {
		t.Fatal("empty URL or contract")
	}
	if accounts := f.app.Config().Accounts; len(accounts) != 1 || accounts[0].Email != "user@example.com" {
		t.Fatalf("config mismatch: %+v", accounts)
	}
}
