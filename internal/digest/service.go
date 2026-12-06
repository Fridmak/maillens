// Package digest implements the digest run: it fetches unread mail, classifies
// it with a model or the local fallback, writes the digest files and keeps the
// processed journal in sync.
package digest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/journal"
	"github.com/Fridmak/maillens/internal/maildate"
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

const (
	defaultPageSize   = 10
	defaultBatchSize  = 8
	historyQueryLimit = 200
)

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

// ErrStaleRevision means the digest changed between rendering and marking.
var ErrStaleRevision = errors.New("digest: digest changed during the request")

// MarkRequest selects cards to move into the processed journal.
type MarkRequest struct {
	// UIDs is the explicit selection sent by the page.
	UIDs []string
	// Revision guards against a digest rewritten after the page rendered.
	//
	// Zero disables the check, which keeps older callers working.
	Revision int
	// Window hides cards the user cannot see.
	Window timewindow.Window
}

// MarkManyRead moves the selected cards into the processed journal.
//
// The selection is intersected with the cards visible in window, so a stale
// page cannot mark mail hidden by the cutoff. Cards without a UID are skipped
// instead of failing the whole transaction. The operation is idempotent:
// repeating it reports Already and leaves the file untouched.
func (s *Service) MarkManyRead(ctx context.Context, paths Paths, req MarkRequest, historyLimit int) (MarkResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deps.Journal == nil {
		return MarkResult{}, errors.New("digest: journal is not configured")
	}
	currentDigest, err := readDigest(paths.DigestJSON)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return MarkResult{}, fmt.Errorf("digest: read digest: %w", err)
	}
	if req.Revision != 0 && req.Revision != currentDigest.Revision {
		return MarkResult{}, ErrStaleRevision
	}

	visible := filterWindow(currentDigest.Items, req.Window)
	byUID := make(map[string]domain.Item, len(visible))
	for _, item := range visible {
		if uid := strings.TrimSpace(item.UID); uid != "" {
			byUID[uid] = item
		}
	}
	seen, err := s.deps.Journal.SeenUIDs(ctx)
	if err != nil {
		return MarkResult{}, fmt.Errorf("digest: seen uids: %w", err)
	}

	selected := make([]domain.Item, 0, len(req.UIDs))
	dropSeen := make(map[string]bool, len(req.UIDs))
	visited := make(map[string]bool, len(req.UIDs))
	already, skipped := 0, 0
	for _, raw := range req.UIDs {
		uid := strings.TrimSpace(raw)
		if uid == "" || visited[uid] {
			continue
		}
		visited[uid] = true
		_, visibleUID := byUID[uid]
		if seen[uid] {
			already++
			// A card that is already in the journal must still disappear
			// from the digest: the user asked to clear it, and keeping it
			// on the page makes "Прочитать все" look broken.
			if visibleUID {
				dropSeen[uid] = true
			}
			continue
		}
		if !visibleUID {
			skipped++
			continue
		}
		selected = append(selected, byUID[uid])
	}
	result := MarkResult{
		Left:     len(visible),
		Already:  already,
		Skipped:  skipped,
		Revision: currentDigest.Revision,
	}
	if len(selected) == 0 && len(dropSeen) == 0 {
		return result, nil
	}

	marked := 0
	if len(selected) > 0 {
		entries := make([]domain.HistoryEntry, 0, len(selected))
		for _, item := range selected {
			entries = append(entries, item.ToHistory(s.deps.Now()))
		}
		marked, err = s.deps.Journal.AddProcessed(ctx, entries)
		if err != nil {
			return MarkResult{}, fmt.Errorf("digest: mark selected: %w", err)
		}
	}
	result.Marked = marked
	result.Already += len(selected) - marked

	drop := make(map[string]bool, len(selected)+len(dropSeen))
	for _, item := range selected {
		drop[item.UID] = true
	}
	for uid := range dropSeen {
		drop[uid] = true
	}
	remaining := make([]domain.Item, 0, len(currentDigest.Items))
	for _, item := range currentDigest.Items {
		if drop[item.UID] {
			continue
		}
		remaining = append(remaining, item)
	}
	history, err := s.history(ctx, s.deps.Journal, remaining)
	if err != nil {
		return MarkResult{}, err
	}
	if historyLimit > 0 && len(history) > historyLimit {
		history = history[:historyLimit]
	}
	currentDigest.Items = remaining
	currentDigest.History = history
	currentDigest.Total = len(remaining)
	currentDigest.Revision++
	currentDigest.Updated = s.deps.Now().UTC().Format(time.RFC3339)
	if len(remaining) == 0 {
		currentDigest.Scanned = 0
		currentDigest.Target = 0
		currentDigest.Note = ""
		currentDigest.Complete = true
	}
	view := filterWindow(remaining, req.Window)
	if err := s.write(ctx, currentDigest, view, history, RunOptions{
		Paths:  paths,
		Window: req.Window,
		Cutoff: req.Window.DisplayCutoff(),
	}, false); err != nil {
		return MarkResult{}, err
	}
	result.Left = len(remaining)
	result.Revision = currentDigest.Revision
	return result, nil
}

// MarkAllRead moves every stored card into the processed journal.
//
// Deprecated: the page marks an explicit selection through MarkManyRead. This
// wrapper stays for callers that intentionally clear the whole digest.
func (s *Service) MarkAllRead(ctx context.Context, paths Paths, historyLimit int) (MarkResult, error) {
	currentDigest, err := readDigest(paths.DigestJSON)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return MarkResult{}, fmt.Errorf("digest: read digest: %w", err)
	}
	uids := make([]string, 0, len(currentDigest.Items))
	for _, item := range currentDigest.Items {
		uids = append(uids, item.UID)
	}
	if len(uids) == 0 {
		return MarkResult{Already: 1}, nil
	}
	return s.MarkManyRead(ctx, paths, MarkRequest{UIDs: uids}, historyLimit)
}

// MarkRead moves one card into the processed journal and rewrites the digest.
// It is idempotent: a repeated call reports Already without duplicating a row.
func (s *Service) MarkRead(ctx context.Context, uid string, paths Paths, window timewindow.Window, historyLimit int) (MarkResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deps.Journal == nil {
		return MarkResult{}, errors.New("digest: journal is not configured")
	}
	currentDigest, err := readDigest(paths.DigestJSON)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return MarkResult{}, fmt.Errorf("digest: read digest: %w", err)
	}

	targetIndex := -1
	for i, item := range currentDigest.Items {
		if item.UID == uid {
			targetIndex = i
			break
		}
	}
	if targetIndex < 0 {
		if found, err := s.deps.Journal.Contains(ctx, uid); err != nil {
			return MarkResult{}, err
		} else if found {
			return MarkResult{Left: len(currentDigest.Items), Already: 1}, nil
		}
		return MarkResult{}, fmt.Errorf("digest: mark %s: %w", uid, os.ErrNotExist)
	}

	target := currentDigest.Items[targetIndex]
	if _, err := s.deps.Journal.MarkProcessed(ctx, target.ToHistory(s.deps.Now())); err != nil {
		return MarkResult{}, fmt.Errorf("digest: journal mark: %w", err)
	}

	remaining := append([]domain.Item{}, currentDigest.Items[:targetIndex]...)
	remaining = append(remaining, currentDigest.Items[targetIndex+1:]...)
	history, err := s.history(ctx, s.deps.Journal, remaining)
	if err != nil {
		return MarkResult{}, err
	}
	if historyLimit > 0 && len(history) > historyLimit {
		history = history[:historyLimit]
	}
	currentDigest.Items = remaining
	currentDigest.History = history
	currentDigest.Total = len(remaining)
	currentDigest.Revision++
	currentDigest.Updated = s.deps.Now().UTC().Format(time.RFC3339)
	view := filterWindow(remaining, window)
	if err := s.write(ctx, currentDigest, view, history, RunOptions{
		Paths:  paths,
		Window: window,
		Cutoff: window.DisplayCutoff(),
	}, false); err != nil {
		return MarkResult{}, err
	}
	return MarkResult{Left: len(remaining), Item: target}, nil
}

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

// redactBodies returns copies without bodies for the model prompt.
func redactBodies(messages []domain.Message) []domain.Message {
	redacted := make([]domain.Message, len(messages))
	for i, message := range messages {
		message.Body = ""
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

func (s *Service) fetch(
	ctx context.Context, opts RunOptions, journalStore journal.Journal,
) ([]domain.Message, string, int, error) {
	if s.deps.Mailboxes == nil {
		return nil, "", 0, errors.New("digest: mailbox factory is not configured")
	}
	seenUIDs, err := journalStore.SeenUIDs(ctx)
	if err != nil {
		return nil, "", 0, fmt.Errorf("digest: seen uids: %w", err)
	}
	seenIDs, err := journalStore.SeenMessageIDs(ctx)
	if err != nil {
		return nil, "", 0, fmt.Errorf("digest: seen message ids: %w", err)
	}

	mailbox, err := s.deps.Mailboxes(ctx)
	if err != nil {
		return nil, "", 0, fmt.Errorf("digest: open mailbox: %w", err)
	}
	defer mailbox.Close()

	uidValidity, err := mailbox.SelectINBOX(ctx)
	if err != nil {
		return nil, "", 0, fmt.Errorf("digest: select inbox: %w", err)
	}
	since := opts.Since
	if window := opts.effectiveWindow(); window.Valid() {
		since = window.SearchFrom()
	}
	uids, err := mailbox.SearchUnseenSince(ctx, since)
	if err != nil {
		return nil, "", 0, fmt.Errorf("digest: search: %w", err)
	}
	// Newest first: UIDs grow with arrival order, and the per-run limit must
	// cover fresh mail before older backlog.
	sort.SliceStable(uids, func(i, j int) bool {
		left, leftErr := strconv.Atoi(uids[i])
		right, rightErr := strconv.Atoi(uids[j])
		if leftErr == nil && rightErr == nil {
			return left > right
		}
		return uids[i] > uids[j]
	})

	candidates := 0
	for _, uid := range uids {
		if !seenUIDs[uid] {
			candidates++
		}
	}

	var messages []domain.Message
	local := make(map[string]bool)
	for _, uid := range uids {
		if len(messages) >= opts.Limit {
			break
		}
		if seenUIDs[uid] || local[uid] {
			continue
		}
		message, err := mailbox.Fetch(ctx, uid)
		if err != nil {
			s.deps.Logger(fmt.Sprintf("digest: skip uid %s: %v", uid, err))
			continue
		}
		if message.MessageID != "" && seenIDs[message.MessageID] {
			continue
		}
		if message.MessageID != "" {
			seenIDs[message.MessageID] = true
		}
		local[uid] = true
		messages = append(messages, message)
	}
	return messages, uidValidity, candidates, nil
}

func (s *Service) history(
	ctx context.Context, journalStore journal.Journal, items []domain.Item,
) ([]domain.HistoryEntry, error) {
	entries, err := journalStore.History(ctx, historyQueryLimit)
	if err != nil {
		return nil, fmt.Errorf("digest: history: %w", err)
	}
	uids := make(map[string]bool, len(items))
	ids := make(map[string]bool, len(items))
	for _, item := range items {
		if item.UID != "" {
			uids[item.UID] = true
		}
		if item.MessageID != "" {
			ids[item.MessageID] = true
		}
	}
	filtered := make([]domain.HistoryEntry, 0, len(entries))
	for _, entry := range entries {
		if uids[entry.UID] || (entry.MessageID != "" && ids[entry.MessageID]) {
			continue
		}
		filtered = append(filtered, entry)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		return filtered[i].Processed > filtered[j].Processed
	})
	if len(filtered) > 15 {
		filtered = filtered[:15]
	}
	return filtered, nil
}

func (s *Service) write(
	ctx context.Context, digest domain.Digest, visible []domain.Item,
	history []domain.HistoryEntry, opts RunOptions, dryRun bool,
) error {
	loaded := digest
	loaded.Items = visible
	loaded.History = history
	loaded.Total = len(visible)
	html := ""
	if s.deps.Renderer != nil {
		html = s.deps.Renderer(loaded, history)
	}
	jsonPath, htmlPath, mdPath := digestFilePaths(opts.Paths, dryRun)
	if err := writeJSON(jsonPath, digest); err != nil {
		return err
	}
	if html != "" {
		if err := writeFile(htmlPath, []byte(html)); err != nil {
			return err
		}
	}
	if err := writeFile(mdPath, []byte(renderMarkdown(visible, history))); err != nil {
		return err
	}
	return nil
}

func (s *Service) modeLabel(source string, opts RunOptions, localOnly bool) string {
	if opts.DryRun {
		return "пробный запуск, без модели"
	}
	if source == "llm" {
		return "модель " + opts.ModelLabel
	}
	return "локальный режим, без модели"
}

func (s *Service) dailyCount(path string) (int, error) {
	if path == "" {
		return 0, nil
	}
	payload, err := os.ReadFile(path) // #nosec G304 -- operator-configured usage path
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("digest: read usage: %w", err)
	}
	var usage struct {
		Daily struct {
			Date   string `json:"date"`
			Emails int    `json:"emails"`
		} `json:"daily"`
	}
	if err := json.Unmarshal(payload, &usage); err != nil {
		s.deps.Logger(fmt.Sprintf("digest: usage.json is broken, counting from zero: %v", err))
		return 0, nil
	}
	if usage.Daily.Date != s.deps.Now().Format("2006-01-02") {
		return 0, nil
	}
	return usage.Daily.Emails, nil
}

func (s *Service) recordUsage(paths Paths, count int, source, model string, tokens int, cost float64) error {
	if paths.UsageJSON == "" {
		return nil
	}
	now := s.deps.Now()
	usage := map[string]any{
		"last_run": now.Format(time.RFC3339),
		"daily": map[string]any{
			"date":   now.Format("2006-01-02"),
			"emails": s.mustDaily(paths.UsageJSON) + count,
			"tokens": tokens,
			"cost":   cost,
		},
	}
	payload, err := json.MarshalIndent(usage, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFile(paths.UsageJSON, payload); err != nil {
		return fmt.Errorf("digest: write usage: %w", err)
	}
	if paths.UsageLog != "" {
		line, _ := json.Marshal(map[string]any{
			"time":     now.Format(time.RFC3339),
			"model":    model,
			"messages": count,
			"source":   source,
			"tokens":   tokens,
			"cost":     cost,
		})
		file, err := os.OpenFile(paths.UsageLog, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = file.Write(append(line, '\n'))
			_ = file.Close()
		}
	}
	return nil
}

func (s *Service) mustDaily(path string) int {
	count, _ := s.dailyCount(path)
	return count
}

// FilterByWindow keeps the cards whose date falls inside window.
//
// Cards with an unparseable date stay visible: losing mail because a Date
// header is broken would be worse than showing it.
func FilterByWindow(items []domain.Item, window timewindow.Window) []domain.Item {
	if !window.Valid() {
		return append([]domain.Item{}, items...)
	}
	visible := make([]domain.Item, 0, len(items))
	for _, item := range items {
		moment, ok := maildate.Parse(item.Date, window.Location)
		if !ok || window.Contains(moment) {
			visible = append(visible, item)
		}
	}
	return visible
}

// filterWindow applies the window only when it hides stored cards.
//
// A rolling lookback limits fetching, not display: cards collected earlier
// stay until the user marks them as read.
func filterWindow(items []domain.Item, window timewindow.Window) []domain.Item {
	if !window.FiltersDisplay() {
		return append([]domain.Item{}, items...)
	}
	return FilterByWindow(items, window)
}

// selectWindow drops fetched messages outside the window before they reach
// the model or the journal.
func selectWindow(messages []domain.Message, window timewindow.Window) []domain.Message {
	if !window.Valid() {
		return messages
	}
	kept := make([]domain.Message, 0, len(messages))
	for _, message := range messages {
		if !window.Contains(message.Date) {
			continue
		}
		kept = append(kept, message)
	}
	return kept
}

// filterByCutoff is the legacy string-based filter used by mark operations.
//
// Deprecated: callers should resolve a timewindow.Window and use
// FilterByWindow, so the cutoff is interpreted in the user's zone.
func filterByCutoff(items []domain.Item, cutoff string) []domain.Item {
	if strings.TrimSpace(cutoff) == "" {
		return append([]domain.Item{}, items...)
	}
	window, err := timewindow.Resolve(time.Now(), time.Local, cutoff, 7)
	if err != nil {
		return append([]domain.Item{}, items...)
	}
	return FilterByWindow(items, window)
}

// mergeItems keeps the fresh cards first and appends older cards that are
// still visible in the previous digest. It deduplicates by UID and Message-ID,
// so a re-fetched message does not create a second card.
func mergeItems(fresh, previous []domain.Item) []domain.Item {
	merged := make([]domain.Item, 0, len(fresh)+len(previous))
	seenUID := make(map[string]bool, len(fresh)+len(previous))
	seenID := make(map[string]bool, len(fresh)+len(previous))
	add := func(item domain.Item) {
		if item.UID != "" && seenUID[item.UID] {
			return
		}
		if item.MessageID != "" && seenID[item.MessageID] {
			return
		}
		if item.UID != "" {
			seenUID[item.UID] = true
		}
		if item.MessageID != "" {
			seenID[item.MessageID] = true
		}
		item.Index = len(merged) + 1
		merged = append(merged, item)
	}
	for _, item := range fresh {
		add(item)
	}
	for _, item := range previous {
		add(item)
	}
	return merged
}

func attach(items []domain.Item, messages []domain.Message, start int) {
	for i := range items {
		items[i].Index = start + i + 1
		if i < len(messages) {
			items[i].UID = messages[i].UID
			items[i].MessageID = messages[i].MessageID
			items[i].Link = messages[i].Link
			if items[i].Subject == "" {
				items[i].Subject = messages[i].Subject
			}
		}
	}
}

func truncateRunes(value string, limit int) string {
	if limit <= 0 {
		return value
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

// notificationTitle names the mailbox first, so a toast or a system
// notification tells the user which account found the mail.
func notificationTitle(email string, count, high int) string {
	prefix := "Почта"
	if label := mailboxLabel(email); label != "" {
		prefix = label
	}
	return fmt.Sprintf("%s: %d новых, важных %d", prefix, count, high)
}

// mailboxLabel keeps a long address from pushing the counters out of the
// notification title.
func mailboxLabel(email string) string {
	email = strings.TrimSpace(email)
	if email == "" {
		return ""
	}
	if len([]rune(email)) <= 28 {
		return email
	}
	return truncateRunes(email, 27) + "…"
}

func countHigh(items []domain.Item) int {
	count := 0
	for _, item := range items {
		if item.Importance == domain.ImportanceHigh {
			count++
		}
	}
	return count
}

func chunk[T any](values []T, size int) [][]T {
	if size <= 0 {
		size = len(values)
	}
	var result [][]T
	for start := 0; start < len(values); start += size {
		end := min(start+size, len(values))
		result = append(result, values[start:end])
	}
	return result
}

func formatShort(value string, location *time.Location) string {
	moment, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return value
	}
	if location != nil {
		moment = moment.In(location)
	}
	return moment.Format("02.01.2006 15:04")
}

type noopNotifier struct{}

func (noopNotifier) Notify(string, string, string) error { return nil }

func renderMarkdown(items []domain.Item, history []domain.HistoryEntry) string {
	var builder strings.Builder
	builder.WriteString("# Дайджест почты\n\n")
	for _, item := range items {
		fmt.Fprintf(&builder, "## %d. [%s] %s\n\n", item.Index, item.Importance, mdSafe(item.Subject))
		fmt.Fprintf(&builder, "**От:** %s  \n", mdSafe(item.From))
		fmt.Fprintf(&builder, "**Категория:** %s  \n", mdSafe(string(item.Category)))
		fmt.Fprintf(&builder, "**Суть:** %s  \n", mdSafe(item.Summary))
		if item.Action != "" {
			fmt.Fprintf(&builder, "**Что сделать:** %s  \n", mdSafe(item.Action))
		}
		fmt.Fprintf(&builder, "[Открыть в Gmail](%s)\n\n", item.Link)
	}
	builder.WriteString("## Ранее обработанные\n\n")
	for _, entry := range history {
		fmt.Fprintf(&builder, "- [%s] %s\n", entry.Importance, mdSafe(entry.Subject))
	}
	return builder.String()
}

// mdSafe escapes Markdown control characters so mail text cannot inject links
// or raw HTML when digest.md is opened in a Markdown renderer.
func mdSafe(value string) string {
	replacer := strings.NewReplacer(
		"\\", "\\\\",
		"`", "\\`",
		"*", "\\*",
		"_", "\\_",
		"[", "\\[",
		"]", "\\]",
		"<", "&lt;",
		">", "&gt;",
		"#", "\\#",
		"\n", " ",
		"\r", " ",
	)
	return replacer.Replace(value)
}
