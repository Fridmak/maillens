package digest

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/timewindow"
)

func writeDigest(t *testing.T, paths Paths, digest domain.Digest) {
	t.Helper()
	payload, err := json.Marshal(digest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.DigestJSON, payload, 0o600); err != nil {
		t.Fatal(err)
	}
}

func markService(jr *fakeJournal) *Service {
	return newService(&fakeMailbox{}, &fakeModel{}, &recordingNotifier{}, jr)
}

func TestMarkManyReadMarksOnlySelected(t *testing.T) {
	paths := newPaths(t)
	writeDigest(t, paths, domain.Digest{
		Generated: "2026-12-05T20:00:00Z",
		Revision:  3,
		Total:     3,
		Items: []domain.Item{
			{Index: 1, UID: "1", Subject: "Первый"},
			{Index: 2, UID: "2", Subject: "Второй"},
			{Index: 3, UID: "3", Subject: "Третий"},
		},
	})
	jr := &fakeJournal{}
	service := markService(jr)

	result, err := service.MarkManyRead(context.Background(), paths, MarkRequest{
		UIDs:     []string{"1", "3"},
		Revision: 3,
	}, 15)
	if err != nil {
		t.Fatalf("mark: %v", err)
	}
	if result.Marked != 2 || result.Left != 1 || result.Skipped != 0 {
		t.Fatalf("result = %+v", result)
	}
	after := readDigestFile(t, paths.DigestJSON)
	if len(after.Items) != 1 || after.Items[0].UID != "2" {
		t.Fatalf("items = %v", uidsOf(after.Items))
	}
	if after.Generated != "2026-12-05T20:00:00Z" {
		t.Fatalf("mark changed generated: %q", after.Generated)
	}
	if after.Updated == "" {
		t.Fatal("mark did not set updated")
	}
}

func TestMarkManyReadSkipsHiddenAndUnknown(t *testing.T) {
	paths := newPaths(t)
	writeDigest(t, paths, domain.Digest{
		Generated: "2026-12-05T20:00:00Z",
		Revision:  4,
		Items: []domain.Item{
			{Index: 1, UID: "old", Date: "Sat, 05 Dec 2026 23:00:00 +0500"},
			{Index: 2, UID: "new", Date: "Sun, 06 Dec 2026 00:00:00 +0500"},
			{Index: 3, UID: "", Date: "Sun, 06 Dec 2026 01:00:00 +0500"},
		},
	})
	zone := time.FixedZone("UTC+5", 5*3600)
	window, err := timewindow.Resolve(time.Now(), zone, "2026-12-06", 7)
	if err != nil {
		t.Fatal(err)
	}
	jr := &fakeJournal{}
	service := markService(jr)

	result, err := service.MarkManyRead(context.Background(), paths, MarkRequest{
		UIDs:   []string{"old", "new", "missing"},
		Window: window,
	}, 15)
	if err != nil {
		t.Fatalf("mark: %v", err)
	}
	if result.Marked != 1 || result.Skipped != 2 {
		t.Fatalf("result = %+v", result)
	}
	after := readDigestFile(t, paths.DigestJSON)
	if len(after.Items) != 2 {
		t.Fatalf("items = %v, want the hidden and the anonymous card", uidsOf(after.Items))
	}
}

func TestMarkManyReadIsIdempotent(t *testing.T) {
	paths := newPaths(t)
	writeDigest(t, paths, domain.Digest{
		Generated: "2026-12-05T20:00:00Z",
		Revision:  1,
		Items:     []domain.Item{{Index: 1, UID: "1"}},
	})
	jr := &fakeJournal{}
	service := markService(jr)

	if _, err := service.MarkManyRead(context.Background(), paths, MarkRequest{UIDs: []string{"1"}}, 15); err != nil {
		t.Fatal(err)
	}
	after := readDigestFile(t, paths.DigestJSON)
	second, err := service.MarkManyRead(context.Background(), paths, MarkRequest{UIDs: []string{"1"}}, 15)
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if second.Marked != 0 || second.Already != 1 {
		t.Fatalf("second = %+v", second)
	}
	if again := readDigestFile(t, paths.DigestJSON); again.Revision != after.Revision {
		t.Fatalf("revision changed: %d -> %d", after.Revision, again.Revision)
	}
}

func TestMarkManyReadRemovesAlreadyProcessedCards(t *testing.T) {
	paths := newPaths(t)
	writeDigest(t, paths, domain.Digest{
		Generated: "2026-12-05T20:00:00Z",
		Revision:  5,
		Items: []domain.Item{
			{Index: 1, UID: "1", Subject: "Уже в журнале"},
			{Index: 2, UID: "2", Subject: "Ещё нет"},
		},
	})
	jr := &fakeJournal{}
	if _, err := jr.MarkProcessed(context.Background(), domain.HistoryEntry{UID: "1", Subject: "Уже в журнале"}); err != nil {
		t.Fatal(err)
	}
	service := markService(jr)

	result, err := service.MarkManyRead(context.Background(), paths, MarkRequest{UIDs: []string{"1"}}, 15)
	if err != nil {
		t.Fatalf("mark: %v", err)
	}
	if result.Marked != 0 || result.Already != 1 || result.Left != 1 {
		t.Fatalf("result = %+v", result)
	}
	after := readDigestFile(t, paths.DigestJSON)
	if len(after.Items) != 1 || after.Items[0].UID != "2" {
		t.Fatalf("items = %v, want the processed card removed", uidsOf(after.Items))
	}
}

func TestMarkManyReadRejectsStaleRevision(t *testing.T) {
	paths := newPaths(t)
	writeDigest(t, paths, domain.Digest{Revision: 7, Items: []domain.Item{{UID: "1"}}})
	jr := &fakeJournal{}
	service := markService(jr)

	_, err := service.MarkManyRead(context.Background(), paths, MarkRequest{
		UIDs:     []string{"1"},
		Revision: 6,
	}, 15)
	if !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("err = %v, want ErrStaleRevision", err)
	}
	if count, _ := jr.Count(context.Background()); count != 0 {
		t.Fatalf("journal changed on a stale request: %d", count)
	}
}

func TestMarkManyReadRejectsStaleUIDValidity(t *testing.T) {
	paths := newPaths(t)
	writeDigest(t, paths, domain.Digest{
		Revision:    3,
		UIDValidity: "1",
		Items:       []domain.Item{{Index: 1, UID: "1", MessageID: "<old@example.com>"}},
	})
	jr := &fakeJournal{uidValidity: "2"}
	service := markService(jr)

	_, err := service.MarkManyRead(context.Background(), paths, MarkRequest{UIDs: []string{"1"}}, 15)
	if !errors.Is(err, ErrStaleUIDValidity) {
		t.Fatalf("err = %v, want ErrStaleUIDValidity", err)
	}
	if count, _ := jr.Count(context.Background()); count != 0 {
		t.Fatalf("an old card entered the new journal: %d", count)
	}
	after := readDigestFile(t, paths.DigestJSON)
	if len(after.Items) != 1 || after.Items[0].UID != "1" {
		t.Fatalf("items = %v, the rejected card must stay visible", uidsOf(after.Items))
	}
}

func TestMarkManyReadRejectsDigestWithoutUIDValidity(t *testing.T) {
	paths := newPaths(t)
	writeDigest(t, paths, domain.Digest{Revision: 2, Items: []domain.Item{{UID: "1"}}})
	jr := &fakeJournal{uidValidity: "2"}
	service := markService(jr)

	_, err := service.MarkManyRead(context.Background(), paths, MarkRequest{UIDs: []string{"1"}}, 15)
	if !errors.Is(err, ErrStaleUIDValidity) {
		t.Fatalf("err = %v, want ErrStaleUIDValidity for an unverifiable digest", err)
	}
	if count, _ := jr.Count(context.Background()); count != 0 {
		t.Fatalf("an unverifiable card entered the journal: %d", count)
	}
}

func TestMarkReadRejectsStaleUIDValidity(t *testing.T) {
	paths := newPaths(t)
	writeDigest(t, paths, domain.Digest{
		Revision:    3,
		UIDValidity: "1",
		Items:       []domain.Item{{Index: 1, UID: "1", MessageID: "<old@example.com>"}},
	})
	jr := &fakeJournal{uidValidity: "2"}
	service := markService(jr)

	_, err := service.MarkRead(context.Background(), paths, MarkRequest{UIDs: []string{"1"}}, 15)
	if !errors.Is(err, ErrStaleUIDValidity) {
		t.Fatalf("err = %v, want ErrStaleUIDValidity", err)
	}
	if count, _ := jr.Count(context.Background()); count != 0 {
		t.Fatalf("an old card entered the new journal: %d", count)
	}
}

func TestMarkManyReadAcceptsCurrentUIDValidity(t *testing.T) {
	paths := newPaths(t)
	writeDigest(t, paths, domain.Digest{
		Revision:    3,
		UIDValidity: "2",
		Items:       []domain.Item{{Index: 1, UID: "1", MessageID: "<new@example.com>"}},
	})
	jr := &fakeJournal{uidValidity: "2"}
	service := markService(jr)

	result, err := service.MarkManyRead(context.Background(), paths, MarkRequest{UIDs: []string{"1"}}, 15)
	if err != nil {
		t.Fatalf("mark: %v", err)
	}
	if result.Marked != 1 || result.Left != 0 {
		t.Fatalf("result = %+v", result)
	}
}

func TestMarkReadRejectsStaleRevision(t *testing.T) {
	paths := newPaths(t)
	writeDigest(t, paths, domain.Digest{
		Revision: 7,
		Items:    []domain.Item{{Index: 1, UID: "1", MessageID: "<m1@x>"}},
	})
	jr := &fakeJournal{}
	service := markService(jr)

	_, err := service.MarkRead(context.Background(), paths, MarkRequest{
		UIDs:     []string{"1"},
		Revision: 6,
	}, 15)
	if !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("err = %v, want ErrStaleRevision", err)
	}
	if count, _ := jr.Count(context.Background()); count != 0 {
		t.Fatalf("journal changed on a stale request: %d", count)
	}
	after := readDigestFile(t, paths.DigestJSON)
	if len(after.Items) != 1 {
		t.Fatalf("items=%v, a stale single mark must not rewrite the digest", uidsOf(after.Items))
	}
}

func TestMarkReadSkipsCardHiddenByWindow(t *testing.T) {
	paths := newPaths(t)
	writeDigest(t, paths, domain.Digest{
		Revision: 4,
		Items: []domain.Item{{
			Index: 1, UID: "old", MessageID: "<old@x>",
			Date: "Tue, 01 Dec 2026 10:00:00 +0000",
		}},
	})
	window, err := timewindow.Resolve(time.Now(), time.UTC, "2026-12-05", 7)
	if err != nil {
		t.Fatal(err)
	}
	jr := &fakeJournal{}
	service := markService(jr)

	result, err := service.MarkRead(context.Background(), paths, MarkRequest{
		UIDs:   []string{"old"},
		Window: window,
	}, 15)
	if err != nil {
		t.Fatalf("mark: %v", err)
	}
	if result.Skipped != 1 || result.Marked != 0 {
		t.Fatalf("result = %+v", result)
	}
	if count, _ := jr.Count(context.Background()); count != 0 {
		t.Fatalf("a hidden card entered the journal: %d", count)
	}
	after := readDigestFile(t, paths.DigestJSON)
	if len(after.Items) != 1 || after.Items[0].UID != "old" {
		t.Fatalf("items=%v, the hidden card must stay", uidsOf(after.Items))
	}
}

func TestMarkReadClearsRunFieldsOnEmptyDigest(t *testing.T) {
	paths := newPaths(t)
	writeDigest(t, paths, domain.Digest{
		Generated: "2026-12-05T20:00:00Z",
		Revision:  3,
		Scanned:   12,
		Target:    10,
		Note:      "прошлый запуск",
		Complete:  false,
		Items:     []domain.Item{{Index: 1, UID: "1", MessageID: "<m1@x>"}},
	})
	jr := &fakeJournal{}
	service := markService(jr)

	result, err := service.MarkRead(context.Background(), paths, MarkRequest{UIDs: []string{"1"}}, 15)
	if err != nil {
		t.Fatalf("mark: %v", err)
	}
	if result.Item.UID != "1" || result.Marked != 1 {
		t.Fatalf("result = %+v", result)
	}
	after := readDigestFile(t, paths.DigestJSON)
	if len(after.Items) != 0 || after.Total != 0 {
		t.Fatalf("items=%d total=%d", len(after.Items), after.Total)
	}
	if after.Scanned != 0 || after.Target != 0 || after.Note != "" || !after.Complete {
		t.Fatalf("stale run fields: scanned=%d target=%d note=%q complete=%v",
			after.Scanned, after.Target, after.Note, after.Complete)
	}
}

func TestMarkManyReadAcceptsLegacyEmptyUIDValidity(t *testing.T) {
	paths := newPaths(t)
	writeDigest(t, paths, domain.Digest{
		Revision: 3,
		// A legacy database or a server without the UIDVALIDITY extension
		// leaves both values empty. That pair is compatible, not stale.
		Items: []domain.Item{{Index: 1, UID: "1", MessageID: "<legacy@example.com>"}},
	})
	jr := &fakeJournal{}
	service := markService(jr)

	result, err := service.MarkManyRead(context.Background(), paths, MarkRequest{UIDs: []string{"1"}}, 15)
	if err != nil {
		t.Fatalf("mark: %v", err)
	}
	if result.Marked != 1 || result.Left != 0 {
		t.Fatalf("result = %+v, empty digest and journal validity must stay compatible", result)
	}
	if count, _ := jr.Count(context.Background()); count != 1 {
		t.Fatalf("journal entries=%d", count)
	}
}
