// Package digest implements the digest run: it fetches unread mail, classifies
// it with a model or the local fallback, writes the digest files and keeps the
// processed journal in sync.
package digest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/gmail"
	"github.com/Fridmak/maillens/internal/journal"
	"github.com/Fridmak/maillens/internal/notify"
	"github.com/Fridmak/maillens/internal/timewindow"
)

// Mailbox is the subset of the IMAP client used by the digest run.
type Mailbox interface {
	SelectINBOX(ctx context.Context) (uidValidity string, err error)
	SearchUnseenSince(ctx context.Context, since time.Time) ([]string, error)
	Fetch(ctx context.Context, uid string) (domain.Message, error)
	Close() error
}

// GmailResolver is an optional mailbox capability: it batch-resolves the Gmail
// message identifier of stored UIDs, so links saved before MailLens kept the
// identifier can become direct links.
type GmailResolver interface {
	GmailRefs(ctx context.Context, uids []string) (map[string]gmail.Ref, error)
}

// MailboxFactory opens a new mailbox per run.
type MailboxFactory func(ctx context.Context) (Mailbox, error)

// Completion is one model answer with the usage of every attempt that reached
// the provider.
type Completion struct {
	Content string
	Tokens  int
	Cost    float64
}

// Model is the chat model used to classify messages.
//
// Complete may return a non-zero Completion together with an error: the
// provider already spent those tokens, so the run counts them towards the
// token budget and the usage record.
type Model interface {
	Complete(ctx context.Context, prompt string) (Completion, error)
}

// ParseItems turns a model answer into cards.
type ParseItems func(content string, messages []domain.Message) ([]domain.Item, error)

// LocalClassifier is the keyword fallback used when the model is unavailable.
type LocalClassifier func(messages []domain.Message) []domain.Item

// Renderer renders the digest page for the given visible cards and history.
type Renderer func(digest domain.Digest, history []domain.HistoryEntry) string

// Notifier reports the result to the user.
type Notifier interface {
	Notify(title, message, url string) error
}

// Paths points to the files the service reads and writes.
//
// The journal itself lives in SQLite and is injected through Deps.Journal.
type Paths struct {
	DigestJSON string
	DigestHTML string
	DigestMD   string
	UsageJSON  string
	UsageLog   string
}

// Cache stores model classifications by Message-ID and settings scope so the
// same message in two mailboxes is classified once, but an answer produced
// under another prompt, model or private mode is not reused.
type Cache interface {
	Get(scope, messageID string) (domain.Item, bool)
	Put(scope string, item domain.Item)
}

// Deps is the set of collaborators required by Service.
//
// Journal and Local are required for every digest run; Mailboxes is required
// for Run. Model is optional: without it the service classifies mail locally.
type Deps struct {
	Mailboxes    MailboxFactory
	Model        Model
	ParseItems   ParseItems
	Local        LocalClassifier
	BuildPrompt  func(instructions string, messages []domain.Message) string
	Instructions func() (string, error)
	Renderer     Renderer
	Notifier     Notifier
	Journal      journal.Journal
	Cache        Cache
	Logger       func(string)
	Now          func() time.Time
}

// Service performs digest runs and mark-as-read actions.
//
// The mutex serializes the actions of one Service instance. Runs use a
// separate Service instance, so run-vs-mark serialization lives one layer
// up: the application account lock taken by both paths.
type Service struct {
	deps Deps
	// setupErr is the first required collaborator missing at construction.
	// New cannot return an error without breaking existing callers, so Run
	// reports it before touching any state instead of panicking on nil.
	setupErr error
	mu       sync.Mutex
}

// New builds a Service, fills safe defaults and records missing required
// collaborators.
//
// Journal and Local are checked here; Mailboxes is checked by Run, because a
// service may be built for MarkRead-only use. Model stays optional. Run returns
// the recorded setup error before any state is touched.
func New(deps Deps) *Service {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Notifier == nil {
		deps.Notifier = noopNotifier{}
	}
	if deps.Logger == nil {
		deps.Logger = func(string) {}
	}
	return &Service{deps: deps, setupErr: validateDeps(deps, false)}
}

// validateDeps returns the first missing required collaborator.
//
// checkMailboxes is false for MarkRead-only services and true for Run, which
// cannot fetch mail without a factory.
func validateDeps(deps Deps, checkMailboxes bool) error {
	if deps.Journal == nil {
		return errors.New("digest: journal is not configured")
	}
	if deps.Local == nil {
		return errors.New("digest: local classifier is not configured")
	}
	if checkMailboxes && deps.Mailboxes == nil {
		return errors.New("digest: mailbox factory is not configured")
	}
	return nil
}

// RunOptions are the per-run settings resolved from config.
type RunOptions struct {
	Paths Paths
	// Window is the resolved mail window in the user's time zone.
	Window timewindow.Window
	// LimitTokens enables the shared daily model budget.
	LimitTokens bool
	// TokenBudget is the remaining token allowance for the day.
	TokenBudget int
	// Private hides message bodies from the model prompt.
	Private bool
	// Since is a legacy lower bound used when Window is not resolved.
	//
	// Deprecated: callers must set Window. The field stays for older tests
	// and command-line callers that pass an explicit moment.
	Since      time.Time
	Limit      int
	Cutoff     string
	DailyLimit int
	BodyChars  int
	DryRun     bool
	ModelLabel string
	PageSize   int
	BatchSize  int
	DigestURL  string
	// AccountEmail labels notifications with the mailbox they belong to.
	AccountEmail string
	// Notify is the least important mail that still produces a notification.
	//
	// An empty value notifies about every new card, which matches the
	// behaviour before the setting existed.
	Notify notify.Level
}

// effectiveWindow prefers the resolved window and falls back to legacy fields.
//
// now comes from Deps.Now and carries the user's time zone, so the legacy
// Since and Cutoff paths resolve the same calendar day on every platform
// without reading the global clock or time.Local.
func (o RunOptions) effectiveWindow(now time.Time) timewindow.Window {
	if o.Window.Valid() {
		return o.Window
	}
	if o.Since.IsZero() && strings.TrimSpace(o.Cutoff) == "" {
		return timewindow.Window{}
	}
	location := now.Location()
	if !o.Since.IsZero() {
		return timewindow.Window{From: o.Since, Location: location, Mode: timewindow.ModeDays}
	}
	window, err := timewindow.Resolve(now, location, o.Cutoff, 7)
	if err != nil {
		return timewindow.Window{}
	}
	return window
}

// Result summarises a finished run.
type Result struct {
	Items    []domain.Item
	Source   string
	Pages    int
	Scanned  int
	Pending  int
	Revision int
	Note     string
}

// MarkResult reports the outcome of a mark-as-read request.
type MarkResult struct {
	Left     int
	Marked   int
	Already  int
	Skipped  int
	Revision int
	Item     domain.Item
}

// Run performs one digest pass.
func (s *Service) Run(ctx context.Context, opts RunOptions) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if opts.PageSize <= 0 {
		opts.PageSize = defaultPageSize
	}
	if opts.BatchSize <= 0 {
		opts.BatchSize = defaultBatchSize
	}
	if opts.Limit <= 0 {
		opts.Limit = 10
	}
	if s.setupErr != nil {
		return Result{}, s.setupErr
	}
	if err := validateDeps(s.deps, true); err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	journalStore := s.deps.Journal
	window := opts.effectiveWindow(s.deps.Now())
	cutoff := window.DisplayCutoff()
	if cutoff == "" {
		cutoff = strings.TrimSpace(opts.Cutoff)
	}

	previous, err := readDigest(opts.Paths.DigestJSON)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		s.deps.Logger(fmt.Sprintf("digest: past digest is broken: %v", err))
		corrupt := opts.Paths.DigestJSON + ".corrupt"
		if renameErr := os.Rename(opts.Paths.DigestJSON, corrupt); renameErr != nil {
			s.deps.Logger(fmt.Sprintf("digest: keep broken digest: %v", renameErr))
		}
	}
	revision := previous.Revision

	messages, refs, uidValidity, pending, validityChanged, err := s.fetch(ctx, opts, journalStore, window, previous.Items)
	if err != nil {
		return Result{}, err
	}
	applyGmailRefs(previous.Items, refs)
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if validityChanged {
		// Cards from the previous UIDVALIDITY describe different messages;
		// UIDs may collide, so those cards must not be merged into the new
		// digest or offered for marking.
		previous = domain.Digest{Revision: revision}
	}
	if opts.Window.Valid() {
		messages = selectWindow(messages, window)
	}
	previousVisible := filterWindow(previous.Items, window)
	if opts.BodyChars > 0 {
		for i := range messages {
			messages[i].Body = truncateRunes(messages[i].Body, opts.BodyChars)
		}
	}

	if len(messages) == 0 {
		note := "Новых писем нет."
		if len(previous.Items) > 0 {
			note += " Показан прошлый дайджест от " + formatShort(previous.Generated, window.Location) + "."
		}
		history, err := s.history(ctx, journalStore, previous.Items)
		if err != nil {
			return Result{}, err
		}
		view := filterWindow(previous.Items, window)
		d := domain.Digest{
			Generated:   s.deps.Now().UTC().Format(time.RFC3339),
			Revision:    revision + 1,
			Complete:    true,
			Scanned:     previous.Scanned,
			Target:      previous.Target,
			Pending:     pending,
			Total:       len(previous.Items),
			Mode:        previous.Mode,
			Source:      previous.Source,
			Cutoff:      cutoff,
			Note:        note,
			History:     history,
			UIDValidity: uidValidity,
			Items:       previous.Items,
		}
		if err := s.write(ctx, d, view, history, opts, opts.DryRun); err != nil {
			return Result{}, err
		}
		return Result{
			Items: view, Source: previous.Source, Revision: d.Revision,
			Note: note, Pending: pending,
		}, nil
	}

	daily, err := s.dailyCount(opts.Paths.UsageJSON)
	if err != nil {
		return Result{}, err
	}
	localOnly := opts.DryRun || (opts.DailyLimit > 0 && daily+len(messages) > opts.DailyLimit)

	instructions := ""
	if !localOnly && s.deps.Model != nil && s.deps.Instructions != nil {
		instructions, err = s.deps.Instructions()
		if err != nil {
			// A broken prompt file must not stop the run, but it must not be
			// silent either: the default instructions then shape every answer.
			if s.deps.Logger != nil {
				s.deps.Logger("digest: read instructions: " + err.Error())
			}
			instructions = ""
		}
	}
	// One fingerprint per run: every page shares it, and a change of prompt,
	// model label or private mode invalidates old cached answers.
	scope := cacheScope(instructions, opts.ModelLabel, opts.Private)

	generated := s.deps.Now().UTC()
	result := Result{}
	var all []domain.Item
	pages := chunk(messages, opts.PageSize)
	// A run is local only when no card came from the model. One model answer
	// or cache hit keeps the model mode even if some batches fell back to the
	// local classifier because of an error or the token budget.
	source := "local"
	var spend runUsage

	for pageIndex, page := range pages {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		classified, err := s.classifyPage(ctx, page, instructions, scope, opts, localOnly, &spend)
		if err != nil {
			return Result{}, err
		}
		attach(classified.Items, page, len(all))
		entries := make([]domain.HistoryEntry, 0, len(classified.Items))
		for i, item := range classified.Items {
			origin := originLocal
			if i < len(classified.Origins) {
				origin = classified.Origins[i]
			}
			if origin.classified() {
				entries = append(entries, item.ToHistory(generated))
				source = "llm"
			}
		}
		all = append(all, classified.Items...)
		result.Pages++
		result.Scanned += len(page)
		merged := mergeItems(all, previousVisible)
		history, err := s.history(ctx, journalStore, merged)
		if err != nil {
			return Result{}, err
		}
		view := filterWindow(merged, window)
		mode := s.modeLabel(source, opts, localOnly)
		d := domain.Digest{
			Generated:   generated.Format(time.RFC3339),
			Revision:    revision + result.Pages,
			Complete:    pageIndex == len(pages)-1,
			Scanned:     result.Scanned,
			Target:      len(messages),
			Pending:     pending,
			Total:       len(merged),
			Mode:        mode,
			Source:      source,
			Cutoff:      cutoff,
			History:     history,
			UIDValidity: uidValidity,
			Items:       merged,
		}
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		if err := s.write(ctx, d, view, history, opts, opts.DryRun); err != nil {
			return Result{}, err
		}
		// Journal the cards only after digest.json is on disk. A journal
		// failure then leaves a visible card that may be shown again, instead
		// of removing it for good.
		if !opts.DryRun && len(entries) > 0 {
			if _, err := journalStore.AddProcessed(ctx, entries); err != nil {
				return Result{}, fmt.Errorf("digest: save journal: %w", err)
			}
		}
	}

	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	fresh := all
	all = mergeItems(all, previousVisible)
	history, err := s.history(ctx, journalStore, all)
	if err != nil {
		return Result{}, err
	}
	view := filterWindow(all, window)
	mode := s.modeLabel(source, opts, localOnly)
	final := domain.Digest{
		Generated:   generated.Format(time.RFC3339),
		Revision:    revision + result.Pages + 1,
		Complete:    true,
		Scanned:     result.Scanned,
		Target:      len(messages),
		Pending:     pending,
		Total:       len(all),
		Mode:        mode,
		Source:      source,
		Cutoff:      cutoff,
		History:     history,
		UIDValidity: uidValidity,
		Items:       all,
	}
	if err := s.write(ctx, final, view, history, opts, opts.DryRun); err != nil {
		return Result{}, err
	}
	result.Items = view
	result.Source = source
	result.Pending = pending
	result.Revision = final.Revision

	if opts.DryRun {
		return result, nil
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := s.recordUsage(opts.Paths, len(messages), result.Source, opts.ModelLabel, spend.Tokens, spend.Cost); err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if incoming := newCards(fresh, previousVisible); len(incoming) > 0 {
		notify := notifyCards(incoming, opts.Notify)
		if len(notify) > 0 {
			_ = s.deps.Notifier.Notify(
				notificationTitle(opts.AccountEmail, len(notify), countHigh(notify), opts.Notify),
				"Открыть дайджест",
				opts.DigestURL,
			)
		}
	}
	return result, nil
}

// newCards returns the fresh cards that were not visible in the previous
// digest.
//
// A card is matched by UID or by Message-ID (canonical form), so a letter that
// only moved to another UID is not reported as new. Locally classified cards
// are not journaled, so they return in every run; without this comparison the
// user would receive the same notification on every pass.
func newCards(fresh, previous []domain.Item) []domain.Item {
	knownUIDs := make(map[string]bool, len(previous))
	knownIDs := make(map[string]bool, len(previous))
	for _, item := range previous {
		if uid := strings.TrimSpace(item.UID); uid != "" {
			knownUIDs[uid] = true
		}
		if id := journal.NormalizeMessageID(item.MessageID); id != "" {
			knownIDs[id] = true
		}
	}
	result := make([]domain.Item, 0, len(fresh))
	for _, item := range fresh {
		if uid := strings.TrimSpace(item.UID); uid != "" && knownUIDs[uid] {
			continue
		}
		if id := journal.NormalizeMessageID(item.MessageID); id != "" && knownIDs[id] {
			continue
		}
		result = append(result, item)
	}
	return result
}

// notifyCards keeps the new cards that meet the configured importance level.
//
// The result preserves the input order, so the first cards in the digest are
// also the first cards in the count.
func notifyCards(items []domain.Item, level notify.Level) []domain.Item {
	if len(items) == 0 || level.Normalize() == notify.LevelOff {
		return nil
	}
	result := make([]domain.Item, 0, len(items))
	for _, item := range items {
		if level.Allows(item.Importance) {
			result = append(result, item)
		}
	}
	return result
}

const (
	defaultPageSize   = 10
	defaultBatchSize  = 8
	historyQueryLimit = 200
)
