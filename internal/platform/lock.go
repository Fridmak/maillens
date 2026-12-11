package platform

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"
)

// Lock is an exclusive run marker stored in a file.
//
// The file records the owner PID and a random ownership token. Touch and
// Release verify the token, so a process that lost the lock to a stale
// takeover cannot refresh or delete the new owner's marker.
//
// The zero value is not a valid lock; use Acquire and Release.
type Lock struct {
	path  string
	token string
}

// Acquire creates a lock file at path and writes the current process ID.
//
// The file is opened with O_CREATE|O_EXCL, which is atomic on Windows and
// POSIX, so exactly one process wins a race. When the file already exists and
// its modification time is older than stale, the lock is treated as abandoned:
// it is removed and acquired once more. A zero or negative stale duration is
// rejected, because it would make every lock look abandoned.
//
// The caller must call Release when the run is over. The error mentions the
// PID recorded in the existing lock, which is what the user needs when a run
// was killed and left the file behind.
func Acquire(path string, stale time.Duration) (*Lock, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("platform: lock path is empty")
	}
	if stale <= 0 {
		return nil, fmt.Errorf("platform: stale duration must be positive, got %s", stale)
	}
	lock, err := createLock(path)
	if err == nil {
		return lock, nil
	}
	if !errors.Is(err, fs.ErrExist) {
		return nil, fmt.Errorf("platform: acquire lock %s: %w", path, err)
	}
	info, statErr := os.Stat(path)
	if statErr != nil {
		return nil, fmt.Errorf("platform: stat lock %s: %w", path, statErr)
	}
	age := time.Since(info.ModTime())
	if age < stale {
		return nil, fmt.Errorf("platform: lock %s is held by pid %s for %s",
			path, readPID(path), age.Round(time.Second))
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("platform: remove stale lock %s: %w", path, err)
	}
	lock, err = createLock(path)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("platform: lock %s was taken by another process", path)
		}
		return nil, fmt.Errorf("platform: acquire lock %s after stale takeover: %w", path, err)
	}
	return lock, nil
}

// Touch refreshes the lock modification time, but only while this process
// still owns the lock.
//
// A digest run can take longer than the stale window; the owner calls Touch
// from a heartbeat so a live run is never mistaken for an abandoned one. An
// error means the lock was taken over (or removed) and the run must stop
// touching shared state as the owner.
func (l *Lock) Touch() error {
	if l == nil || strings.TrimSpace(l.path) == "" {
		return errors.New("platform: lock is not held")
	}
	if _, token := readLockFields(l.path); token != l.token {
		return fmt.Errorf("platform: lock %s is no longer owned by this process", l.path)
	}
	now := time.Now()
	if err := os.Chtimes(l.path, now, now); err != nil {
		return fmt.Errorf("platform: touch lock %s: %w", l.path, err)
	}
	return nil
}

// Release removes the lock file, but only while this process still owns it.
//
// A missing file is not an error, so Release can be deferred safely and
// called twice. A foreign lock left behind by a stale takeover is kept: the
// error tells the caller that ownership was lost.
func (l *Lock) Release() error {
	if l == nil || strings.TrimSpace(l.path) == "" {
		return nil
	}
	if _, err := os.Stat(l.path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if _, token := readLockFields(l.path); token != l.token {
		return fmt.Errorf("platform: lock %s is no longer owned by this process", l.path)
	}
	if err := os.Remove(l.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("platform: release lock %s: %w", l.path, err)
	}
	return nil
}

// Active reports whether path holds a lock younger than stale.
//
// A missing or unreadable file yields false. A non-positive stale duration
// treats any existing file as an active lock, which is useful for a status
// check that only asks whether a run marker exists.
func Active(path string, stale time.Duration) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	if stale <= 0 {
		return true
	}
	return time.Since(info.ModTime()) < stale
}

// createLock creates the file exclusively and writes the PID plus an
// ownership token into it.
//
// The file is closed before returning, so the caller can remove it on Windows
// where an open file cannot be deleted.
func createLock(path string) (*Lock, error) {
	token, err := newLockToken()
	if err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- local run lock path
	if err != nil {
		return nil, err
	}
	_, writeErr := fmt.Fprintf(file, "%d %s\n", os.Getpid(), token)
	closeErr := file.Close()
	if writeErr != nil {
		_ = os.Remove(path)
		return nil, fmt.Errorf("write pid: %w", writeErr)
	}
	if closeErr != nil {
		_ = os.Remove(path)
		return nil, fmt.Errorf("close: %w", closeErr)
	}
	return &Lock{path: path, token: token}, nil
}

// newLockToken returns a random ownership token for a lock file.
func newLockToken() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("platform: lock token: %w", err)
	}
	return hex.EncodeToString(buf[:]), nil
}

// readPID returns the PID recorded in a lock file, or "unknown".
func readPID(path string) string {
	pid, _ := readLockFields(path)
	if pid == "" {
		return "unknown"
	}
	return pid
}

// readLockFields returns the pid and ownership token recorded in a lock file.
// A legacy file holding only a pid yields an empty token, which never matches
// a live owner's token.
func readLockFields(path string) (pid, token string) {
	data, err := os.ReadFile(path) // #nosec G304 -- local run lock path
	if err != nil {
		return "", ""
	}
	fields := strings.Fields(string(data))
	if len(fields) > 0 {
		pid = fields[0]
	}
	if len(fields) > 1 {
		token = fields[1]
	}
	return pid, token
}
