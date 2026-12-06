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
	"github.com/Fridmak/maillens/internal/journal"
	"github.com/Fridmak/maillens/internal/timewindow"
)

// Mailbox is the subset of the IMAP client used by the digest run.
type Mailbox interface {
	SelectINBOX(ctx context.Context) (uidValidity string, err error)
	SearchUnseenSince(ctx context.Context, since time.Time) ([]string, error)
	Fetch(ctx context.Context, uid string) (domain.Message, error)
	Close() error
}

// MailboxFactory opens a new mailbox per run.
type MailboxFactory func(ctx context.Context) (Mailbox, error)

// Completion is one model answer with its cost.
type Completion struct {
	Content string
	Tokens  int
	Cost    float64
}

// Model is the chat model used to classify messages.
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

// Cache stores model classifications by Message-ID so the same message in two
// mailboxes is classified once.
type Cache interface {
	Get(messageID string) (domain.Item, bool)
	Put(item domain.Item)
}

// Deps is the set of collaborators required by Service.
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
// Run and MarkRead are serialized: both rewrite digest.json, and an interleaved
// write could lose a mark or the result of a run.
type Service struct {
	deps Deps
	mu   sync.Mutex
}

// New builds a Service and fills safe defaults.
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
	return &Service{deps: deps}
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
}

// effectiveWindow prefers the resolved window and falls back to legacy fields.
func (o RunOptions) effectiveWindow() timewindow.Window {
	if o.Window.Valid() {
		return o.Window
	}
	if o.Since.IsZero() && strings.TrimSpace(o.Cutoff) == "" {
		return timewindow.Window{}
	}
	if !o.Since.IsZero() {
		return timewindow.Window{From: o.Since, Location: time.Local, Mode: timewindow.ModeDays}
	}
	window, err := timewindow.Resolve(time.Now(), time.Local, o.Cutoff, 7)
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
	if s.deps.Journal == nil {
		return Result{}, errors.New("digest: journal is not configured")
	}
	journalStore := s.deps.Journal
	window := opts.effectiveWindow()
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

	storedValidity, err := journalStore.UIDValidity(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("digest: read uidvalidity: %w", err)
	}

	messages, uidValidity, candidates, err := s.fetch(ctx, opts, journalStore)
	if err != nil {
		return Result{}, err
	}
	if opts.Window.Valid() {
		messages = selectWindow(messages, window)
	}
	pending := candidates - len(messages)
	if pending < 0 {
		pending = 0
	}
	previousVisible := filterWindow(previous.Items, window)
	if opts.BodyChars > 0 {
		for i := range messages {
			messages[i].Body = truncateRunes(messages[i].Body, opts.BodyChars)
		}
	}
	if uidValidity != "" && !opts.DryRun {
		if storedValidity != "" && storedValidity != uidValidity {
			if err := journalStore.Reset(ctx); err != nil {
				return Result{}, fmt.Errorf("digest: reset journal: %w", err)
			}
		}
		if err := journalStore.SetUIDValidity(ctx, uidValidity); err != nil {
			return Result{}, fmt.Errorf("digest: store uidvalidity: %w", err)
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
		return Result{Items: view, Source: previous.Source, Revision: d.Revision, Note: note}, nil
	}

	daily, err := s.dailyCount(opts.Paths.UsageJSON)
	if err != nil {
		return Result{}, err
	}
	localOnly := opts.DryRun || (opts.DailyLimit > 0 && daily+len(messages) > opts.DailyLimit)

	instructions := ""
	if !localOnly && s.deps.Model != nil {
		instructions, err = s.deps.Instructions()
		if err != nil {
			instructions = ""
		}
	}

	generated := s.deps.Now().UTC()
	result := Result{}
	var all []domain.Item
	pages := chunk(messages, opts.PageSize)
	source := "llm"
	if localOnly {
		source = "local"
	}
	totalTokens := 0
	totalCost := 0.0

	for pageIndex, page := range pages {
		pageItems, pageSources, tokens, cost := s.classifyPage(ctx, page, instructions, opts, localOnly)
		totalTokens += tokens
		totalCost += cost
		attach(pageItems, page, len(all))
		llmEntries := make([]domain.HistoryEntry, 0, len(pageItems))
		for i, item := range pageItems {
			if i < len(pageSources) && pageSources[i] {
				llmEntries = append(llmEntries, item.ToHistory(generated))
			} else {
				source = "local"
			}
		}
		all = append(all, pageItems...)
		if !opts.DryRun && len(llmEntries) > 0 {
			if _, err := journalStore.AddProcessed(ctx, llmEntries); err != nil {
				return Result{}, fmt.Errorf("digest: save journal: %w", err)
			}
		}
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
		if err := s.write(ctx, d, view, history, opts, opts.DryRun); err != nil {
			return Result{}, err
		}
		if pageIndex == 0 && len(pages) > 1 && !opts.DryRun {
			_ = s.deps.Notifier.Notify(
				notificationTitle(opts.AccountEmail, len(all), countHigh(all)),
				"Открыть дайджест",
				opts.DigestURL,
			)
		}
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

	if err := s.recordUsage(opts.Paths, len(messages), result.Source, opts.ModelLabel, totalTokens, totalCost); err != nil {
		return Result{}, err
	}
	if len(fresh) > 0 {
		message := "Открыть дайджест"
		if len(pages) > 1 && len(messages) > opts.PageSize {
			message = "Все письма загружены."
		}
		_ = s.deps.Notifier.Notify(
			notificationTitle(opts.AccountEmail, len(fresh), countHigh(fresh)),
			message,
			opts.DigestURL,
		)
	}
	return result, nil
}

const (
	defaultPageSize   = 10
	defaultBatchSize  = 8
	historyQueryLimit = 200
)
