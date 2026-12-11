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
	"github.com/Fridmak/maillens/internal/llm"
	"github.com/Fridmak/maillens/internal/llmprovider"
	"github.com/Fridmak/maillens/internal/secrets"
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
	cfg.LLM.Providers[0].APIKeyFile = keyPath
	cfg.LLM.Providers[0].APIKeyEnv = "MAILDIGEST_TEST_MISSING"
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
	if _, err := f.app.RunOnce(context.Background(), false, true); !errors.Is(err, domain.ErrBusy) {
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

func TestDigestDaysBackKeepsCollectedCards(t *testing.T) {
	f := newFixture(t)
	saveDigestFile(t, f, domain.Digest{
		Generated: "2026-12-05T18:00:00Z", Revision: 1, Total: 3,
		Items: []domain.Item{
			{Index: 1, Subject: "old", Date: "Wed, 02 Dec 2026 10:00:00 +0500"},
			{Index: 2, Subject: "new", Date: "Fri, 05 Dec 2026 10:00:00 +0500"},
			{Index: 3, Subject: "broken", Date: "not a date"},
		},
	})
	cfg := f.app.Config()
	cfg.CutoffDate = ""
	cfg.DaysBack = 1
	if err := f.app.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}

	loaded, err := f.app.Digest()
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	if len(loaded.Items) != 3 || loaded.Total != 3 {
		t.Fatalf("days_back hid stored cards: total=%d items=%d", loaded.Total, len(loaded.Items))
	}
	for index, want := range []string{"old", "new", "broken"} {
		if loaded.Items[index].Subject != want {
			t.Fatalf("item %d = %q, want %q", index, loaded.Items[index].Subject, want)
		}
	}
	if loaded.Cutoff != "" {
		t.Fatalf("digest cutoff=%q, want empty for days_back", loaded.Cutoff)
	}
	if strings.Contains(loaded.Note, "Показаны только письма") ||
		strings.Contains(loaded.Note, "точкой отсчёта") {
		t.Fatalf("days_back produced a cutoff note: %q", loaded.Note)
	}
}

func TestDigestCutoffHidesOldCardsAndKeepsUnknownDate(t *testing.T) {
	f := newFixture(t)
	saveDigestFile(t, f, domain.Digest{
		Generated: "2026-12-05T18:00:00Z", Revision: 1, Total: 3,
		Items: []domain.Item{
			{Index: 1, Subject: "old", Date: "Wed, 02 Dec 2026 10:00:00 +0500"},
			{Index: 2, Subject: "new", Date: "Fri, 05 Dec 2026 10:00:00 +0500"},
			{Index: 3, Subject: "broken", Date: "not a date"},
		},
	})
	cfg := f.app.Config()
	cfg.DaysBack = 30
	cfg.CutoffDate = "2026-12-05"
	if err := f.app.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}

	loaded, err := f.app.Digest()
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	if len(loaded.Items) != 2 || loaded.Total != 2 {
		t.Fatalf("cutoff visible: total=%d items=%d", loaded.Total, len(loaded.Items))
	}
	if loaded.Items[0].Subject != "new" || loaded.Items[1].Subject != "broken" {
		t.Fatalf("visible=%+v, want the new and the broken card", loaded.Items)
	}
	if loaded.Cutoff != "2026-12-05" {
		t.Fatalf("digest cutoff=%q, want the saved value", loaded.Cutoff)
	}
	if !strings.Contains(loaded.Note, "Показаны только письма с 2026-12-05.") {
		t.Fatalf("cutoff note=%q", loaded.Note)
	}
}

func TestDigestWithAccountLabelsTheMailbox(t *testing.T) {
	f := newFixture(t)
	saveDigestFile(t, f, domain.Digest{
		Generated: "2026-12-05T18:00:00Z", Revision: 1, Total: 0,
	})

	loaded, accountID, err := f.app.DigestWithAccount()
	if err != nil {
		t.Fatalf("digest with account: %v", err)
	}
	if accountID == "" {
		t.Fatal("active mailbox has no id")
	}
	if loaded.AccountID != accountID {
		t.Fatalf("digest account_id=%q, mailbox=%q", loaded.AccountID, accountID)
	}

	// The page needs the id even before the first digest exists: an empty
	// digest of another mailbox is still a reason to reload the page.
	if err := os.Remove(f.app.Paths().DigestJSON); err != nil {
		t.Fatal(err)
	}
	empty, emptyID, err := f.app.DigestWithAccount()
	if err != nil {
		t.Fatalf("empty digest: %v", err)
	}
	if emptyID != accountID || empty.AccountID != accountID {
		t.Fatalf("empty digest account_id=%q, mailbox=%q", empty.AccountID, emptyID)
	}
}

// saveDigestFile writes a digest.json for the active account.
func saveDigestFile(t *testing.T, f *fixture, d domain.Digest) {
	t.Helper()
	payload, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	path := f.app.Paths().DigestJSON
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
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
	if _, err := f.app.MarkRead(context.Background(), "", "42"); err != nil {
		t.Fatalf("mark: %v", err)
	}
	second, err := f.app.MarkRead(context.Background(), "", "42")
	if err != nil || second.Already == 0 {
		t.Fatalf("second mark: %+v err=%v", second, err)
	}
	if _, err := f.app.MarkRead(context.Background(), "", "404"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected not found, got %v", err)
	}
}

func TestModelForFreeEndpointNeedsNoKey(t *testing.T) {
	t.Setenv("OPENCODE_API_KEY", "")
	application := &App{}
	cfg := config.Default()
	cfg.LLM.Providers[0].APIKeyFile = ""
	cfg.LLM.Providers[0].APIKeyEnv = ""
	if model := application.modelFor(cfg); model == nil {
		t.Fatal("free endpoint without a key must still build a model")
	}
	cfg.LLM.Providers[0] = llmprovider.Profile{
		ID: "paid", BaseURL: "https://opencode.ai/inference/go/v1", Model: "deepseek-v4.1-flash",
	}
	cfg.LLM.Active = "paid"
	if model := application.modelFor(cfg); model != nil {
		t.Fatal("paid endpoint without a key must not build a model")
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

func TestSaveSetupStoresSecretsInKeystore(t *testing.T) {
	t.Setenv("GMAIL_APP_PASSWORD", "")
	t.Setenv("OPENCODE_API_KEY", "")
	f := newFixture(t)
	cfg := f.app.Config()
	accountID := cfg.Accounts[0].ID
	// The fixture migrated its legacy files during Build; clear both values so
	// the test starts from an empty keystore.
	if err := f.app.keys.DeletePassword(accountID); err != nil {
		t.Fatal(err)
	}
	if err := f.app.keys.Delete("free"); err != nil {
		t.Fatal(err)
	}
	cfg.Accounts[0].PasswordFile = ""
	cfg.LLM.Providers[0].APIKeyFile = ""
	cfg.LLM.Providers[0].APIKeyEnv = "MAILDIGEST_TEST_MISSING"
	if err := f.app.SaveConfig(cfg); err != nil {
		t.Fatalf("save config: %v", err)
	}
	if passwordSet, apiKeySet := f.app.SecretStatus(); passwordSet || apiKeySet {
		t.Fatalf("status before save: password=%v api_key=%v", passwordSet, apiKeySet)
	}

	if err := f.app.SaveSetup(cfg, "app-password", "api-key"); err != nil {
		t.Fatalf("save setup: %v", err)
	}
	password, err := f.app.keys.GetPassword(accountID)
	if err != nil || password != "app-password" {
		t.Fatalf("stored password=%q err=%v", password, err)
	}
	key, err := f.app.keys.Get("free")
	if err != nil || key != "api-key" {
		t.Fatalf("stored api key=%q err=%v", key, err)
	}
	if _, err := os.Stat(filepath.Join(f.app.dataDir, "credentials")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("SaveSetup created a plaintext credentials directory: %v", err)
	}
	// Windows reports a synthesized file mode, so the permission bits are
	// only meaningful on Unix-like systems.
	if runtime.GOOS != "windows" {
		info, statErr := os.Stat(filepath.Join(f.app.dataDir, "secrets.db"))
		if statErr != nil {
			t.Fatalf("stat secrets.db: %v", statErr)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Errorf("secrets.db mode=%o, want 600", perm)
		}
	}

	saved := f.app.Config()
	if saved.Accounts[0].PasswordFile != "" || saved.LLM.Providers[0].APIKeyFile != "" {
		t.Fatalf("config paths: %q %q", saved.Accounts[0].PasswordFile, saved.LLM.Providers[0].APIKeyFile)
	}
	loaded, err := config.Load(f.cfgPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if loaded.Accounts[0].PasswordFile != "" || loaded.LLM.Providers[0].APIKeyFile != "" {
		t.Fatalf("stored config paths: %q %q", loaded.Accounts[0].PasswordFile, loaded.LLM.Providers[0].APIKeyFile)
	}
	passwordSet, apiKeySet := f.app.SecretStatus()
	if !passwordSet || !apiKeySet {
		t.Fatalf("status after save: password=%v api_key=%v", passwordSet, apiKeySet)
	}

	if err := f.app.SaveSetup(saved, "", ""); err != nil {
		t.Fatalf("save setup without secrets: %v", err)
	}
	password, err = f.app.keys.GetPassword(accountID)
	if err != nil || password != "app-password" {
		t.Fatalf("empty password changed the stored value to %q: %v", password, err)
	}
	if key, err := f.app.keys.Get("free"); err != nil || key != "api-key" {
		t.Fatalf("empty secrets dropped the key: %q %v", key, err)
	}
}

func TestSaveSetupRejectsInvalidConfig(t *testing.T) {
	f := newFixture(t)
	cfg := f.app.Config()
	cfg.Accounts = nil
	cfg.Email = ""
	cfg.LLM.Providers[0].APIKeyFile = ""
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
	cfg.LLM.Providers[0].APIKeyFile = ""
	cfg.LLM.Providers[0].APIKeyEnv = "MAILDIGEST_TEST_MISSING"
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
	passwordPath := filepath.Join(application.dataDir, "credentials", "gmail-"+config.AccountID("user@example.com")+".password")
	reloaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if len(reloaded.Accounts) != 1 || reloaded.Accounts[0].PasswordFile != "" || reloaded.LLM.Providers[0].APIKeyFile != "" {
		t.Fatalf("stored paths: %+v %+v", reloaded.Accounts, reloaded.LLM.Providers)
	}
	if password, err := application.keys.GetPassword(config.AccountID("user@example.com")); err != nil || password != "app-password" {
		t.Fatalf("stored password=%q err=%v", password, err)
	}
	if reloaded.LLM.Providers[0].Model != "model-2" {
		t.Fatalf("stored model=%q", reloaded.LLM.Providers[0].Model)
	}
	if key, err := application.keys.Get("free"); err != nil || key != "api-key" {
		t.Fatalf("stored key=%q err=%v", key, err)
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
	if !strings.Contains(settings.Body.String(), `"providers":[`) ||
		!strings.Contains(settings.Body.String(), `"active_provider":"free"`) {
		t.Fatalf("settings do not report providers: %s", settings.Body.String())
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
		if strings.Contains(body, passwordPath) || strings.Contains(body, "api-key") {
			t.Fatalf("response leaks a secret path or value: %s", body)
		}
	}
}

func TestModelsUsesCurrentConfig(t *testing.T) {
	var seen config.Config
	dir := t.TempDir()
	cfg := config.Default()
	cfg.Email = "user@example.com"
	cfg.LLM.Providers[0].Model = "model-before"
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
	if seen.LLM.Providers[0].Model != "model-before" {
		t.Fatalf("lister saw model %q", seen.LLM.Providers[0].Model)
	}

	// A settings save must be visible to the next listing without a restart.
	updated := application.Config()
	updated.LLM.Providers[0].Model = "model-after"
	if err := application.SaveConfig(updated); err != nil {
		t.Fatalf("save config: %v", err)
	}
	if _, err := application.Models(context.Background()); err != nil {
		t.Fatalf("models after save: %v", err)
	}
	if seen.LLM.Providers[0].Model != "model-after" {
		t.Fatalf("lister saw stale model %q", seen.LLM.Providers[0].Model)
	}
}

func TestModelsRequiresAPIKey(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default()
	cfg.Email = "user@example.com"
	cfg.LLM.Providers[0] = llmprovider.Profile{
		ID: "free", BaseURL: "https://api.example.com/v1", Model: "m",
		APIKeyEnv: "MAILDIGEST_TEST_MISSING",
	}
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
	if err := f.app.RunAsync(false); !errors.Is(err, domain.ErrBusy) {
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
	cfg.LLM.Providers[0].APIKeyEnv = "MAILLENS_MISSING_KEY"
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

func TestProviderCRUD(t *testing.T) {
	f := newFixture(t)
	created, err := f.app.AddProvider(llmprovider.Profile{
		ID: llmprovider.CustomPresetID, Name: "OpenRouter",
		BaseURL: "https://openrouter.ai/api/v1", Model: "google/gemma-4-26b-a4b-it:free",
		MaxTokens: 4000, BatchSize: 6,
	}, "sk-or-secret")
	if err != nil {
		t.Fatalf("add provider: %v", err)
	}
	if created.ID != "openrouter" {
		t.Fatalf("created id = %q", created.ID)
	}
	cfg := f.app.Config()
	if len(cfg.LLM.Providers) != 2 || cfg.LLM.Active != created.ID {
		t.Fatalf("providers=%+v active=%q", cfg.LLM.Providers, cfg.LLM.Active)
	}
	if key, err := f.app.keys.Get(created.ID); err != nil || key != "sk-or-secret" {
		t.Fatalf("stored key=%q err=%v", key, err)
	}

	local, err := f.app.AddProvider(llmprovider.Profile{
		ID: llmprovider.CustomPresetID, Name: "Local Ollama",
		BaseURL: "http://127.0.0.1:11434/v1", Model: "llama3.2:3b", Keyless: true,
	}, "")
	if err != nil {
		t.Fatalf("add local: %v", err)
	}
	if local.ID != "local-ollama" || f.app.Config().LLM.Active != local.ID {
		t.Fatalf("local id=%q active=%q", local.ID, f.app.Config().LLM.Active)
	}

	updated := created
	updated.Name = "OpenRouter free"
	updated.Model = "other-model"
	if err := f.app.UpdateProvider(updated, ""); err != nil {
		t.Fatalf("update: %v", err)
	}
	if key, err := f.app.keys.Get(created.ID); err != nil || key != "sk-or-secret" {
		t.Fatalf("an empty key must keep the stored one: %q %v", key, err)
	}
	if model := f.app.Config().LLM.Providers[1].Model; model != "other-model" {
		t.Fatalf("updated model = %q", model)
	}

	if err := f.app.SetActiveProvider("free"); err != nil {
		t.Fatalf("select: %v", err)
	}
	if f.app.Config().LLM.Active != "free" {
		t.Fatal("active provider was not switched")
	}

	if err := f.app.RemoveProvider(local.ID); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := f.app.keys.Get(local.ID); err == nil {
		t.Fatal("the removed provider key survived")
	}
	if err := f.app.RemoveProvider(created.ID); err != nil {
		t.Fatalf("remove second: %v", err)
	}
	if err := f.app.RemoveProvider("free"); err == nil {
		t.Fatal("the last provider must not be removable")
	}
	if key, err := f.app.keys.Get(created.ID); err == nil || key != "" {
		t.Fatalf("removed provider key = %q err=%v", key, err)
	}
}

func TestAddProviderLimit(t *testing.T) {
	f := newFixture(t)
	for index := 0; index < 4; index++ {
		if _, err := f.app.AddProvider(llmprovider.Profile{
			Name: "Extra", BaseURL: "https://api.example.com/v1", Model: "m",
		}, ""); err != nil {
			t.Fatalf("add %d: %v", index, err)
		}
	}
	if _, err := f.app.AddProvider(llmprovider.Profile{
		Name: "Too many", BaseURL: "https://api.example.com/v1", Model: "m",
	}, ""); err == nil {
		t.Fatal("the sixth provider must be rejected")
	}
}

func TestPrivateDefaultTracksProvider(t *testing.T) {
	f := newFixture(t)
	if !f.app.PrivateDefault() {
		t.Fatal("the free keyless provider must default to private mode")
	}
	if err := f.app.SetActiveProvider("free"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.AddProvider(llmprovider.Profile{
		ID: "work", Name: "Work", BaseURL: "https://api.example.com/v1", Model: "m",
		APIKeyEnv: "MISSING",
	}, ""); err != nil {
		t.Fatal(err)
	}
	if f.app.PrivateDefault() {
		t.Fatal("a keyed provider must not default to private mode")
	}
	if _, err := f.app.AddProvider(llmprovider.Profile{
		ID: "local", Name: "Local Ollama", BaseURL: "http://127.0.0.1:11434/v1",
		Model: "llama3.2:3b", Keyless: true,
	}, ""); err != nil {
		t.Fatal(err)
	}
	if f.app.PrivateDefault() {
		t.Fatal("a loopback keyless provider must not default to private mode")
	}
}

func TestFreeQuotaStopsAndNotifiesOnce(t *testing.T) {
	f := newFixture(t)
	provider, err := f.app.resolvedProvider(f.app.Config())
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	guard := f.app.providerGuard(provider)
	if guard == nil {
		t.Fatal("the free provider must have a quota hook")
	}
	for index := 0; index < 95; index++ {
		if err := guard(context.Background()); err != nil {
			t.Fatalf("request %d: %v", index+1, err)
		}
	}
	if err := guard(context.Background()); !errors.Is(err, llm.ErrQuotaExceeded) {
		t.Fatalf("error = %v, want ErrQuotaExceeded", err)
	}
	status := f.app.QuotaStatus()
	if status.Requests != 95 || status.Limit != 95 || !status.Exhausted || !status.Notified {
		t.Fatalf("quota = %+v", status)
	}
	if f.notifier.calls != 1 {
		t.Fatalf("notifications = %d, want 1", f.notifier.calls)
	}
	// A rate limit later the same day must not repeat the warning.
	handler := f.app.rateLimitHandler(provider)
	handler()
	if f.notifier.calls != 1 {
		t.Fatalf("notification repeated: %d", f.notifier.calls)
	}
}

func TestProviderGuardNilForKeyedProvider(t *testing.T) {
	f := newFixture(t)
	provider, err := llmprovider.Resolve("work", []llmprovider.Profile{{
		ID: "work", BaseURL: "https://api.example.com/v1", Model: "m",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if guard := f.app.providerGuard(provider); guard != nil {
		t.Fatal("a provider without a daily limit must not count requests")
	}
}

func TestLegacyProviderMigrationKeepsKey(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "legacy.key")
	if err := os.WriteFile(keyPath, []byte("legacy-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, "config.json")
	legacy := `{
		"email": "user@example.com",
		"imap_host": "imap.gmail.com",
		"days_back": 7,
		"max_emails": 10,
		"body_chars": 1400,
		"min_interval_minutes": 240,
		"daily_email_limit": 120,
		"open_browser": true,
		"llm": {
			"base_url": "https://opencode.ai/inference/go/v1",
			"model": "deepseek-v4.1-flash",
			"max_tokens": 12000,
			"api_key_file": "` + strings.ReplaceAll(keyPath, `\`, `\\`) + `"
		}
	}`
	if err := os.WriteFile(cfgPath, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	application, err := Build(cfgPath, WithModel(fakeModel{}))
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer application.Close()

	cfg := application.Config()
	if len(cfg.LLM.Providers) != 1 {
		t.Fatalf("providers = %+v", cfg.LLM.Providers)
	}
	profile := cfg.LLM.Providers[0]
	if profile.ID != "default" || profile.Name != "Основной" || cfg.LLM.Active != "default" {
		t.Fatalf("migrated profile = %+v active=%q", profile, cfg.LLM.Active)
	}
	if profile.BaseURL != "https://opencode.ai/inference/go/v1" || profile.Model != "deepseek-v4.1-flash" {
		t.Fatalf("legacy address or model lost: %+v", profile)
	}
	if profile.APIKeyFile != "" {
		t.Fatalf("legacy key file was not cleared: %q", profile.APIKeyFile)
	}
	if _, err := os.Stat(keyPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy key file inside the data dir was not removed: %v", err)
	}
	if _, apiKeySet := application.SecretStatus(); !apiKeySet {
		t.Fatal("the legacy key is not readable after migration")
	}
	if key, err := application.keys.Get(profile.ID); err != nil || key != "legacy-secret" {
		t.Fatalf("stored key = %q err=%v", key, err)
	}
	if key, err := secrets.APIKeyFor(application.keys, llmprovider.Resolved{ID: profile.ID}); err != nil || key != "legacy-secret" {
		t.Fatalf("key = %q err=%v", key, err)
	}
}

func TestRateLimitStartsShortPause(t *testing.T) {
	f := newFixture(t)
	provider, err := f.app.resolvedProvider(f.app.Config())
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	handler := f.app.rateLimitHandler(provider)
	if handler == nil {
		t.Fatal("the free provider must have a rate-limit handler")
	}
	handler()

	status := f.app.QuotaStatus()
	if !status.Blocked || status.BlockedUntil == "" {
		t.Fatalf("a 429 must start a pause: %+v", status)
	}
	if status.Requests != 0 || status.Exhausted {
		t.Fatalf("a short pause must not spend the daily budget: %+v", status)
	}
	if f.notifier.calls != 1 {
		t.Fatalf("notifications = %d, want 1", f.notifier.calls)
	}

	guard := f.app.providerGuard(provider)
	if err := guard(context.Background()); !errors.Is(err, llm.ErrRateLimited) {
		t.Fatalf("a request during the pause = %v, want ErrRateLimited", err)
	}
	if status := f.app.QuotaStatus(); status.Requests != 0 {
		t.Fatalf("the refused request spent a slot: %+v", status)
	}

	handler()
	if f.notifier.calls != 1 {
		t.Fatalf("the pause warning repeated: %d", f.notifier.calls)
	}

	*f.now = f.now.Add(rateLimitPause + time.Second)
	if status := f.app.QuotaStatus(); status.Blocked {
		t.Fatalf("the pause outlived its deadline: %+v", status)
	}
	if err := guard(context.Background()); err != nil {
		t.Fatalf("a request after the pause = %v", err)
	}
	if status := f.app.QuotaStatus(); status.Requests != 1 {
		t.Fatalf("the allowed request was not counted: %+v", status)
	}
}
