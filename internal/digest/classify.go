package digest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/Fridmak/maillens/internal/domain"
)

// classificationOrigin records how one card was classified.
//
// It separates a fresh model answer from a reused one. Both are model
// classifications for the run source and the processed journal, while only a
// fresh answer belongs in the cache.
type classificationOrigin uint8

const (
	// originLocal means the keyword fallback produced the card.
	originLocal classificationOrigin = iota
	// originCache means a previous model answer was reused.
	originCache
	// originModel means the model answered during this run.
	originModel
)

// fromModel reports whether the model produced the answer during this run.
func (o classificationOrigin) fromModel() bool { return o == originModel }

// classified reports whether a model answer exists, fresh or cached. Only
// classified cards are written to the processed journal and keep the run
// labeled as model output.
func (o classificationOrigin) classified() bool {
	return o == originModel || o == originCache
}

// runUsage accumulates the model spend of one digest run.
//
// The token budget belongs to the run, not to a page: a counter that starts at
// zero for every page would hand each page the full allowance again.
type runUsage struct {
	// Tokens is the usage reported by the provider over every attempt that
	// reached it, including failed ones.
	Tokens int
	// Cost is the provider cost over the same attempts.
	Cost float64
}

// add records the accounting data of one completion.
//
// A failed call may still report tokens and cost, because the provider already
// spent them; they count towards the run budget and the daily limit.
func (u *runUsage) add(completion Completion) {
	u.Tokens += completion.Tokens
	u.Cost += completion.Cost
}

// spent reports whether the run has used up its token allowance.
func (u *runUsage) spent(opts RunOptions) bool {
	return opts.LimitTokens && u.Tokens >= opts.TokenBudget
}

// cacheScope fingerprints the settings that shape a model answer: the
// instructions, the model label and the private-mode flag. The first eight
// bytes of the SHA-256 hash are enough to separate settings in a local cache.
//
// The fingerprint keeps a cached answer from surviving a prompt edit, a model
// switch or a privacy change, because its importance may no longer match the
// current rules. The message itself is not part of the scope: the cache key
// still combines the scope with the Message-ID.
func cacheScope(instructions, model string, private bool) string {
	hash := sha256.New()
	hash.Write([]byte(instructions))
	hash.Write([]byte{0})
	hash.Write([]byte(model))
	hash.Write([]byte{0})
	if private {
		hash.Write([]byte{1})
	} else {
		hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil)[:8])
}

// pageClassification is the result of classifying one page of messages.
type pageClassification struct {
	Items []domain.Item
	// Origins is aligned with Items and records how each card was produced.
	Origins []classificationOrigin
}

// classifyPage classifies one page, reusing cached answers by Message-ID and
// the settings scope computed once by Run.
//
// The model spend is accumulated in used across every page of the run, so the
// token budget is shared instead of reset per page. A cached answer is not
// fresh model output, but it is a model classification and therefore journaled
// like a fresh one. Local fallback cards are neither fresh nor journaled, so
// they can be retried on the next run.
//
// A canceled context is returned as an error instead of falling back to the
// local classifier: the caller asked to stop, and local cards would look like
// a successful classification of mail the run never finished.
func (s *Service) classifyPage(
	ctx context.Context, page []domain.Message, instructions, scope string,
	opts RunOptions, localOnly bool, used *runUsage,
) (pageClassification, error) {
	if err := ctx.Err(); err != nil {
		return pageClassification{}, err
	}
	if localOnly || s.deps.Model == nil || s.deps.BuildPrompt == nil || s.deps.ParseItems == nil {
		local := s.deps.Local(page)
		return pageClassification{
			Items:   local,
			Origins: make([]classificationOrigin, len(local)),
		}, nil
	}
	items := make([]domain.Item, len(page))
	origins := make([]classificationOrigin, len(page))
	pending := make([]int, 0, len(page))
	for i, message := range page {
		if s.deps.Cache != nil && strings.TrimSpace(message.MessageID) != "" {
			if cached, ok := s.deps.Cache.Get(scope, message.MessageID); ok {
				items[i] = mergeCachedItem(cached, message)
				origins[i] = originCache
				continue
			}
		}
		pending = append(pending, i)
	}

	for start := 0; start < len(pending); start += opts.BatchSize {
		if err := ctx.Err(); err != nil {
			return pageClassification{}, err
		}
		end := start + opts.BatchSize
		if end > len(pending) {
			end = len(pending)
		}
		indexes := pending[start:end]
		batch := make([]domain.Message, len(indexes))
		for i, index := range indexes {
			batch[i] = page[index]
		}
		if used.spent(opts) {
			applyLocal(items, origins, indexes, s.deps.Local(batch))
			continue
		}
		promptMessages := batch
		if opts.Private {
			promptMessages = redactBodies(batch)
		}
		prompt := s.deps.BuildPrompt(instructions, promptMessages)
		completion, err := s.deps.Model.Complete(ctx, prompt)
		used.add(completion)
		// A provider error after a cancellation is not a model failure: the
		// local fallback must not turn a stopped run into a finished one.
		if ctxErr := ctx.Err(); ctxErr != nil {
			return pageClassification{}, ctxErr
		}
		if err != nil {
			applyLocal(items, origins, indexes, s.deps.Local(batch))
			continue
		}
		parsed, err := s.deps.ParseItems(completion.Content, batch)
		if err != nil || len(parsed) == 0 {
			applyLocal(items, origins, indexes, s.deps.Local(batch))
			continue
		}
		for i, index := range indexes {
			if i >= len(parsed) {
				local := s.deps.Local(batch[i:])
				for j, item := range local {
					items[indexes[i+j]] = item
					origins[indexes[i+j]] = originLocal
				}
				break
			}
			item := parsed[i]
			if item.MessageID == "" {
				item.MessageID = batch[i].MessageID
			}
			items[index] = item
			origins[index] = originModel
		}
	}
	if err := ctx.Err(); err != nil {
		return pageClassification{}, err
	}
	if s.deps.Cache != nil {
		for i, item := range items {
			if origins[i].fromModel() && strings.TrimSpace(item.MessageID) != "" {
				s.deps.Cache.Put(scope, item)
			}
		}
	}
	return pageClassification{Items: items, Origins: origins}, nil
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
func applyLocal(items []domain.Item, origins []classificationOrigin, indexes []int, local []domain.Item) {
	for i, index := range indexes {
		if i >= len(local) {
			break
		}
		items[index] = local[i]
		origins[index] = originLocal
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
