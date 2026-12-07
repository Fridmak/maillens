package digest

import (
	"context"
	"strings"

	"github.com/Fridmak/maillens/internal/domain"
)

func (s *Service) classifyPage(
	ctx context.Context, page []domain.Message, instructions string, opts RunOptions, localOnly bool,
) ([]domain.Item, []bool, int, float64) {
	if localOnly || s.deps.Model == nil || s.deps.BuildPrompt == nil || s.deps.ParseItems == nil {
		local := s.deps.Local(page)
		sources := make([]bool, len(local))
		return local, sources, 0, 0
	}
	items := make([]domain.Item, len(page))
	sources := make([]bool, len(page))
	pending := make([]int, 0, len(page))
	for i, message := range page {
		if s.deps.Cache != nil && strings.TrimSpace(message.MessageID) != "" {
			if cached, ok := s.deps.Cache.Get(message.MessageID); ok {
				items[i] = mergeCachedItem(cached, message)
				continue
			}
		}
		pending = append(pending, i)
	}

	tokens := 0
	cost := 0.0
	for start := 0; start < len(pending); start += opts.BatchSize {
		end := start + opts.BatchSize
		if end > len(pending) {
			end = len(pending)
		}
		indexes := pending[start:end]
		batch := make([]domain.Message, len(indexes))
		for i, index := range indexes {
			batch[i] = page[index]
		}
		if opts.LimitTokens && tokens >= opts.TokenBudget {
			applyLocal(items, sources, indexes, s.deps.Local(batch))
			continue
		}
		promptMessages := batch
		if opts.Private {
			promptMessages = redactBodies(batch)
		}
		prompt := s.deps.BuildPrompt(instructions, promptMessages)
		completion, err := s.deps.Model.Complete(ctx, prompt)
		tokens += completion.Tokens
		cost += completion.Cost
		if err != nil {
			applyLocal(items, sources, indexes, s.deps.Local(batch))
			continue
		}
		parsed, err := s.deps.ParseItems(completion.Content, batch)
		if err != nil || len(parsed) == 0 {
			applyLocal(items, sources, indexes, s.deps.Local(batch))
			continue
		}
		for i, index := range indexes {
			if i >= len(parsed) {
				local := s.deps.Local(batch[i:])
				for j, item := range local {
					items[indexes[i+j]] = item
					sources[indexes[i+j]] = false
				}
				break
			}
			item := parsed[i]
			if item.MessageID == "" {
				item.MessageID = batch[i].MessageID
			}
			items[index] = item
			sources[index] = true
		}
	}
	if s.deps.Cache != nil {
		for i, item := range items {
			if sources[i] && strings.TrimSpace(item.MessageID) != "" {
				s.deps.Cache.Put(item)
			}
		}
	}
	return items, sources, tokens, cost
}

// HiddenBody replaces a message body when private mode keeps it local.
//
// The model must see that the text exists but is withheld by a setting, so it
// does not treat privacy as an empty or unreadable letter and lower the
// importance. The prompt contract explains this marker.
const HiddenBody = "[тело письма скрыто приватным режимом]"

// redactBodies returns copies with a privacy marker instead of the body.
func redactBodies(messages []domain.Message) []domain.Message {
	redacted := make([]domain.Message, len(messages))
	for i, message := range messages {
		message.Body = HiddenBody
		redacted[i] = message
	}
	return redacted
}

// applyLocal fills the given positions with local classifications.
func applyLocal(items []domain.Item, sources []bool, indexes []int, local []domain.Item) {
	for i, index := range indexes {
		if i >= len(local) {
			break
		}
		items[index] = local[i]
		sources[index] = false
	}
}

// mergeCachedItem copies a cached classification onto a message from another
// mailbox: the category, importance, summary and action are reused, while the
// account-specific fields come from the current message.
func mergeCachedItem(cached domain.Item, message domain.Message) domain.Item {
	cached.Index = 0
	cached.UID = message.UID
	cached.MessageID = message.MessageID
	cached.From = message.From
	cached.Subject = message.Subject
	cached.Date = message.DateRaw
	cached.DateShort = ""
	cached.Link = message.Link
	return cached
}
