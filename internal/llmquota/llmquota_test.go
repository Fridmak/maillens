package llmquota

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func fixedClock(moment time.Time) func() time.Time {
	return func() time.Time { return moment }
}

func TestTakeRespectsLimit(t *testing.T) {
	moment := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := Open("", fixedClock(moment), time.UTC)

	for i := 1; i <= 3; i++ {
		state, allowed := store.Take(3)
		if !allowed || state.Requests != i {
			t.Fatalf("take %d: state=%+v allowed=%v", i, state, allowed)
		}
	}
	state, allowed := store.Take(3)
	if allowed {
		t.Fatalf("the fourth request passed the limit: %+v", state)
	}
	if state.Requests != 3 {
		t.Fatalf("requests = %d", state.Requests)
	}
	if _, allowed := store.Take(0); !allowed {
		t.Fatal("a zero limit must always allow")
	}
}

func TestDayRolloverResets(t *testing.T) {
	moment := time.Date(2026, 12, 6, 23, 0, 0, 0, time.UTC)
	store := Open("", func() time.Time { return moment }, time.UTC)
	store.Take(10)
	if !store.ClaimNotification() {
		t.Fatal("first notification was not claimed")
	}
	if store.ClaimNotification() {
		t.Fatal("notification claimed twice in one day")
	}

	moment = moment.Add(2 * time.Hour)
	state := store.Snapshot()
	if state.Date != "2026-12-07" || state.Requests != 0 || state.Notified {
		t.Fatalf("after rollover = %+v", state)
	}
	if !store.ClaimNotification() {
		t.Fatal("notification was not reset on a new day")
	}
}

func TestBlockPausesUntilDeadline(t *testing.T) {
	moment := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := Open("", func() time.Time { return moment }, time.UTC)

	state := store.Block(60 * time.Second)
	if state.BlockedUntil == "" {
		t.Fatal("Block did not store a deadline")
	}
	if !store.Blocked() {
		t.Fatal("Blocked() = false right after a pause")
	}
	until := store.BlockedUntilTime()
	if want := moment.Add(60 * time.Second); !until.Equal(want) {
		t.Fatalf("until = %s, want %s", until, want)
	}
	if state.Requests != 0 {
		t.Fatalf("the pause changed the request count: %d", state.Requests)
	}

	moment = moment.Add(61 * time.Second)
	if store.Blocked() {
		t.Fatal("Blocked() = true after the deadline")
	}
	if _, allowed := store.Take(95); !allowed {
		t.Fatal("a request must be allowed after the pause")
	}
}

func TestBlockClearsOnNewDay(t *testing.T) {
	moment := time.Date(2026, 12, 6, 23, 59, 0, 0, time.UTC)
	store := Open("", func() time.Time { return moment }, time.UTC)
	store.Block(10 * time.Minute)
	if !store.Blocked() {
		t.Fatal("the pause did not start")
	}

	moment = time.Date(2026, 12, 7, 0, 1, 0, 0, time.UTC)
	state := store.Snapshot()
	if state.BlockedUntil != "" || store.Blocked() {
		t.Fatalf("the pause survived a new day: %+v", state)
	}
}

func TestBlockPersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "llm-quota.json")
	moment := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := Open(path, func() time.Time { return moment }, time.UTC)
	store.Block(2 * time.Minute)

	reopened := Open(path, func() time.Time { return moment.Add(time.Minute) }, time.UTC)
	if !reopened.Blocked() {
		t.Fatal("the pause was not restored after reopening")
	}
}

func TestPersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "llm-quota.json")
	moment := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := Open(path, fixedClock(moment), time.UTC)
	store.Take(10)
	store.Take(10)
	if !store.ClaimNotification() {
		t.Fatal("claim")
	}

	reopened := Open(path, fixedClock(moment), time.UTC)
	state := reopened.Snapshot()
	if state.Requests != 2 || !state.Notified || state.Date != "2026-12-06" {
		t.Fatalf("reopened = %+v", state)
	}
	if reopened.ClaimNotification() {
		t.Fatal("notification repeated after reopen")
	}
}

func TestBrokenFileStartsFresh(t *testing.T) {
	path := filepath.Join(t.TempDir(), "llm-quota.json")
	if err := writeFile(path, "not json"); err != nil {
		t.Fatal(err)
	}
	moment := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	state := Open(path, fixedClock(moment), time.UTC).Snapshot()
	if state.Requests != 0 || state.Notified {
		t.Fatalf("broken file = %+v", state)
	}
}

func writeFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o600)
}
