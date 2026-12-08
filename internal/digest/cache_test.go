package digest

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/domain"
)

// fakeCache is an in-memory classification cache.
type fakeCache struct {
	items map[string]domain.Item
	puts  int
}

// testCacheKey mirrors the itemcache key shape: Message-ID, NUL, scope.
func testCacheKey(scope, messageID string) string {
	return messageID + "\x00" + scope
}

func (f *fakeCache) Get(scope, messageID string) (domain.Item, bool) {
	item, ok := f.items[testCacheKey(scope, messageID)]
	return item, ok
}

func (f *fakeCache) Put(scope string, item domain.Item) {
	if f.items == nil {
		f.items = make(map[string]domain.Item)
	}
	f.items[testCacheKey(scope, item.MessageID)] = item
	f.puts++
}

func TestClassifyPageUsesMessageIDCache(t *testing.T) {
	model := &fakeModel{}
	cache := &fakeCache{}
	service := New(Deps{
		Model:        model,
		ParseItems:   parseFromMessages,
		Local:        localClassifier,
		BuildPrompt:  buildPrompt,
		Instructions: func() (string, error) { return "инструкция", nil },
		Cache:        cache,
		Now:          time.Now,
	})
	messages := []domain.Message{{
		UID: "1", MessageID: "<same@example.com>", From: "HR <hr@example.com>",
		Subject: "Приглашение", DateRaw: "Fri, 05 Dec 2026 10:00:00 +0500",
		Body: "Приглашаем вас на собеседование.",
	}}
	opts := RunOptions{BatchSize: 8}
	scope := cacheScope("инструкция", "", false)

	first, err := service.classifyPage(context.Background(), messages, "инструкция", scope, opts, false, &runUsage{})
	if err != nil {
		t.Fatalf("first pass: %v", err)
	}
	if len(first.Items) != 1 || model.calls != 1 {
		t.Fatalf("first pass: items=%d calls=%d", len(first.Items), model.calls)
	}
	if cache.puts != 1 {
		t.Fatalf("cache puts=%d", cache.puts)
	}
	if first.Origins[0] != originModel {
		t.Fatalf("first origin=%v, want a fresh model answer", first.Origins[0])
	}

	moved := messages[0]
	moved.UID = "99"
	moved.Link = "https://mail.google.com/other"
	second, err := service.classifyPage(context.Background(), []domain.Message{moved}, "инструкция", scope, opts, false, &runUsage{})
	if err != nil {
		t.Fatalf("cached pass: %v", err)
	}
	if model.calls != 1 {
		t.Fatalf("cached pass called the model: calls=%d", model.calls)
	}
	if len(second.Items) != 1 || second.Items[0].UID != "99" || second.Items[0].Link != moved.Link {
		t.Fatalf("cached item = %+v", second.Items)
	}
	if second.Origins[0] != originCache {
		t.Fatal("a cached item must be reported as cache, not as a fresh model answer")
	}
	if !second.Origins[0].classified() {
		t.Fatal("a cached item is a model classification and must be journaled")
	}
	if second.Origins[0].fromModel() {
		t.Fatal("a cached item must not be reported as a fresh model answer")
	}
}

// TestClassifyPageMissesOnOtherScope proves that the scope passed by Run
// separates cached answers.
func TestClassifyPageMissesOnOtherScope(t *testing.T) {
	model := &fakeModel{}
	cache := &fakeCache{}
	service := New(Deps{
		Model:        model,
		ParseItems:   parseFromMessages,
		Local:        localClassifier,
		BuildPrompt:  buildPrompt,
		Instructions: func() (string, error) { return "инструкция", nil },
		Cache:        cache,
		Now:          time.Now,
	})
	messages := []domain.Message{{UID: "1", MessageID: "<same@example.com>", Subject: "Тема"}}
	opts := RunOptions{BatchSize: 8}

	if _, err := service.classifyPage(context.Background(), messages, "инструкция", cacheScope("инструкция", "model", false), opts, false, &runUsage{}); err != nil {
		t.Fatalf("first scope: %v", err)
	}
	other, err := service.classifyPage(context.Background(), messages, "инструкция", cacheScope("инструкция", "model", true), opts, false, &runUsage{})
	if err != nil {
		t.Fatalf("second scope: %v", err)
	}
	if model.calls != 2 {
		t.Fatalf("model calls=%d, another scope must miss the cache", model.calls)
	}
	if other.Origins[0] != originModel {
		t.Fatalf("origin=%v, want a fresh answer for another scope", other.Origins[0])
	}
}

// TestCacheScopeSeparatesSettings checks the fingerprint inputs directly.
func TestCacheScopeSeparatesSettings(t *testing.T) {
	base := cacheScope("инструкция", "test-model", false)
	if again := cacheScope("инструкция", "test-model", false); again != base {
		t.Fatalf("same settings: %q != %q", again, base)
	}
	if changed := cacheScope("другая инструкция", "test-model", false); changed == base {
		t.Fatal("instructions must change the scope")
	}
	if changed := cacheScope("инструкция", "other-model", false); changed == base {
		t.Fatal("the model label must change the scope")
	}
	if changed := cacheScope("инструкция", "test-model", true); changed == base {
		t.Fatal("private mode must change the scope")
	}
	if len(base) != 16 {
		t.Fatalf("scope length=%d, want 16 hex characters", len(base))
	}
}

func TestRunJournalsCacheHitWithoutLocalMode(t *testing.T) {
	paths := newPaths(t)
	message := testMessage(0, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	mailbox := &fakeMailbox{
		uidv: "1", uids: []string{message.UID},
		messages: map[string]domain.Message{message.UID: message},
	}
	model := &fakeModel{}
	scope := cacheScope("инструкция", "test-model", false)
	cache := &fakeCache{items: map[string]domain.Item{
		testCacheKey(scope, message.MessageID): {
			MessageID:  message.MessageID,
			Category:   domain.CategoryImportant,
			Importance: domain.ImportanceHigh,
			Summary:    "Из кэша",
			Action:     "Ответить",
		},
	}}
	jr := &fakeJournal{}
	service := New(Deps{
		Mailboxes:    func(context.Context) (Mailbox, error) { return mailbox, nil },
		Model:        model,
		ParseItems:   parseFromMessages,
		Local:        localClassifier,
		BuildPrompt:  buildPrompt,
		Instructions: func() (string, error) { return "инструкция", nil },
		Renderer:     func(domain.Digest, []domain.HistoryEntry) string { return "page" },
		Journal:      jr,
		Cache:        cache,
		Now:          func() time.Time { return time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC) },
	})
	opts := RunOptions{
		Paths:      paths,
		Since:      time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Limit:      5,
		DailyLimit: 120,
		ModelLabel: "test-model",
	}
	result, err := service.Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if model.calls != 0 {
		t.Fatalf("model calls=%d, the cache must answer", model.calls)
	}
	if result.Source != "llm" {
		t.Fatalf("source=%q, a cache hit must not turn the run local", result.Source)
	}
	if count, _ := jr.Count(context.Background()); count != 1 {
		t.Fatalf("journal entries=%d, a cache hit must be journaled", count)
	}
	saved := readDigestFile(t, paths.DigestJSON)
	if len(saved.Items) != 1 {
		t.Fatalf("digest items=%d", len(saved.Items))
	}
	if saved.Source != "llm" || saved.Mode != "модель test-model" {
		t.Fatalf("digest source=%q mode=%q, a cache hit must not look local", saved.Source, saved.Mode)
	}

	// Losing digest.json must not bring the letter back: the journal, not the
	// cache file, is the guarantee that the mail was processed.
	if err := os.Remove(paths.DigestJSON); err != nil {
		t.Fatal(err)
	}
	second, err := service.Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if len(second.Items) != 0 {
		t.Fatalf("items after digest loss=%d, the journaled letter returned", len(second.Items))
	}
	if count, _ := jr.Count(context.Background()); count != 1 {
		t.Fatalf("journal entries after second run=%d", count)
	}
}

// TestRunCacheMissesWhenSettingsChange drives whole runs to prove that Run
// computes the scope from the current instructions and private mode.
func TestRunCacheMissesWhenSettingsChange(t *testing.T) {
	paths := newPaths(t)
	message := testMessage(0, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	mailbox := &fakeMailbox{
		uidv: "1", uids: []string{message.UID},
		messages: map[string]domain.Message{message.UID: message},
	}
	model := &fakeModel{}
	cache := &fakeCache{}
	instructions := "инструкция"
	private := false
	buildService := func() *Service {
		return New(Deps{
			Mailboxes:    func(context.Context) (Mailbox, error) { return mailbox, nil },
			Model:        model,
			ParseItems:   parseFromMessages,
			Local:        localClassifier,
			BuildPrompt:  buildPrompt,
			Instructions: func() (string, error) { return instructions, nil },
			Renderer:     func(domain.Digest, []domain.HistoryEntry) string { return "page" },
			Journal:      &fakeJournal{},
			Cache:        cache,
			Now:          func() time.Time { return time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC) },
		})
	}
	opts := RunOptions{
		Paths:      paths,
		Since:      time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Limit:      5,
		DailyLimit: 120,
		ModelLabel: "test-model",
	}
	run := func() {
		t.Helper()
		opts.Private = private
		if _, err := buildService().Run(context.Background(), opts); err != nil {
			t.Fatalf("run: %v", err)
		}
	}

	run()
	if model.calls != 1 {
		t.Fatalf("first run calls=%d", model.calls)
	}
	run()
	if model.calls != 1 {
		t.Fatalf("same scope calls=%d, the cache must answer", model.calls)
	}
	instructions = "другая инструкция"
	run()
	if model.calls != 2 {
		t.Fatalf("changed instructions calls=%d, the cache must miss", model.calls)
	}
	private = true
	run()
	if model.calls != 3 {
		t.Fatalf("changed private mode calls=%d, the cache must miss", model.calls)
	}
}

func TestPrivateModeHidesBodyFromPrompt(t *testing.T) {
	var bodies []string
	service := New(Deps{
		Model:      &fakeModel{},
		ParseItems: parseFromMessages,
		Local:      localClassifier,
		BuildPrompt: func(_ string, messages []domain.Message) string {
			bodies = bodies[:0]
			for _, message := range messages {
				bodies = append(bodies, message.Body)
			}
			return "prompt"
		},
		Instructions: func() (string, error) { return "инструкция", nil },
		Now:          time.Now,
	})
	messages := []domain.Message{{
		UID: "1", MessageID: "<private@example.com>", Subject: "Тема",
		Body: "Секретный текст письма.",
	}}
	if _, err := service.classifyPage(context.Background(), messages, "", "", RunOptions{BatchSize: 8, Private: true}, false, &runUsage{}); err != nil {
		t.Fatalf("private pass: %v", err)
	}
	if len(bodies) != 1 || bodies[0] != HiddenBody {
		t.Fatalf("private prompt bodies = %q, want the privacy marker %q", bodies, HiddenBody)
	}
	if _, err := service.classifyPage(context.Background(), messages, "", "", RunOptions{BatchSize: 8}, false, &runUsage{}); err != nil {
		t.Fatalf("normal pass: %v", err)
	}
	if len(bodies) != 1 || bodies[0] != "Секретный текст письма." {
		t.Fatalf("normal prompt bodies = %q", bodies)
	}
}

func TestClassifyPageStopsAtTokenBudget(t *testing.T) {
	model := &fakeModel{}
	service := New(Deps{
		Model:        model,
		ParseItems:   parseFromMessages,
		Local:        localClassifier,
		BuildPrompt:  buildPrompt,
		Instructions: func() (string, error) { return "инструкция", nil },
		Now:          time.Now,
	})
	messages := []domain.Message{{UID: "1", MessageID: "<one@example.com>", Subject: "Тест"}}
	used := &runUsage{}
	classified, err := service.classifyPage(
		context.Background(), messages, "", "", RunOptions{BatchSize: 8, LimitTokens: true, TokenBudget: 0}, false, used)
	if err != nil {
		t.Fatalf("classify: %v", err)
	}
	if model.calls != 0 || used.Tokens != 0 {
		t.Fatalf("model calls=%d tokens=%d, want local only", model.calls, used.Tokens)
	}
	if len(classified.Items) != 1 || classified.Origins[0] != originLocal {
		t.Fatalf("items=%d origins=%v", len(classified.Items), classified.Origins)
	}
}
