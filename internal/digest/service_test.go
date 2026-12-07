package digest

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/timewindow"
)

type fakeJournal struct {
	uidValidity string
	entries     []domain.HistoryEntry
}

func (f *fakeJournal) UIDValidity(context.Context) (string, error) { return f.uidValidity, nil }
func (f *fakeJournal) SetUIDValidity(_ context.Context, value string) error {
	f.uidValidity = value
	return nil
}
func (f *fakeJournal) Reset(context.Context) error {
	f.entries = nil
	return nil
}
func (f *fakeJournal) SeenUIDs(context.Context) (map[string]bool, error) {
	result := make(map[string]bool)
	for _, entry := range f.entries {
		result[entry.UID] = true
	}
	return result, nil
}
func (f *fakeJournal) SeenMessageIDs(context.Context) (map[string]bool, error) {
	result := make(map[string]bool)
	for _, entry := range f.entries {
		if entry.MessageID != "" {
			result[entry.MessageID] = true
		}
	}
	return result, nil
}
func (f *fakeJournal) Contains(_ context.Context, uid string) (bool, error) {
	for _, entry := range f.entries {
		if entry.UID == uid {
			return true, nil
		}
	}
	return false, nil
}
func (f *fakeJournal) MarkProcessed(_ context.Context, entry domain.HistoryEntry) (bool, error) {
	for i := range f.entries {
		sameUID := f.entries[i].UID == entry.UID
		sameID := entry.MessageID != "" && f.entries[i].MessageID == entry.MessageID
		if sameUID || sameID {
			if f.entries[i].Summary == "" {
				f.entries[i].Summary = entry.Summary
			}
			if f.entries[i].Action == "" {
				f.entries[i].Action = entry.Action
			}
			if f.entries[i].Link == "" {
				f.entries[i].Link = entry.Link
			}
			if f.entries[i].MessageID == "" {
				f.entries[i].MessageID = entry.MessageID
			}
			return false, nil
		}
	}
	f.entries = append(f.entries, entry)
	return true, nil
}
func (f *fakeJournal) AddProcessed(ctx context.Context, entries []domain.HistoryEntry) (int, error) {
	inserted := 0
	for _, entry := range entries {
		created, err := f.MarkProcessed(ctx, entry)
		if err != nil {
			return inserted, err
		}
		if created {
			inserted++
		}
	}
	return inserted, nil
}
func (f *fakeJournal) History(_ context.Context, limit int) ([]domain.HistoryEntry, error) {
	result := append([]domain.HistoryEntry{}, f.entries...)
	sort.SliceStable(result, func(i, j int) bool { return result[i].Processed > result[j].Processed })
	if limit > 0 && len(result) > limit {
		result = result[:limit]
	}
	return result, nil
}
func (f *fakeJournal) Count(context.Context) (int, error) { return len(f.entries), nil }

func testMessage(index int, date time.Time) domain.Message {
	return domain.Message{
		UID:       "uid-" + strconv.Itoa(index),
		MessageID: "<m" + strconv.Itoa(index) + "@example.com>",
		From:      "HR <hr@example.com>",
		Subject:   "Письмо",
		Date:      date,
		DateRaw:   date.Format(time.RFC1123Z),
		Body:      "Приглашаем вас на собеседование.",
		Link:      "https://mail.google.com/x",
	}
}

type fakeMailbox struct {
	uids      []string
	messages  map[string]domain.Message
	failures  map[string]error
	fetched   []string
	uidv      string
	selectErr error
	searchErr error
	fetchErr  error
	closed    bool
}

func (f *fakeMailbox) SelectINBOX(context.Context) (string, error) {
	if f.selectErr != nil {
		return "", f.selectErr
	}
	return f.uidv, nil
}

func (f *fakeMailbox) SearchUnseenSince(context.Context, time.Time) ([]string, error) {
	if f.searchErr != nil {
		return nil, f.searchErr
	}
	return f.uids, nil
}

func (f *fakeMailbox) Fetch(_ context.Context, uid string) (domain.Message, error) {
	f.fetched = append(f.fetched, uid)
	if err, ok := f.failures[uid]; ok {
		return domain.Message{}, err
	}
	if f.fetchErr != nil {
		return domain.Message{}, f.fetchErr
	}
	message, ok := f.messages[uid]
	if !ok {
		return domain.Message{}, errors.New("no such uid")
	}
	return message, nil
}

func (f *fakeMailbox) Close() error {
	f.closed = true
	return nil
}

type fakeModel struct {
	calls int
	err   error
}

func (f *fakeModel) Complete(context.Context, string) (Completion, error) {
	f.calls++
	if f.err != nil {
		return Completion{}, f.err
	}
	return Completion{Content: "model", Tokens: 10, Cost: 0.01}, nil
}

type recordingNotifier struct {
	titles   []string
	messages []string
	urls     []string
}

func (r *recordingNotifier) Notify(title, message, url string) error {
	r.titles = append(r.titles, title)
	r.messages = append(r.messages, message)
	r.urls = append(r.urls, url)
	return nil
}

func TestNotificationTitleNamesMailbox(t *testing.T) {
	if got := notificationTitle("user@example.com", 3, 2); got != "user@example.com: 3 новых, важных 2" {
		t.Fatalf("title = %q", got)
	}
	if got := notificationTitle("", 1, 0); got != "Почта: 1 новых, важных 0" {
		t.Fatalf("fallback title = %q", got)
	}
	long := notificationTitle("very.long.mailbox.name@some-company.example", 3, 2)
	if !strings.Contains(long, "…") || strings.Contains(long, "some-company.example") {
		t.Fatalf("long title was not shortened: %q", long)
	}
}

func localClassifier(messages []domain.Message) []domain.Item {
	items := make([]domain.Item, 0, len(messages))
	for i, message := range messages {
		items = append(items, domain.Item{
			Index:      i + 1,
			UID:        message.UID,
			MessageID:  message.MessageID,
			Category:   domain.CategoryQuestion,
			Importance: domain.ImportanceHigh,
			Summary:    message.Subject,
			From:       message.From,
			Subject:    message.Subject,
			Date:       message.DateRaw,
			Link:       message.Link,
		})
	}
	return items
}

func parseFromMessages(_ string, messages []domain.Message) ([]domain.Item, error) {
	return localClassifier(messages), nil
}

func buildPrompt(_ string, _ []domain.Message) string { return "prompt" }

func newPaths(t *testing.T) Paths {
	t.Helper()
	dir := t.TempDir()
	return Paths{
		DigestJSON: filepath.Join(dir, "digest.json"),
		DigestHTML: filepath.Join(dir, "digest.html"),
		DigestMD:   filepath.Join(dir, "digest.md"),
		UsageJSON:  filepath.Join(dir, "usage.json"),
		UsageLog:   filepath.Join(dir, "usage.log"),
	}
}

func newService(mailbox *fakeMailbox, model *fakeModel, notifier *recordingNotifier, jr *fakeJournal) *Service {
	return New(Deps{
		Mailboxes:    func(context.Context) (Mailbox, error) { return mailbox, nil },
		Model:        model,
		ParseItems:   parseFromMessages,
		Local:        localClassifier,
		BuildPrompt:  buildPrompt,
		Instructions: func() (string, error) { return "инструкция", nil },
		Renderer: func(d domain.Digest, history []domain.HistoryEntry) string {
			return "cards=" + strconv.Itoa(len(d.Items)) + ";history=" + strconv.Itoa(len(history))
		},
		Notifier: notifier,
		Journal:  jr,
		Now:      func() time.Time { return time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC) },
	})
}

func TestRunLLMPagesAndState(t *testing.T) {
	paths := newPaths(t)
	mailbox := &fakeMailbox{uidv: "1", messages: map[string]domain.Message{}}
	for i := 0; i < 15; i++ {
		message := testMessage(i, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
		mailbox.uids = append(mailbox.uids, message.UID)
		mailbox.messages[message.UID] = message
	}
	model := &fakeModel{}
	notifier := &recordingNotifier{}
	jr := &fakeJournal{}
	service := newService(mailbox, model, notifier, jr)

	result, err := service.Run(context.Background(), RunOptions{
		Paths:      paths,
		Since:      time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Limit:      15,
		PageSize:   10,
		BatchSize:  8,
		DailyLimit: 120,
		ModelLabel: "test-model",
		DigestURL:  "http://127.0.0.1:47821/",
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Scanned != 15 || result.Pages != 2 {
		t.Fatalf("scanned=%d pages=%d", result.Scanned, result.Pages)
	}
	if result.Source != "llm" {
		t.Fatalf("source=%q", result.Source)
	}
	if result.Pending != 0 {
		t.Fatalf("pending=%d, want 0", result.Pending)
	}
	if model.calls == 0 {
		t.Fatal("model was not called")
	}
	count, _ := jr.Count(context.Background())
	if count != 15 {
		t.Fatalf("journal entries=%d", count)
	}
	if jr.uidValidity != "1" {
		t.Fatalf("uidvalidity=%q", jr.uidValidity)
	}
	digest := readDigestFile(t, paths.DigestJSON)
	if !digest.Complete || digest.Total != 15 {
		t.Fatalf("digest complete=%v total=%d", digest.Complete, digest.Total)
	}
	if len(digest.History) != 0 {
		t.Fatalf("history must exclude current items: %d", len(digest.History))
	}
	if len(notifier.titles) == 0 {
		t.Fatal("expected notifications")
	}
	if _, err := os.Stat(paths.DigestHTML); err != nil {
		t.Fatalf("html not written: %v", err)
	}
}

func TestRunSkipsNotificationWithoutMessages(t *testing.T) {
	paths := newPaths(t)
	mailbox := &fakeMailbox{uidv: "1", messages: map[string]domain.Message{}}
	notifier := &recordingNotifier{}
	service := newService(mailbox, &fakeModel{}, notifier, &fakeJournal{})

	if _, err := service.Run(context.Background(), RunOptions{
		Paths:      paths,
		Since:      time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Limit:      10,
		DailyLimit: 120,
		ModelLabel: "test-model",
		DigestURL:  "http://127.0.0.1:47821/",
	}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(notifier.titles) != 0 {
		t.Fatalf("notifications = %v, want none for an empty run", notifier.titles)
	}
}

func TestRunLocalFallbackDoesNotTouchState(t *testing.T) {
	paths := newPaths(t)
	mailbox := &fakeMailbox{uidv: "1", messages: map[string]domain.Message{}}
	for i := 0; i < 5; i++ {
		message := testMessage(i, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
		mailbox.uids = append(mailbox.uids, message.UID)
		mailbox.messages[message.UID] = message
	}
	jr := &fakeJournal{}
	service := New(Deps{
		Mailboxes: func(context.Context) (Mailbox, error) { return mailbox, nil },
		Local:     localClassifier,
		Renderer:  func(domain.Digest, []domain.HistoryEntry) string { return "page" },
		Journal:   jr,
		Now:       func() time.Time { return time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC) },
	})

	result, err := service.Run(context.Background(), RunOptions{
		Paths: paths, Since: time.Now(), Limit: 5,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Source != "local" {
		t.Fatalf("source=%q", result.Source)
	}
	if count, _ := jr.Count(context.Background()); count != 0 {
		t.Fatalf("local fallback must not mark processed: %d", count)
	}
}

func TestRunModelErrorFallsBack(t *testing.T) {
	paths := newPaths(t)
	mailbox := &fakeMailbox{uidv: "1", messages: map[string]domain.Message{}}
	for i := 0; i < 3; i++ {
		message := testMessage(i, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
		mailbox.uids = append(mailbox.uids, message.UID)
		mailbox.messages[message.UID] = message
	}
	model := &fakeModel{err: errors.New("boom")}
	jr := &fakeJournal{}
	service := newService(mailbox, model, &recordingNotifier{}, jr)

	result, err := service.Run(context.Background(), RunOptions{Paths: paths, Since: time.Now(), Limit: 3})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Source != "local" {
		t.Fatalf("source=%q", result.Source)
	}
	if count, _ := jr.Count(context.Background()); count != 0 {
		t.Fatalf("failed model must not mark processed: %d", count)
	}
}

func TestRunNoMessagesKeepsPrevious(t *testing.T) {
	paths := newPaths(t)
	previous := domain.Digest{
		Generated: "2026-12-05T18:58:00Z",
		Revision:  3,
		Mode:      "модель test",
		Items: []domain.Item{{
			Index: 1, UID: "old", Subject: "Старое", Date: "Fri, 05 Dec 2026 10:00:00 +0500",
		}},
	}
	payload, _ := json.Marshal(previous)
	if err := os.WriteFile(paths.DigestJSON, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	service := newService(&fakeMailbox{uidv: "1"}, &fakeModel{}, &recordingNotifier{}, &fakeJournal{})
	result, err := service.Run(context.Background(), RunOptions{Paths: paths, Since: time.Now(), Limit: 5})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Revision != 4 {
		t.Fatalf("revision=%d", result.Revision)
	}
	digest := readDigestFile(t, paths.DigestJSON)
	if digest.Total != 1 || !digest.Complete {
		t.Fatalf("previous digest lost: total=%d complete=%v", digest.Total, digest.Complete)
	}
	if !strings.Contains(digest.Note, "Новых писем нет") {
		t.Fatalf("note=%q", digest.Note)
	}
}

func TestRunDryRunWritesSeparateFiles(t *testing.T) {
	paths := newPaths(t)
	live := []byte(`{"generated":"2026-12-05T18:00:00Z","revision":5,"total":0,"items":[]}`)
	if err := os.WriteFile(paths.DigestJSON, live, 0o600); err != nil {
		t.Fatal(err)
	}
	mailbox := &fakeMailbox{uidv: "1", messages: map[string]domain.Message{
		"u1": testMessage(0, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)),
	}, uids: []string{"u1"}}
	jr := &fakeJournal{}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, jr)
	if _, err := service.Run(context.Background(), RunOptions{
		Paths: paths, Since: time.Now(), Limit: 5, DryRun: true,
	}); err != nil {
		t.Fatalf("run: %v", err)
	}
	after, _ := os.ReadFile(paths.DigestJSON)
	if string(after) != string(live) {
		t.Fatal("dry run overwrote the live digest")
	}
	dir := filepath.Dir(paths.DigestJSON)
	if _, err := os.Stat(filepath.Join(dir, "digest.dryrun.json")); err != nil {
		t.Fatalf("dry-run file missing: %v", err)
	}
	if count, _ := jr.Count(context.Background()); count != 0 {
		t.Fatalf("dry run must not write the journal: %d", count)
	}
}

func TestRunDryRunNoMessagesKeepsLiveFile(t *testing.T) {
	paths := newPaths(t)
	live := []byte(`{"generated":"2026-12-05T18:00:00Z","revision":2,"total":0,"items":[]}`)
	if err := os.WriteFile(paths.DigestJSON, live, 0o600); err != nil {
		t.Fatal(err)
	}
	service := newService(&fakeMailbox{uidv: "1"}, &fakeModel{}, &recordingNotifier{}, &fakeJournal{})
	if _, err := service.Run(context.Background(), RunOptions{
		Paths: paths, Since: time.Now(), Limit: 5, DryRun: true,
	}); err != nil {
		t.Fatalf("run: %v", err)
	}
	after, _ := os.ReadFile(paths.DigestJSON)
	if string(after) != string(live) {
		t.Fatal("dry run with no messages overwrote the live digest")
	}
}

func TestDryRunDoesNotResetJournal(t *testing.T) {
	paths := newPaths(t)
	mailbox := &fakeMailbox{uidv: "2", messages: map[string]domain.Message{
		"u1": testMessage(0, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)),
	}, uids: []string{"u1"}}
	jr := &fakeJournal{uidValidity: "1", entries: []domain.HistoryEntry{{UID: "old"}}}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, jr)
	if _, err := service.Run(context.Background(), RunOptions{
		Paths: paths, Since: time.Now(), Limit: 5, DryRun: true,
	}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if jr.uidValidity != "1" {
		t.Fatalf("dry run changed uidvalidity to %q", jr.uidValidity)
	}
	if count, _ := jr.Count(context.Background()); count != 1 {
		t.Fatalf("dry run reset the journal: %d", count)
	}
}

func TestPageIndicesContinue(t *testing.T) {
	paths := newPaths(t)
	mailbox := &fakeMailbox{uidv: "1", messages: map[string]domain.Message{}}
	for i := 0; i < 15; i++ {
		message := testMessage(i, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
		mailbox.uids = append(mailbox.uids, message.UID)
		mailbox.messages[message.UID] = message
	}
	jr := &fakeJournal{}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, jr)
	result, err := service.Run(context.Background(), RunOptions{
		Paths: paths, Since: time.Now(), Limit: 15, PageSize: 10,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Items[0].Index != 1 || result.Items[len(result.Items)-1].Index != 15 {
		t.Fatalf("indices: first=%d last=%d", result.Items[0].Index, result.Items[len(result.Items)-1].Index)
	}
}

func TestMultiPageRunNotifiesOnce(t *testing.T) {
	paths := newPaths(t)
	mailbox := &fakeMailbox{uidv: "1", messages: map[string]domain.Message{}}
	for i := 0; i < 15; i++ {
		message := testMessage(i, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
		mailbox.uids = append(mailbox.uids, message.UID)
		mailbox.messages[message.UID] = message
	}
	notifier := &recordingNotifier{}
	service := newService(mailbox, &fakeModel{}, notifier, &fakeJournal{})
	if _, err := service.Run(context.Background(), RunOptions{
		Paths: paths, Since: time.Now(), Limit: 15, PageSize: 10,
	}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(notifier.titles) != 1 {
		t.Fatalf("notifications = %d (%v), want exactly one per run", len(notifier.titles), notifier.titles)
	}
}

func TestFetchSkipsBrokenMessage(t *testing.T) {
	paths := newPaths(t)
	mailbox := &fakeMailbox{
		uidv: "1",
		uids: []string{"1", "2", "3"},
		messages: map[string]domain.Message{
			"1": testMessage(0, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)),
			"3": testMessage(2, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)),
		},
		failures: map[string]error{"2": errors.New("fetch failed")},
	}
	jr := &fakeJournal{}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, jr)
	result, err := service.Run(context.Background(), RunOptions{
		Paths: paths, Since: time.Now(), Limit: 5,
	})
	if err != nil {
		t.Fatalf("run must survive one broken message: %v", err)
	}
	if len(result.Items) != 2 {
		t.Fatalf("items=%d", len(result.Items))
	}
	if count, _ := jr.Count(context.Background()); count != 2 {
		t.Fatalf("journal=%d", count)
	}
}

func TestFetchPrefersNewestUIDs(t *testing.T) {
	paths := newPaths(t)
	mailbox := &fakeMailbox{uidv: "1", messages: map[string]domain.Message{}}
	for _, uid := range []string{"10", "11", "12"} {
		message := testMessage(0, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
		message.UID = uid
		message.MessageID = "<" + uid + "@x>"
		mailbox.uids = append(mailbox.uids, uid)
		mailbox.messages[uid] = message
	}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, &fakeJournal{})
	if _, err := service.Run(context.Background(), RunOptions{
		Paths: paths, Since: time.Now(), Limit: 2,
	}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(mailbox.fetched) != 2 || mailbox.fetched[0] != "12" || mailbox.fetched[1] != "11" {
		t.Fatalf("fetched=%v", mailbox.fetched)
	}
}

func TestCorruptDigestIsBackedUp(t *testing.T) {
	paths := newPaths(t)
	if err := os.WriteFile(paths.DigestJSON, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	mailbox := &fakeMailbox{uidv: "1", messages: map[string]domain.Message{
		"1": testMessage(0, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)),
	}, uids: []string{"1"}}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, &fakeJournal{})
	if _, err := service.Run(context.Background(), RunOptions{
		Paths: paths, Since: time.Now(), Limit: 5,
	}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if _, err := os.Stat(paths.DigestJSON + ".corrupt"); err != nil {
		t.Fatalf("corrupt digest was not preserved: %v", err)
	}
}

func TestBrokenUsageDoesNotFail(t *testing.T) {
	paths := newPaths(t)
	if err := os.WriteFile(paths.UsageJSON, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	mailbox := &fakeMailbox{uidv: "1", messages: map[string]domain.Message{
		"1": testMessage(0, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)),
	}, uids: []string{"1"}}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, &fakeJournal{})
	if _, err := service.Run(context.Background(), RunOptions{
		Paths: paths, Since: time.Now(), Limit: 5,
	}); err != nil {
		t.Fatalf("run must survive broken usage.json: %v", err)
	}
}

func TestMarkReadIsIdempotent(t *testing.T) {
	paths := newPaths(t)
	digest := domain.Digest{
		Generated: "2026-12-05T20:00:00Z",
		Revision:  2,
		Total:     1,
		Items: []domain.Item{{
			Index: 1, UID: "500", MessageID: "<m500@x>", Importance: domain.ImportanceHigh,
			Category: domain.CategoryQuestion, Subject: "Тест", Summary: "Суть", From: "a@example.com",
			Date: "Fri, 05 Dec 2026 10:00:00 +0500", Link: "https://mail.google.com/x",
		}},
	}
	payload, _ := json.Marshal(digest)
	if err := os.WriteFile(paths.DigestJSON, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	jr := &fakeJournal{}
	service := newService(&fakeMailbox{}, &fakeModel{}, &recordingNotifier{}, jr)

	first, err := service.MarkRead(context.Background(), "500", paths, timewindow.Window{}, 15)
	if err != nil {
		t.Fatalf("mark: %v", err)
	}
	if first.Left != 0 || first.Already != 0 {
		t.Fatalf("first mark: %+v", first)
	}
	second, err := service.MarkRead(context.Background(), "500", paths, timewindow.Window{}, 15)
	if err != nil {
		t.Fatalf("second mark: %v", err)
	}
	if second.Already == 0 {
		t.Fatalf("second mark must be idempotent: %+v", second)
	}
	count, _ := jr.Count(context.Background())
	if count != 1 {
		t.Fatalf("journal entries=%d", count)
	}
	after := readDigestFile(t, paths.DigestJSON)
	if len(after.Items) != 0 || len(after.History) != 1 {
		t.Fatalf("items=%d history=%d", len(after.Items), len(after.History))
	}
	if _, err := service.MarkRead(context.Background(), "404", paths, timewindow.Window{}, 15); err == nil {
		t.Fatal("unknown uid must fail")
	}
}

func TestMarkAllReadMovesEveryCard(t *testing.T) {
	paths := newPaths(t)
	digest := domain.Digest{
		Generated: "2026-12-05T20:00:00Z",
		Revision:  2,
		Total:     2,
		Items: []domain.Item{
			{Index: 1, UID: "500", MessageID: "<m500@x>", Subject: "Первый"},
			{Index: 2, UID: "501", MessageID: "<m501@x>", Subject: "Второй"},
		},
	}
	payload, _ := json.Marshal(digest)
	if err := os.WriteFile(paths.DigestJSON, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	jr := &fakeJournal{}
	service := newService(&fakeMailbox{}, &fakeModel{}, &recordingNotifier{}, jr)

	result, err := service.MarkAllRead(context.Background(), paths, 15)
	if err != nil {
		t.Fatalf("mark all: %v", err)
	}
	if result.Marked != 2 || result.Left != 0 || result.Already != 0 {
		t.Fatalf("result = %+v", result)
	}
	if count, _ := jr.Count(context.Background()); count != 2 {
		t.Fatalf("journal entries=%d", count)
	}
	after := readDigestFile(t, paths.DigestJSON)
	if len(after.Items) != 0 || len(after.History) != 2 || after.Total != 0 ||
		after.Scanned != 0 || after.Target != 0 || !after.Complete {
		t.Fatalf("items=%d history=%d total=%d scanned=%d target=%d complete=%v",
			len(after.Items), len(after.History), after.Total, after.Scanned, after.Target, after.Complete)
	}
	second, err := service.MarkAllRead(context.Background(), paths, 15)
	if err != nil {
		t.Fatalf("second mark all: %v", err)
	}
	if second.Already == 0 {
		t.Fatalf("second call must be idempotent: %+v", second)
	}
}

func TestRunMergesPreviousDigestItems(t *testing.T) {
	paths := newPaths(t)
	previous := domain.Digest{
		Generated: "2026-12-05T18:00:00Z",
		Revision:  1,
		Complete:  true,
		Total:     1,
		Items: []domain.Item{{
			Index: 1, UID: "uid-old", MessageID: "<old@example.com>",
			Importance: domain.ImportanceHigh, Category: domain.CategoryImportant,
			Subject: "Старое письмо", Date: "Thu, 04 Dec 2026 10:00:00 +0500",
			Link: "https://mail.google.com/old",
		}},
	}
	payload, _ := json.Marshal(previous)
	if err := os.WriteFile(paths.DigestJSON, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	message := testMessage(1, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	mailbox := &fakeMailbox{
		uidv: "1", uids: []string{message.UID},
		messages: map[string]domain.Message{message.UID: message},
	}
	notifier := &recordingNotifier{}
	service := newService(mailbox, &fakeModel{}, notifier, &fakeJournal{})

	result, err := service.Run(context.Background(), RunOptions{
		Paths: paths, Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Limit: 10, DailyLimit: 120, ModelLabel: "test-model",
		DigestURL:    "http://127.0.0.1:47821/open/acc-test",
		AccountEmail: "user@example.com",
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(result.Items) != 2 {
		t.Fatalf("items=%d, want old and new", len(result.Items))
	}
	saved := readDigestFile(t, paths.DigestJSON)
	if len(saved.Items) != 2 {
		t.Fatalf("saved items=%d", len(saved.Items))
	}
	if len(notifier.titles) == 0 || !strings.Contains(notifier.titles[0], "user@example.com") {
		t.Fatalf("notification=%v, want the mailbox in the title", notifier.titles)
	}
	if len(notifier.messages) == 0 || notifier.messages[0] != "Открыть дайджест" {
		t.Fatalf("message=%v, want a readable action", notifier.messages)
	}
	if len(notifier.urls) == 0 || notifier.urls[0] != "http://127.0.0.1:47821/open/acc-test" {
		t.Fatalf("url=%v, want the account link", notifier.urls)
	}
}

func TestRunReportsPendingBeyondLimit(t *testing.T) {
	paths := newPaths(t)
	mailbox := &fakeMailbox{uidv: "1", messages: map[string]domain.Message{}}
	for i := 0; i < 15; i++ {
		message := testMessage(i, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
		mailbox.uids = append(mailbox.uids, message.UID)
		mailbox.messages[message.UID] = message
	}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, &fakeJournal{})

	result, err := service.Run(context.Background(), RunOptions{
		Paths:      paths,
		Since:      time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Limit:      10,
		DailyLimit: 120,
		ModelLabel: "test-model",
		DigestURL:  "http://127.0.0.1:47821/",
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Pending != 5 {
		t.Fatalf("pending=%d, want 5", result.Pending)
	}
	if digest := readDigestFile(t, paths.DigestJSON); digest.Pending != 5 {
		t.Fatalf("digest pending=%d, want 5", digest.Pending)
	}
}

func TestRunDeduplicatesMailbox(t *testing.T) {
	paths := newPaths(t)
	message := testMessage(0, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	mailbox := &fakeMailbox{
		uidv:     "1",
		uids:     []string{message.UID, message.UID},
		messages: map[string]domain.Message{message.UID: message},
	}
	jr := &fakeJournal{}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, jr)
	result, err := service.Run(context.Background(), RunOptions{Paths: paths, Since: time.Now(), Limit: 5})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(result.Items) != 1 {
		t.Fatalf("items=%d", len(result.Items))
	}
}

func TestRunResetsJournalOnUIDValidityChange(t *testing.T) {
	paths := newPaths(t)
	mailbox := &fakeMailbox{uidv: "2", messages: map[string]domain.Message{
		"u1": testMessage(0, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)),
	}, uids: []string{"u1"}}
	jr := &fakeJournal{uidValidity: "1", entries: []domain.HistoryEntry{{UID: "old"}}}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, jr)
	if _, err := service.Run(context.Background(), RunOptions{Paths: paths, Since: time.Now(), Limit: 5}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if jr.uidValidity != "2" {
		t.Fatalf("uidvalidity=%q", jr.uidValidity)
	}
	count, _ := jr.Count(context.Background())
	if count != 1 {
		t.Fatalf("old entries must be cleared, count=%d", count)
	}
}

func TestRenderMarkdownEscapesMailText(t *testing.T) {
	items := []domain.Item{{
		Index: 1, Importance: domain.ImportanceHigh, Subject: "[x](javascript:alert(1)) <b>",
		From: "a@example.com", Category: domain.CategoryQuestion, Summary: "*жирный*",
		Action: "`код`", Link: "https://mail.google.com/x",
	}}
	output := renderMarkdown(items, nil)
	if strings.Contains(output, "[x](javascript:") {
		t.Fatal("markdown link injection was not escaped")
	}
	if strings.Contains(output, "<b>") {
		t.Fatal("raw HTML was not escaped")
	}
	if !strings.Contains(output, "\\[x\\]") {
		t.Fatalf("expected escaped brackets:\n%s", output)
	}
}

func TestFilterByCutoff(t *testing.T) {
	local := func(day, hour int) string {
		return time.Date(2026, 12, day, hour, 0, 0, 0, time.Local).Format(time.RFC1123Z)
	}
	items := []domain.Item{
		{Subject: "old", Date: local(4, 10)},
		{Subject: "early", Date: local(5, 1)},
		{Subject: "new", Date: local(5, 10)},
		{Subject: "broken", Date: "не дата"},
	}
	visible := filterByCutoff(items, "2026-12-05")
	if len(visible) != 3 {
		t.Fatalf("visible=%d", len(visible))
	}
	if visible[0].Subject != "early" || visible[1].Subject != "new" || visible[2].Subject != "broken" {
		t.Fatalf("unexpected order: %+v", visible)
	}
}

func TestRunMailboxError(t *testing.T) {
	paths := newPaths(t)
	mailbox := &fakeMailbox{selectErr: errors.New("no connection")}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, &fakeJournal{})
	if _, err := service.Run(context.Background(), RunOptions{Paths: paths, Since: time.Now(), Limit: 5}); err == nil {
		t.Fatal("expected error")
	}
}

func TestRunWithoutJournal(t *testing.T) {
	service := New(Deps{})
	if _, err := service.Run(context.Background(), RunOptions{}); err == nil {
		t.Fatal("expected journal error")
	}
	if _, err := service.MarkRead(context.Background(), "1", Paths{}, timewindow.Window{}, 0); err == nil {
		t.Fatal("expected journal error")
	}
}

func readDigestFile(t *testing.T, path string) domain.Digest {
	t.Helper()
	digest, err := readDigest(path)
	if err != nil {
		t.Fatalf("digest read: %v", err)
	}
	return digest
}

func TestChunk(t *testing.T) {
	values := []int{1, 2, 3, 4, 5}
	parts := chunk(values, 2)
	if len(parts) != 3 || len(parts[0]) != 2 || len(parts[2]) != 1 {
		t.Fatalf("unexpected chunking: %+v", parts)
	}
}
