package digest

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/timewindow"
)

// recordingMailbox remembers the date passed to the IMAP search.
type recordingMailbox struct {
	*fakeMailbox
	since time.Time
}

func (r *recordingMailbox) SearchUnseenSince(ctx context.Context, since time.Time) ([]string, error) {
	r.since = since
	return r.fakeMailbox.SearchUnseenSince(ctx, since)
}

func windowService(mailbox Mailbox, jr *fakeJournal) *Service {
	return New(Deps{
		Mailboxes:    func(context.Context) (Mailbox, error) { return mailbox, nil },
		Model:        &fakeModel{},
		ParseItems:   parseFromMessages,
		Local:        localClassifier,
		BuildPrompt:  buildPrompt,
		Instructions: func() (string, error) { return "инструкция", nil },
		Renderer: func(d domain.Digest, history []domain.HistoryEntry) string {
			return "cards=" + strconv.Itoa(len(d.Items))
		},
		Notifier: &recordingNotifier{},
		Journal:  jr,
		Now:      func() time.Time { return time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC) },
	})
}

func TestRunWindowSearchesOneDayWider(t *testing.T) {
	zone := time.FixedZone("UTC+5", 5*3600)
	window, err := timewindow.Resolve(
		time.Date(2026, 12, 6, 15, 0, 0, 0, zone), zone, "2026-12-06", 7)
	if err != nil {
		t.Fatal(err)
	}

	before := testMessage(1, time.Date(2026, 12, 5, 23, 0, 0, 0, zone))
	exact := testMessage(2, time.Date(2026, 12, 6, 0, 0, 0, 0, zone))
	mailbox := &recordingMailbox{
		fakeMailbox: &fakeMailbox{
			uidv:     "1",
			uids:     []string{before.UID, exact.UID},
			messages: map[string]domain.Message{before.UID: before, exact.UID: exact},
		},
	}
	service := windowService(mailbox, &fakeJournal{})

	result, err := service.Run(context.Background(), RunOptions{
		Paths:      newPaths(t),
		Window:     window,
		Limit:      10,
		DailyLimit: 120,
		ModelLabel: "test-model",
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(result.Items) != 1 || result.Items[0].UID != exact.UID {
		t.Fatalf("items=%v, want only the midnight message", uidsOf(result.Items))
	}
	wantSince := time.Date(2026, 12, 5, 0, 0, 0, 0, zone)
	if !mailbox.since.Equal(wantSince) {
		t.Fatalf("IMAP since = %s, want %s", mailbox.since, wantSince)
	}
}

// TestEffectiveWindowUsesInjectedClock proves that the legacy fallback reads
// no global clock or time.Local: the passed moment supplies both the day and
// the zone.
func TestEffectiveWindowUsesInjectedClock(t *testing.T) {
	zone := time.FixedZone("UTC+5", 5*3600)
	now := time.Date(2026, 12, 6, 1, 30, 0, 0, zone)

	if empty := (RunOptions{}).effectiveWindow(now); empty.Valid() {
		t.Fatalf("empty options resolved to %+v, want no window", empty)
	}

	cutoff := RunOptions{Cutoff: "2026-12-05"}.effectiveWindow(now)
	wantCutoff := time.Date(2026, 12, 5, 0, 0, 0, 0, zone)
	if !cutoff.Valid() || cutoff.Location != zone || cutoff.Mode != timewindow.ModeCutoff {
		t.Fatalf("cutoff window = %+v, want a valid cutoff in %s", cutoff, zone)
	}
	if !cutoff.From.Equal(wantCutoff) {
		t.Fatalf("cutoff from = %s, want %s", cutoff.From, wantCutoff)
	}

	since := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	legacy := RunOptions{Since: since}.effectiveWindow(now)
	if legacy.Location != zone || !legacy.From.Equal(since) {
		t.Fatalf("since window = %+v, want %s in %s", legacy, since, zone)
	}
}

// TestRunLegacyCutoffUsesInjectedClock proves that Run passes Deps.Now into the
// window calculation, so the IMAP search uses the user's calendar day.
func TestRunLegacyCutoffUsesInjectedClock(t *testing.T) {
	zone := time.FixedZone("UTC+5", 5*3600)
	now := time.Date(2026, 12, 6, 1, 30, 0, 0, zone)
	mailbox := &recordingMailbox{fakeMailbox: &fakeMailbox{uidv: "1"}}
	service := New(Deps{
		Mailboxes:    func(context.Context) (Mailbox, error) { return mailbox, nil },
		Model:        &fakeModel{},
		ParseItems:   parseFromMessages,
		Local:        localClassifier,
		BuildPrompt:  buildPrompt,
		Instructions: func() (string, error) { return "инструкция", nil },
		Renderer:     func(domain.Digest, []domain.HistoryEntry) string { return "page" },
		Journal:      &fakeJournal{},
		Now:          func() time.Time { return now },
	})

	if _, err := service.Run(context.Background(), RunOptions{
		Paths: newPaths(t), Cutoff: "2026-12-05", Limit: 5, DailyLimit: 120,
	}); err != nil {
		t.Fatalf("run: %v", err)
	}
	wantSince := time.Date(2026, 12, 4, 0, 0, 0, 0, zone)
	if !mailbox.since.Equal(wantSince) {
		t.Fatalf("IMAP since = %s, want one day before the cutoff %s", mailbox.since, wantSince)
	}
}

func TestFilterByWindowKeepsUnknownDate(t *testing.T) {
	zone := time.FixedZone("UTC+5", 5*3600)
	window, err := timewindow.Resolve(time.Now(), zone, "2026-12-06", 7)
	if err != nil {
		t.Fatal(err)
	}
	items := []domain.Item{
		{UID: "old", Date: "Sat, 05 Dec 2026 23:00:00 +0500"},
		{UID: "new", Date: "Sun, 06 Dec 2026 00:00:00 +0500"},
		{UID: "broken", Date: "not a date"},
	}
	visible := FilterByWindow(items, window)
	if len(visible) != 2 {
		t.Fatalf("visible=%v, want the new and the broken card", uidsOf(visible))
	}
	if visible[0].UID != "new" || visible[1].UID != "broken" {
		t.Fatalf("visible=%v", uidsOf(visible))
	}
}

func TestVisibleItemsFollowsDisplayRule(t *testing.T) {
	zone := time.FixedZone("UTC+5", 5*3600)
	now := time.Date(2026, 12, 6, 15, 0, 0, 0, zone)
	items := []domain.Item{
		{UID: "old", Date: "Wed, 02 Dec 2026 10:00:00 +0500"},
		{UID: "new", Date: "Sun, 06 Dec 2026 10:00:00 +0500"},
		{UID: "broken", Date: "not a date"},
	}

	days, err := timewindow.Resolve(now, zone, "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if visible := VisibleItems(items, days); len(visible) != 3 {
		t.Fatalf("days_back hid stored cards: %v", uidsOf(visible))
	}

	cutoff, err := timewindow.Resolve(now, zone, "2026-12-05", 7)
	if err != nil {
		t.Fatal(err)
	}
	visible := VisibleItems(items, cutoff)
	if len(visible) != 2 || visible[0].UID != "new" || visible[1].UID != "broken" {
		t.Fatalf("cutoff visible=%v, want the new and the broken card", uidsOf(visible))
	}
}

func uidsOf(items []domain.Item) []string {
	uids := make([]string, 0, len(items))
	for _, item := range items {
		uids = append(uids, item.UID)
	}
	return uids
}
