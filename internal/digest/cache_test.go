package digest

import (
	"context"
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/domain"
)

// fakeCache is an in-memory classification cache.
type fakeCache struct {
	items map[string]domain.Item
	puts  int
}

func (f *fakeCache) Get(messageID string) (domain.Item, bool) {
	item, ok := f.items[messageID]
	return item, ok
}

func (f *fakeCache) Put(item domain.Item) {
	if f.items == nil {
		f.items = make(map[string]domain.Item)
	}
	f.items[item.MessageID] = item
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

	first, _, _, _ := service.classifyPage(context.Background(), messages, "", opts, false)
	if len(first) != 1 || model.calls != 1 {
		t.Fatalf("first pass: items=%d calls=%d", len(first), model.calls)
	}
	if cache.puts != 1 {
		t.Fatalf("cache puts=%d", cache.puts)
	}

	moved := messages[0]
	moved.UID = "99"
	moved.Link = "https://mail.google.com/other"
	second, sources, _, _ := service.classifyPage(context.Background(), []domain.Message{moved}, "", opts, false)
	if model.calls != 1 {
		t.Fatalf("cached pass called the model: calls=%d", model.calls)
	}
	if len(second) != 1 || second[0].UID != "99" || second[0].Link != moved.Link {
		t.Fatalf("cached item = %+v", second)
	}
	if sources[0] {
		t.Fatal("a cached item must not be reported as a fresh model answer")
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
	service.classifyPage(context.Background(), messages, "", RunOptions{BatchSize: 8, Private: true}, false)
	if len(bodies) != 1 || bodies[0] != HiddenBody {
		t.Fatalf("private prompt bodies = %q, want the privacy marker %q", bodies, HiddenBody)
	}
	service.classifyPage(context.Background(), messages, "", RunOptions{BatchSize: 8}, false)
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
	items, sources, tokens, _ := service.classifyPage(
		context.Background(), messages, "", RunOptions{BatchSize: 8, LimitTokens: true, TokenBudget: 0}, false)
	if model.calls != 0 || tokens != 0 {
		t.Fatalf("model calls=%d tokens=%d, want local only", model.calls, tokens)
	}
	if len(items) != 1 || sources[0] {
		t.Fatalf("items=%d sources=%v", len(items), sources)
	}
}
