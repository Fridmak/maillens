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
	"github.com/Fridmak/maillens/internal/gmail"
	"github.com/Fridmak/maillens/internal/journal"
	"github.com/Fridmak/maillens/internal/notify"
	"github.com/Fridmak/maillens/internal/timewindow"
)

type fakeJournal struct {
	uidValidity string
	entries     []domain.HistoryEntry
	// seenIDs models the Message-ID table that survives Reset.
	seenIDs map[string]bool
	addErr  error
}

func (f *fakeJournal) UIDValidity(context.Context) (string, error) { return f.uidValidity, nil }
func (f *fakeJournal) SetUIDValidity(_ context.Context, value string) error {
	f.uidValidity = value
	return nil
}
func (f *fakeJournal) Reset(context.Context) error {
	// Only seenIDs survives: it models the durable mark table.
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
	result := make(map[string]bool, len(f.seenIDs))
	for id := range f.seenIDs {
		if canonical := journal.NormalizeMessageID(id); canonical != "" {
			result[canonical] = true
		}
	}
	for _, entry := range f.entries {
		if canonical := journal.NormalizeMessageID(entry.MessageID); canonical != "" {
			result[canonical] = true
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
	return f.store(entry, true)
}
func (f *fakeJournal) AddProcessed(ctx context.Context, entries []domain.HistoryEntry) (int, error) {
	return f.add(ctx, entries, false)
}
func (f *fakeJournal) AddMarked(ctx context.Context, entries []domain.HistoryEntry) (int, error) {
	return f.add(ctx, entries, true)
}

// add stores a batch in memory; remember controls the durable mark set.
func (f *fakeJournal) add(ctx context.Context, entries []domain.HistoryEntry, remember bool) (int, error) {
	if f.addErr != nil {
		return 0, f.addErr
	}
	inserted := 0
	for _, entry := range entries {
		created, err := f.store(entry, remember)
		if err != nil {
			return inserted, err
		}
		if created {
			inserted++
		}
	}
	return inserted, nil
}

// store models one journal row; remember mirrors the durable mark table.
func (f *fakeJournal) store(entry domain.HistoryEntry, remember bool) (bool, error) {
	if remember {
		f.remember(entry.MessageID)
	}
	for i := range f.entries {
		sameUID := f.entries[i].UID == entry.UID
		canonicalEntry := journal.NormalizeMessageID(entry.MessageID)
		sameID := canonicalEntry != "" && canonicalEntry == journal.NormalizeMessageID(f.entries[i].MessageID)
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
			if f.entries[i].GmailID == "" {
				f.entries[i].GmailID = entry.GmailID
			}
			return false, nil
		}
	}
	f.entries = append(f.entries, entry)
	return true, nil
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

func (f *fakeJournal) MissingGmailIDs(_ context.Context, limit int) ([]string, error) {
	var uids []string
	for _, entry := range f.entries {
		if entry.GmailID == "" && entry.UID != "" {
			uids = append(uids, entry.UID)
		}
	}
	if limit > 0 && len(uids) > limit {
		uids = uids[:limit]
	}
	return uids, nil
}

func (f *fakeJournal) SetGmailIDs(_ context.Context, refs map[string]gmail.Ref) error {
	for i := range f.entries {
		ref, ok := refs[f.entries[i].UID]
		if !ok {
			continue
		}
		f.entries[i].GmailID = ref.ID
		f.entries[i].Link = ref.Link
	}
	return nil
}

// remember stores a Message-ID the way the SQLite journal does: the set
// outlives Reset.
func (f *fakeJournal) remember(messageID string) {
	if messageID == "" {
		return
	}
	if f.seenIDs == nil {
		f.seenIDs = make(map[string]bool)
	}
	f.seenIDs[journal.NormalizeMessageID(messageID)] = true
}

func testMessage(index int, date time.Time) domain.Message {
	return domain.Message{
		UID:       "uid-" + strconv.Itoa(index),
		MessageID: "m" + strconv.Itoa(index) + "@example.com",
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

// resolvingMailbox adds the optional Gmail backfill capability to a fake.
type resolvingMailbox struct {
	*fakeMailbox
	refs map[string]gmail.Ref
	err  error
}

func (m *resolvingMailbox) GmailRefs(context.Context, []string) (map[string]gmail.Ref, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.refs, nil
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

// cancelingModel cancels the run while pretending the model failed, which is
// the shape of a request stopped by the user during classification.
type cancelingModel struct {
	cancel context.CancelFunc
}

func (m cancelingModel) Complete(context.Context, string) (Completion, error) {
	m.cancel()
	return Completion{}, errors.New("model failed")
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
	if got := notificationTitle("user@example.com", 3, 2, notify.LevelLow); got != "user@example.com: 3 новых письма, важных 2" {
		t.Fatalf("title = %q", got)
	}
	if got := notificationTitle("", 1, 0, notify.LevelMedium); got != "Почта: 1 новое письмо, важных 0" {
		t.Fatalf("fallback title = %q", got)
	}
	if got := notificationTitle("user@example.com", 5, 5, notify.LevelHigh); got != "user@example.com: 5 важных писем" {
		t.Fatalf("high-only title = %q", got)
	}
	if got := notificationTitle("user@example.com", 2, 2, notify.LevelHigh); got != "user@example.com: 2 важных письма" {
		t.Fatalf("high-only plural title = %q", got)
	}
	long := notificationTitle("very.long.mailbox.name@some-company.example", 3, 2, notify.LevelLow)
	if !strings.Contains(long, "…") || strings.Contains(long, "some-company.example") {
		t.Fatalf("long title was not shortened: %q", long)
	}
}

func TestNotifyCardsFiltersByLevel(t *testing.T) {
	items := []domain.Item{
		{UID: "1", Importance: domain.ImportanceHigh},
		{UID: "2", Importance: domain.ImportanceMedium},
		{UID: "3", Importance: domain.ImportanceLow},
	}
	uids := func(list []domain.Item) string {
		parts := make([]string, 0, len(list))
		for _, item := range list {
			parts = append(parts, item.UID)
		}
		return strings.Join(parts, ",")
	}
	if got := uids(notifyCards(items, notify.LevelHigh)); got != "1" {
		t.Errorf("high = %q", got)
	}
	if got := uids(notifyCards(items, notify.LevelMedium)); got != "1,2" {
		t.Errorf("medium = %q", got)
	}
	if got := uids(notifyCards(items, notify.LevelLow)); got != "1,2,3" {
		t.Errorf("low = %q", got)
	}
	if got := notifyCards(items, notify.LevelOff); len(got) != 0 {
		t.Errorf("off returned %d cards", len(got))
	}
	if got := notifyCards(nil, notify.LevelLow); got != nil {
		t.Errorf("empty input returned %#v", got)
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

func newService(mailbox Mailbox, model *fakeModel, notifier *recordingNotifier, jr *fakeJournal) *Service {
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

func TestRunCancellationStopsBeforeStateChanges(t *testing.T) {
	paths := newPaths(t)
	previous := domain.Digest{
		Generated: "2026-12-05T18:00:00Z",
		Revision:  3,
		Items:     []domain.Item{{Index: 1, UID: "old", Subject: "Прошлый дайджест"}},
	}
	writeDigest(t, paths, previous)
	beforeDigest, err := os.ReadFile(paths.DigestJSON)
	if err != nil {
		t.Fatal(err)
	}
	usage := []byte(`{"daily":{"date":"2026-12-05","emails":5,"tokens":0,"cost":0}}`)
	if err := os.WriteFile(paths.UsageJSON, usage, 0o600); err != nil {
		t.Fatal(err)
	}

	message := testMessage(0, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	mailbox := &fakeMailbox{
		uidv: "1", uids: []string{message.UID},
		messages: map[string]domain.Message{message.UID: message},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	notifier := &recordingNotifier{}
	jr := &fakeJournal{}
	service := New(Deps{
		Mailboxes:    func(context.Context) (Mailbox, error) { return mailbox, nil },
		Model:        cancelingModel{cancel: cancel},
		ParseItems:   parseFromMessages,
		Local:        localClassifier,
		BuildPrompt:  buildPrompt,
		Instructions: func() (string, error) { return "инструкция", nil },
		Renderer:     func(domain.Digest, []domain.HistoryEntry) string { return "page" },
		Notifier:     notifier,
		Journal:      jr,
		Now:          func() time.Time { return time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC) },
	})

	_, err = service.Run(ctx, RunOptions{
		Paths: paths, Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Limit: 5, DailyLimit: 120, ModelLabel: "test-model",
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v, want context.Canceled instead of a local fallback run", err)
	}
	afterDigest, err := os.ReadFile(paths.DigestJSON)
	if err != nil {
		t.Fatalf("digest must stay: %v", err)
	}
	if string(afterDigest) != string(beforeDigest) {
		t.Fatal("a canceled run rewrote the digest")
	}
	afterUsage, err := os.ReadFile(paths.UsageJSON)
	if err != nil {
		t.Fatalf("usage must stay: %v", err)
	}
	if string(afterUsage) != string(usage) {
		t.Fatal("a canceled run rewrote usage")
	}
	if len(notifier.titles) != 0 {
		t.Fatalf("notifications=%v, a canceled run must stay silent", notifier.titles)
	}
	if count, _ := jr.Count(context.Background()); count != 0 {
		t.Fatalf("journal entries=%d, cancellation must not journal cards", count)
	}
}

// failingMeterModel reports a failed call that still reached the provider.
type failingMeterModel struct {
	tokens int
	cost   float64
}

func (m failingMeterModel) Complete(context.Context, string) (Completion, error) {
	return Completion{Tokens: m.tokens, Cost: m.cost}, errors.New("model failed")
}

// failingAfterFirstModel answers the first call and fails afterwards.
type failingAfterFirstModel struct {
	calls int
}

func (m *failingAfterFirstModel) Complete(context.Context, string) (Completion, error) {
	m.calls++
	if m.calls > 1 {
		return Completion{}, errors.New("model failed")
	}
	return Completion{Content: "model", Tokens: 5, Cost: 0.02}, nil
}

// summarizedClassifier returns local cards whose summary names the classifier,
// so a test can tell a model card from a local one.
func summarizedClassifier(summary string) LocalClassifier {
	return func(messages []domain.Message) []domain.Item {
		items := localClassifier(messages)
		for i := range items {
			items[i].Summary = summary
		}
		return items
	}
}

// usageTotals is the daily part of usage.json.
type usageTotals struct {
	Tokens int
	Cost   float64
}

// readUsageTotals reads the daily token and cost totals from usage.json.
func readUsageTotals(t *testing.T, path string) usageTotals {
	t.Helper()
	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read usage: %v", err)
	}
	var usage struct {
		Daily struct {
			Tokens int     `json:"tokens"`
			Cost   float64 `json:"cost"`
		} `json:"daily"`
	}
	if err := json.Unmarshal(payload, &usage); err != nil {
		t.Fatalf("decode usage: %v", err)
	}
	return usageTotals{Tokens: usage.Daily.Tokens, Cost: usage.Daily.Cost}
}

// readLastUsageEntry reads the last usage.log line.
func readLastUsageEntry(t *testing.T, path string) usageLogEntry {
	t.Helper()
	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read usage log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(payload)), "\n")
	var entry usageLogEntry
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &entry); err != nil {
		t.Fatalf("decode usage log: %v", err)
	}
	return entry
}

// usageLogEntry is the subset of one usage.log line asserted by the tests.
type usageLogEntry struct {
	Tokens int     `json:"tokens"`
	Cost   float64 `json:"cost"`
	Source string  `json:"source"`
}

func TestRunTokenBudgetSpansPages(t *testing.T) {
	paths := newPaths(t)
	mailbox := &fakeMailbox{uidv: "1", messages: map[string]domain.Message{}}
	for i := 0; i < 2; i++ {
		message := testMessage(i, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
		mailbox.uids = append(mailbox.uids, message.UID)
		mailbox.messages[message.UID] = message
	}
	model := &fakeModel{}
	service := New(Deps{
		Mailboxes: func(context.Context) (Mailbox, error) { return mailbox, nil },
		Model:     model,
		ParseItems: func(_ string, messages []domain.Message) ([]domain.Item, error) {
			return summarizedClassifier("model")(messages), nil
		},
		Local:        summarizedClassifier("local"),
		BuildPrompt:  buildPrompt,
		Instructions: func() (string, error) { return "инструкция", nil },
		Renderer:     func(domain.Digest, []domain.HistoryEntry) string { return "page" },
		Journal:      &fakeJournal{},
		Now:          func() time.Time { return time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC) },
	})

	result, err := service.Run(context.Background(), RunOptions{
		Paths: paths, Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Limit: 5, PageSize: 1, BatchSize: 1, DailyLimit: 120,
		LimitTokens: true, TokenBudget: 10, ModelLabel: "test-model",
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if model.calls != 1 {
		t.Fatalf("model calls=%d, the second page must not get a fresh token budget", model.calls)
	}
	if len(result.Items) != 2 {
		t.Fatalf("items=%d", len(result.Items))
	}
	if result.Items[0].Summary != "model" || result.Items[1].Summary != "local" {
		t.Fatalf("summaries=%q,%q, want the first page from the model and the second from the fallback",
			result.Items[0].Summary, result.Items[1].Summary)
	}
	if totals := readUsageTotals(t, paths.UsageJSON); totals.Tokens != 10 {
		t.Fatalf("usage tokens=%d, want the run-wide total 10", totals.Tokens)
	}
	if result.Source != "llm" {
		t.Fatalf("source=%q, one model card must keep the model source", result.Source)
	}
}

func TestRunCountsUsageOfFailedModelCall(t *testing.T) {
	paths := newPaths(t)
	message := testMessage(0, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	mailbox := &fakeMailbox{
		uidv: "1", uids: []string{message.UID},
		messages: map[string]domain.Message{message.UID: message},
	}
	service := New(Deps{
		Mailboxes:    func(context.Context) (Mailbox, error) { return mailbox, nil },
		Model:        failingMeterModel{tokens: 40, cost: 0.25},
		ParseItems:   parseFromMessages,
		Local:        localClassifier,
		BuildPrompt:  buildPrompt,
		Instructions: func() (string, error) { return "инструкция", nil },
		Renderer:     func(domain.Digest, []domain.HistoryEntry) string { return "page" },
		Journal:      &fakeJournal{},
		Now:          func() time.Time { return time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC) },
	})

	result, err := service.Run(context.Background(), RunOptions{
		Paths: paths, Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Limit: 5, DailyLimit: 120, ModelLabel: "test-model",
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Source != "local" {
		t.Fatalf("source=%q, a failed model answer must fall back", result.Source)
	}
	if totals := readUsageTotals(t, paths.UsageJSON); totals.Tokens != 40 || totals.Cost != 0.25 {
		t.Fatalf("usage=%+v, the failed attempt must be counted", totals)
	}
	entry := readLastUsageEntry(t, paths.UsageLog)
	if entry.Tokens != 40 || entry.Cost != 0.25 || entry.Source != "local" {
		t.Fatalf("usage log=%+v, the failed attempt must be logged", entry)
	}
}

func TestRunMixedResultKeepsModelMode(t *testing.T) {
	paths := newPaths(t)
	mailbox := &fakeMailbox{uidv: "1", messages: map[string]domain.Message{}}
	for i := 0; i < 2; i++ {
		message := testMessage(i, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
		mailbox.uids = append(mailbox.uids, message.UID)
		mailbox.messages[message.UID] = message
	}
	model := &failingAfterFirstModel{}
	service := New(Deps{
		Mailboxes:    func(context.Context) (Mailbox, error) { return mailbox, nil },
		Model:        model,
		ParseItems:   parseFromMessages,
		Local:        summarizedClassifier("local"),
		BuildPrompt:  buildPrompt,
		Instructions: func() (string, error) { return "инструкция", nil },
		Renderer:     func(domain.Digest, []domain.HistoryEntry) string { return "page" },
		Journal:      &fakeJournal{},
		Now:          func() time.Time { return time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC) },
	})

	result, err := service.Run(context.Background(), RunOptions{
		Paths: paths, Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Limit: 5, PageSize: 1, BatchSize: 1, DailyLimit: 120, ModelLabel: "test-model",
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if model.calls != 2 {
		t.Fatalf("model calls=%d, want the second page to fall back", model.calls)
	}
	if result.Source != "llm" {
		t.Fatalf("source=%q, one model card must keep the model source", result.Source)
	}
	saved := readDigestFile(t, paths.DigestJSON)
	if saved.Source != "llm" || saved.Mode != "модель test-model" {
		t.Fatalf("digest source=%q mode=%q, a mixed run must not look local", saved.Source, saved.Mode)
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

func TestRunNotifiesOnlyAboutNewCards(t *testing.T) {
	paths := newPaths(t)
	first := testMessage(0, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	mailbox := &fakeMailbox{
		uidv: "1", uids: []string{first.UID},
		messages: map[string]domain.Message{first.UID: first},
	}
	notifier := &recordingNotifier{}
	jr := &fakeJournal{}
	service := New(Deps{
		Mailboxes: func(context.Context) (Mailbox, error) { return mailbox, nil },
		Local:     localClassifier,
		Renderer:  func(domain.Digest, []domain.HistoryEntry) string { return "page" },
		Notifier:  notifier,
		Journal:   jr,
		Now:       func() time.Time { return time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC) },
	})
	opts := RunOptions{
		Paths: paths, Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Limit: 5,
	}

	if _, err := service.Run(context.Background(), opts); err != nil {
		t.Fatalf("first run: %v", err)
	}
	if len(notifier.titles) != 1 {
		t.Fatalf("notifications=%d, want one for the first local card", len(notifier.titles))
	}

	// Locally classified cards are not journaled, so the same card is fresh
	// again. Without the previous-digest comparison this run would notify too.
	if _, err := service.Run(context.Background(), opts); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if len(notifier.titles) != 1 {
		t.Fatalf("notifications=%d, the repeated local card must not notify again", len(notifier.titles))
	}

	second := testMessage(1, time.Date(2026, 12, 5, 11, 0, 0, 0, time.UTC))
	mailbox.uids = append(mailbox.uids, second.UID)
	mailbox.messages[second.UID] = second
	if _, err := service.Run(context.Background(), opts); err != nil {
		t.Fatalf("third run: %v", err)
	}
	if len(notifier.titles) != 2 {
		t.Fatalf("notifications=%d, a genuinely new local card must notify", len(notifier.titles))
	}
	if !strings.Contains(notifier.titles[1], "1 новое письмо") {
		t.Fatalf("title=%q, want only the new card counted", notifier.titles[1])
	}
}

func TestRunRespectsNotificationLevel(t *testing.T) {
	medium := func(messages []domain.Message) []domain.Item {
		items := localClassifier(messages)
		for i := range items {
			items[i].Importance = domain.ImportanceMedium
		}
		return items
	}
	run := func(level notify.Level) *recordingNotifier {
		t.Helper()
		paths := newPaths(t)
		first := testMessage(0, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
		mailbox := &fakeMailbox{
			uidv: "1", uids: []string{first.UID},
			messages: map[string]domain.Message{first.UID: first},
		}
		notifier := &recordingNotifier{}
		service := New(Deps{
			Mailboxes: func(context.Context) (Mailbox, error) { return mailbox, nil },
			Local:     medium,
			Renderer:  func(domain.Digest, []domain.HistoryEntry) string { return "page" },
			Notifier:  notifier,
			Journal:   &fakeJournal{},
			Now:       func() time.Time { return time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC) },
		})
		if _, err := service.Run(context.Background(), RunOptions{
			Paths:  paths,
			Since:  time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
			Limit:  5,
			Notify: level,
		}); err != nil {
			t.Fatalf("run at %q: %v", level, err)
		}
		return notifier
	}

	if got := run(notify.LevelHigh); len(got.titles) != 0 {
		t.Fatalf("high level notified about a medium card: %v", got.titles)
	}
	if got := run(notify.LevelOff); len(got.titles) != 0 {
		t.Fatalf("off level notified: %v", got.titles)
	}
	got := run(notify.LevelMedium)
	if len(got.titles) != 1 {
		t.Fatalf("medium level notifications = %v", got.titles)
	}
	if !strings.Contains(got.titles[0], "1 новое письмо") {
		t.Fatalf("title = %q", got.titles[0])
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

	first, err := service.MarkRead(context.Background(), paths, MarkRequest{UIDs: []string{"500"}}, 15)
	if err != nil {
		t.Fatalf("mark: %v", err)
	}
	if first.Left != 0 || first.Already != 0 || first.Item.UID != "500" {
		t.Fatalf("first mark: %+v", first)
	}
	second, err := service.MarkRead(context.Background(), paths, MarkRequest{UIDs: []string{"500"}}, 15)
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
	if _, err := service.MarkRead(context.Background(), paths, MarkRequest{UIDs: []string{"404"}}, 15); err == nil {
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

func TestRunReusesCollidingUIDAfterValidityChange(t *testing.T) {
	paths := newPaths(t)
	message := testMessage(5, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	message.UID = "7"
	mailbox := &fakeMailbox{
		uidv: "2", uids: []string{"7"},
		messages: map[string]domain.Message{"7": message},
	}
	jr := &fakeJournal{
		uidValidity: "1",
		entries:     []domain.HistoryEntry{{UID: "7", MessageID: "<stale@example.com>", Subject: "Старое"}},
	}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, jr)

	result, err := service.Run(context.Background(), RunOptions{Paths: paths, Since: time.Now(), Limit: 5})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(result.Items) != 1 || result.Items[0].MessageID != message.MessageID {
		t.Fatalf("items=%+v, the reused UID was filtered by the old journal", result.Items)
	}
	history, _ := jr.History(context.Background(), 0)
	if len(history) != 1 || history[0].MessageID != message.MessageID {
		t.Fatalf("journal=%+v, want only the new letter", history)
	}
}

func TestRunKeepsMessageIDDedupAcrossValidityChange(t *testing.T) {
	paths := newPaths(t)
	message := testMessage(0, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	message.UID = "8"
	mailbox := &fakeMailbox{
		uidv: "2", uids: []string{"8"},
		messages: map[string]domain.Message{"8": message},
	}
	jr := &fakeJournal{
		uidValidity: "1",
		entries:     []domain.HistoryEntry{{UID: "7", MessageID: message.MessageID, Subject: "Уже прочитано"}},
		seenIDs:     map[string]bool{message.MessageID: true},
	}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, jr)

	result, err := service.Run(context.Background(), RunOptions{Paths: paths, Since: time.Now(), Limit: 5})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(result.Items) != 0 {
		t.Fatalf("items=%+v, the same Message-ID returned after the UID reset", result.Items)
	}
	if count, _ := jr.Count(context.Background()); count != 0 {
		t.Fatalf("journal entries=%d, the stale UID row must be cleared", count)
	}
}

func TestRunBackfillsStoredGmailIDs(t *testing.T) {
	paths := newPaths(t)
	const uid = "7"
	previous := domain.Digest{
		Generated:   "2026-12-05T18:00:00Z",
		Revision:    1,
		UIDValidity: "1",
		Items: []domain.Item{{
			Index: 1, UID: uid, MessageID: "old@example.com", From: "Sender <sender@example.com>",
			Subject: "Старое письмо", Date: "Fri, 05 Dec 2026 10:00:00 +0500",
			Link: "https://mail.google.com/mail/?authuser=user%40example.com#search/rfc822msgid%3Aold%40example.com",
		}},
	}
	payload, _ := json.Marshal(previous)
	if err := os.WriteFile(paths.DigestJSON, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	ref := gmail.Ref{
		ID:   "1a2604d840ccc7e3",
		Link: gmail.DirectLink("1a2604d840ccc7e3", "user@example.com"),
	}
	jr := &fakeJournal{
		uidValidity: "1",
		entries: []domain.HistoryEntry{{
			UID: uid, MessageID: "old@example.com", From: "Sender <sender@example.com>",
			Subject: "Старое письмо", Link: previous.Items[0].Link,
			Processed: "2026-12-05T18:00:00Z",
		}},
	}
	mailbox := &resolvingMailbox{
		fakeMailbox: &fakeMailbox{uidv: "1", messages: map[string]domain.Message{}},
		refs:        map[string]gmail.Ref{uid: ref},
	}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, jr)

	result, err := service.Run(context.Background(), RunOptions{
		Paths: paths, Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Limit: 5,
		AccountEmail: "user@example.com",
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(result.Items) != 1 || result.Items[0].GmailID != ref.ID || result.Items[0].Link != ref.Link {
		t.Fatalf("items=%+v, want the direct link", result.Items)
	}
	saved := readDigestFile(t, paths.DigestJSON)
	if len(saved.Items) != 1 || saved.Items[0].GmailID != ref.ID || saved.Items[0].Link != ref.Link {
		t.Fatalf("saved items=%+v, want the direct link", saved.Items)
	}
	history, _ := jr.History(context.Background(), 0)
	if len(history) != 1 || history[0].GmailID != ref.ID || history[0].Link != ref.Link {
		t.Fatalf("history=%+v, want the direct link", history)
	}
}

func TestRunKeepsSearchLinksWhenGmailResolutionFails(t *testing.T) {
	paths := newPaths(t)
	const uid = "7"
	searchLink := "https://mail.google.com/mail/?authuser=user%40example.com#search/rfc822msgid%3Aold%40example.com"
	previous := domain.Digest{
		Generated:   "2026-12-05T18:00:00Z",
		Revision:    1,
		UIDValidity: "1",
		Items: []domain.Item{{
			Index: 1, UID: uid, MessageID: "old@example.com", Subject: "Старое",
			Date: "Fri, 05 Dec 2026 10:00:00 +0500", Link: searchLink,
		}},
	}
	payload, _ := json.Marshal(previous)
	if err := os.WriteFile(paths.DigestJSON, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	jr := &fakeJournal{
		uidValidity: "1",
		entries:     []domain.HistoryEntry{{UID: uid, MessageID: "old@example.com", Subject: "Старое", Link: searchLink}},
	}
	mailbox := &resolvingMailbox{
		fakeMailbox: &fakeMailbox{uidv: "1", messages: map[string]domain.Message{}},
		err:         errors.New("network is down"),
	}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, jr)

	result, err := service.Run(context.Background(), RunOptions{
		Paths: paths, Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Limit: 5,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(result.Items) != 1 || result.Items[0].Link != searchLink || result.Items[0].GmailID != "" {
		t.Fatalf("items=%+v, the old link must survive a network failure", result.Items)
	}
}

func TestRunDropsPreviousCardsOnValidityChange(t *testing.T) {
	paths := newPaths(t)
	previous := domain.Digest{
		Generated:   "2026-12-05T18:00:00Z",
		Revision:    4,
		UIDValidity: "1",
		Items: []domain.Item{{
			Index: 1, UID: "7", MessageID: "<stale@example.com>", Subject: "Старое",
			Date: "Fri, 05 Dec 2026 10:00:00 +0500", Link: "https://mail.google.com/old",
		}},
	}
	payload, _ := json.Marshal(previous)
	if err := os.WriteFile(paths.DigestJSON, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	message := testMessage(5, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	message.UID = "7"
	mailbox := &fakeMailbox{
		uidv: "2", uids: []string{"7"},
		messages: map[string]domain.Message{"7": message},
	}
	jr := &fakeJournal{uidValidity: "1"}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, jr)

	result, err := service.Run(context.Background(), RunOptions{Paths: paths, Since: time.Now(), Limit: 5})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(result.Items) != 1 || result.Items[0].MessageID != message.MessageID {
		t.Fatalf("items=%+v, the previous card merged into the new digest", result.Items)
	}
	saved := readDigestFile(t, paths.DigestJSON)
	if len(saved.Items) != 1 || saved.Items[0].MessageID != message.MessageID {
		t.Fatalf("saved items=%+v", saved.Items)
	}
	if saved.UIDValidity != "2" {
		t.Fatalf("uidvalidity=%q", saved.UIDValidity)
	}
}

func TestRunDropsPreviousCardsWithoutNewMailOnValidityChange(t *testing.T) {
	paths := newPaths(t)
	previous := domain.Digest{
		Generated:   "2026-12-05T18:00:00Z",
		Revision:    4,
		UIDValidity: "1",
		Items: []domain.Item{{
			Index: 1, UID: "7", MessageID: "<stale@example.com>", Subject: "Старое",
			Date: "Fri, 05 Dec 2026 10:00:00 +0500",
		}},
	}
	payload, _ := json.Marshal(previous)
	if err := os.WriteFile(paths.DigestJSON, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	mailbox := &fakeMailbox{uidv: "2"}
	jr := &fakeJournal{uidValidity: "1"}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, jr)

	if _, err := service.Run(context.Background(), RunOptions{Paths: paths, Since: time.Now(), Limit: 5}); err != nil {
		t.Fatalf("run: %v", err)
	}
	saved := readDigestFile(t, paths.DigestJSON)
	if len(saved.Items) != 0 || saved.Total != 0 {
		t.Fatalf("items=%d total=%d, old cards survived the UIDVALIDITY change", len(saved.Items), saved.Total)
	}
	if saved.UIDValidity != "2" {
		t.Fatalf("uidvalidity=%q", saved.UIDValidity)
	}
}

func TestRunInvalidatesDigestBeforeFailedSearch(t *testing.T) {
	paths := newPaths(t)
	writeDigest(t, paths, domain.Digest{
		Generated:   "2026-12-05T18:00:00Z",
		Revision:    4,
		UIDValidity: "1",
		Items: []domain.Item{{
			Index: 1, UID: "3", MessageID: "<stale@example.com>", Subject: "Старое",
			Date: "Fri, 05 Dec 2026 10:00:00 +0500",
		}},
	})
	mailbox := &fakeMailbox{uidv: "2", searchErr: errors.New("search failed")}
	jr := &fakeJournal{uidValidity: "1"}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, jr)
	opts := RunOptions{
		Paths: paths, Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Limit: 5,
	}

	if _, err := service.Run(context.Background(), opts); err == nil {
		t.Fatal("the failed search must surface")
	}
	if jr.uidValidity != "2" {
		t.Fatalf("uidvalidity=%q, the reset must be recorded before the search", jr.uidValidity)
	}
	if _, err := os.Stat(paths.DigestJSON); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale digest survived the reset: %v", err)
	}

	// The next run sees the same UIDVALIDITY and would not reset again. The
	// old card must not come back through the previous digest.
	message := testMessage(5, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	message.UID = "7"
	mailbox.searchErr = nil
	mailbox.uids = []string{"7"}
	mailbox.messages = map[string]domain.Message{"7": message}
	result, err := service.Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if len(result.Items) != 1 || result.Items[0].UID != "7" {
		t.Fatalf("items=%+v, a card from the previous validity was merged", result.Items)
	}
	saved := readDigestFile(t, paths.DigestJSON)
	if len(saved.Items) != 1 || saved.Items[0].UID != "7" || saved.UIDValidity != "2" {
		t.Fatalf("saved items=%+v uidvalidity=%q", saved.Items, saved.UIDValidity)
	}
}

func TestRunWritesDigestBeforeJournalFailure(t *testing.T) {
	paths := newPaths(t)
	message := testMessage(0, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	mailbox := &fakeMailbox{
		uidv: "1", uids: []string{message.UID},
		messages: map[string]domain.Message{message.UID: message},
	}
	jr := &fakeJournal{addErr: errors.New("journal unavailable")}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, jr)

	if _, err := service.Run(context.Background(), RunOptions{Paths: paths, Since: time.Now(), Limit: 5}); err == nil {
		t.Fatal("expected the journal error to surface")
	}
	saved := readDigestFile(t, paths.DigestJSON)
	if len(saved.Items) != 1 || saved.Items[0].UID != message.UID {
		t.Fatalf("digest items=%+v, the card must survive a journal failure", saved.Items)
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
	if _, err := service.MarkRead(context.Background(), Paths{}, MarkRequest{UIDs: []string{"1"}}, 0); err == nil {
		t.Fatal("expected journal error")
	}
}

// TestRunRequiresDependencies proves that Run reports a missing required
// collaborator instead of panicking on nil. Model stays optional.
func TestRunRequiresDependencies(t *testing.T) {
	mailboxes := func(context.Context) (Mailbox, error) { return &fakeMailbox{}, nil }
	cases := []struct {
		name string
		deps Deps
		want string
	}{
		{
			name: "journal",
			deps: Deps{Local: localClassifier, Mailboxes: mailboxes},
			want: "journal is not configured",
		},
		{
			name: "local classifier",
			deps: Deps{Journal: &fakeJournal{}, Mailboxes: mailboxes},
			want: "local classifier is not configured",
		},
		{
			name: "mailboxes",
			deps: Deps{Journal: &fakeJournal{}, Local: localClassifier},
			want: "mailbox factory is not configured",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := New(testCase.deps).Run(context.Background(), RunOptions{})
			if err == nil || !strings.Contains(err.Error(), testCase.want) {
				t.Fatalf("error = %v, want %q", err, testCase.want)
			}
		})
	}
}

func TestRunReturnsUnmarkedCardAfterValidityChange(t *testing.T) {
	paths := newPaths(t)
	message := testMessage(0, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	message.UID = "7"
	mailbox := &fakeMailbox{
		uidv: "1", uids: []string{"7"},
		messages: map[string]domain.Message{"7": message},
	}
	jr := &fakeJournal{}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, jr)
	opts := RunOptions{Paths: paths, Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Limit: 5}

	if result, err := service.Run(context.Background(), opts); err != nil || len(result.Items) != 1 {
		t.Fatalf("first run: items=%d err=%v", len(result.Items), err)
	}

	// The mailbox renumbers its UIDs. The letter was shown but never marked,
	// so it must return under the new UID.
	message.UID = "8"
	mailbox.uidv = "2"
	mailbox.uids = []string{"8"}
	mailbox.messages = map[string]domain.Message{"8": message}

	result, err := service.Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if len(result.Items) != 1 || result.Items[0].UID != "8" {
		t.Fatalf("items=%+v, an unmarked card must return after the UID reset", result.Items)
	}
}

func TestRunKeepsMarkedCardAfterValidityChange(t *testing.T) {
	paths := newPaths(t)
	message := testMessage(0, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	message.UID = "7"
	mailbox := &fakeMailbox{
		uidv: "1", uids: []string{"7"},
		messages: map[string]domain.Message{"7": message},
	}
	jr := &fakeJournal{}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, jr)
	opts := RunOptions{Paths: paths, Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Limit: 5}

	if _, err := service.Run(context.Background(), opts); err != nil {
		t.Fatalf("first run: %v", err)
	}
	if _, err := service.MarkManyRead(context.Background(), paths, MarkRequest{UIDs: []string{"7"}}, 15); err != nil {
		t.Fatalf("mark: %v", err)
	}

	message.UID = "8"
	mailbox.uidv = "2"
	mailbox.uids = []string{"8"}
	mailbox.messages = map[string]domain.Message{"8": message}

	result, err := service.Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if len(result.Items) != 0 {
		t.Fatalf("items=%+v, a marked letter returned after the UID reset", result.Items)
	}
	if result.Pending != 0 {
		t.Fatalf("pending=%d, a marked letter is not waiting", result.Pending)
	}
}

func TestRunPendingCountsFailedFetch(t *testing.T) {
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
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, &fakeJournal{})

	result, err := service.Run(context.Background(), RunOptions{
		Paths: paths, Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Limit: 5,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(result.Items) != 2 || result.Pending != 1 {
		t.Fatalf("items=%d pending=%d, a failed fetch must stay waiting", len(result.Items), result.Pending)
	}
	if digest := readDigestFile(t, paths.DigestJSON); digest.Pending != 1 {
		t.Fatalf("digest pending=%d, want 1", digest.Pending)
	}
}

func TestRunNoMessagesWritesPending(t *testing.T) {
	paths := newPaths(t)
	mailbox := &fakeMailbox{
		uidv:     "1",
		uids:     []string{"1", "2"},
		messages: map[string]domain.Message{},
		failures: map[string]error{"1": errors.New("fetch failed"), "2": errors.New("fetch failed")},
	}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, &fakeJournal{})

	result, err := service.Run(context.Background(), RunOptions{
		Paths: paths, Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Limit: 5,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(result.Items) != 0 || result.Pending != 2 {
		t.Fatalf("items=%d pending=%d", len(result.Items), result.Pending)
	}
	saved := readDigestFile(t, paths.DigestJSON)
	if saved.Pending != 2 {
		t.Fatalf("digest pending=%d, the empty branch must store the waiting count", saved.Pending)
	}
	if !strings.Contains(saved.Note, "Новых писем нет") {
		t.Fatalf("note=%q", saved.Note)
	}
}

func TestRunPendingIgnoresMessageIDDuplicates(t *testing.T) {
	paths := newPaths(t)
	duplicate := testMessage(0, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	fresh := testMessage(1, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	mailbox := &fakeMailbox{
		uidv: "1",
		uids: []string{duplicate.UID, fresh.UID},
		messages: map[string]domain.Message{
			duplicate.UID: duplicate,
			fresh.UID:     fresh,
		},
	}
	jr := &fakeJournal{seenIDs: map[string]bool{duplicate.MessageID: true}}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, jr)

	result, err := service.Run(context.Background(), RunOptions{
		Paths: paths, Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Limit: 5,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(result.Items) != 1 || result.Items[0].MessageID != fresh.MessageID {
		t.Fatalf("items=%+v, want only the fresh letter", result.Items)
	}
	if result.Pending != 0 {
		t.Fatalf("pending=%d, a Message-ID duplicate is not waiting", result.Pending)
	}
}

func TestRunPendingIgnoresMailOutsideWindow(t *testing.T) {
	paths := newPaths(t)
	zone := time.UTC
	window, err := timewindow.Resolve(time.Now(), zone, "2026-12-05", 7)
	if err != nil {
		t.Fatal(err)
	}
	old := testMessage(0, time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC))
	kept := testMessage(1, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	mailbox := &fakeMailbox{
		uidv: "1",
		uids: []string{old.UID, kept.UID},
		messages: map[string]domain.Message{
			old.UID:  old,
			kept.UID: kept,
		},
	}
	service := newService(mailbox, &fakeModel{}, &recordingNotifier{}, &fakeJournal{})

	result, err := service.Run(context.Background(), RunOptions{
		Paths: paths, Window: window, Limit: 5,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(result.Items) != 1 || result.Items[0].MessageID != kept.MessageID {
		t.Fatalf("items=%+v", result.Items)
	}
	if result.Pending != 0 {
		t.Fatalf("pending=%d, a fetched letter outside the window must not wait", result.Pending)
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
