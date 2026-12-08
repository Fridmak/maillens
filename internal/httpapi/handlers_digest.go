package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Fridmak/maillens/internal/digest"
)

type markPayload struct {
	UID       string `json:"uid"`
	AccountID string `json:"account_id"`
	// Revision guards against a digest rewritten after the page rendered.
	// Zero disables the check, which keeps older pages working.
	Revision int `json:"revision"`
}

// accountRunActive reports a run of the requested mailbox.
//
// The fallback to RunActive keeps partial test wiring working; a full server
// always injects RunActiveAccount so marking one mailbox is not blocked by a
// run of another one.
func (s *Server) accountRunActive(accountID string) bool {
	if s.deps.RunActiveAccount != nil {
		return s.deps.RunActiveAccount(accountID)
	}
	if s.deps.RunActive != nil {
		return s.deps.RunActive()
	}
	return false
}

func (s *Server) handleMark(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	if s.deps.MarkManyRead == nil && s.deps.MarkRead == nil {
		writeJSON(w, map[string]string{"status": "mark is not configured"}, http.StatusNotImplemented)
		return
	}
	payload, err := decodeJSON[markPayload](w, r)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	if strings.TrimSpace(payload.UID) == "" {
		writeJSON(w, map[string]string{"status": "no uid"}, http.StatusBadRequest)
		return
	}
	if s.accountRunActive(payload.AccountID) {
		writeJSON(w, map[string]string{"status": "busy"}, http.StatusConflict)
		return
	}
	var result digest.MarkResult
	if s.deps.MarkManyRead != nil {
		// A single card goes through the same request shape as "Прочитать
		// все", so the revision and window rules cannot drift apart.
		result, err = s.deps.MarkManyRead(payload.AccountID, digest.MarkRequest{
			UIDs:     []string{payload.UID},
			Revision: payload.Revision,
		})
	} else {
		// Older wiring has no revision-aware callback; keep it usable for
		// pages that do not send a revision.
		result, err = s.deps.MarkRead(payload.AccountID, payload.UID)
	}
	if err != nil {
		if errors.Is(err, ErrAccountNotFound) || errors.Is(err, os.ErrNotExist) {
			writeJSON(w, map[string]string{"status": "not found"}, http.StatusNotFound)
			return
		}
		if errors.Is(err, digest.ErrStaleRevision) {
			writeJSON(w, map[string]string{"status": "stale"}, http.StatusConflict)
			return
		}
		if errors.Is(err, digest.ErrStaleUIDValidity) {
			writeJSON(w, map[string]string{"status": "stale-validity"}, http.StatusConflict)
			return
		}
		if errors.Is(err, ErrBusy) {
			writeJSON(w, map[string]string{"status": "busy"}, http.StatusConflict)
			return
		}
		writeJSON(w, map[string]string{"status": "mark failed"}, http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{
		"status":  "ok",
		"left":    result.Left,
		"already": result.Already,
	}, http.StatusOK)
}

func (s *Server) handleMarkAll(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	if s.deps.MarkManyRead == nil {
		writeJSON(w, map[string]string{"status": "mark is not configured"}, http.StatusNotImplemented)
		return
	}
	var payload struct {
		UIDs      []string `json:"uids"`
		Revision  int      `json:"revision"`
		AccountID string   `json:"account_id"`
	}
	body := http.MaxBytesReader(w, r.Body, 256*1024)
	if err := json.NewDecoder(body).Decode(&payload); err != nil && !errors.Is(err, io.EOF) {
		writeJSON(w, map[string]string{"status": "bad request"}, http.StatusBadRequest)
		return
	}
	uids := normalizeUIDs(payload.UIDs)
	if len(uids) == 0 {
		writeJSON(w, map[string]string{"status": "no uids"}, http.StatusBadRequest)
		return
	}
	if len(uids) > maxMarkUIDs {
		writeJSON(w, map[string]string{"status": "too many uids"}, http.StatusBadRequest)
		return
	}
	if s.accountRunActive(payload.AccountID) {
		writeJSON(w, map[string]string{"status": "busy"}, http.StatusConflict)
		return
	}
	result, err := s.deps.MarkManyRead(payload.AccountID, digest.MarkRequest{
		UIDs:     uids,
		Revision: payload.Revision,
	})
	if err != nil {
		if errors.Is(err, ErrAccountNotFound) {
			writeJSON(w, map[string]string{"status": "not found"}, http.StatusNotFound)
			return
		}
		if errors.Is(err, digest.ErrStaleRevision) {
			writeJSON(w, map[string]string{"status": "stale"}, http.StatusConflict)
			return
		}
		if errors.Is(err, digest.ErrStaleUIDValidity) {
			writeJSON(w, map[string]string{"status": "stale-validity"}, http.StatusConflict)
			return
		}
		if errors.Is(err, ErrBusy) {
			writeJSON(w, map[string]string{"status": "busy"}, http.StatusConflict)
			return
		}
		writeJSON(w, map[string]string{"status": "mark failed"}, http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{
		"status":   "ok",
		"left":     result.Left,
		"marked":   result.Marked,
		"already":  result.Already,
		"skipped":  result.Skipped,
		"revision": result.Revision,
	}, http.StatusOK)
}

// maxMarkUIDs bounds one selection so a malformed page cannot send a large
// body that makes the journal transaction expensive.
const maxMarkUIDs = 500

// normalizeUIDs trims and deduplicates the selection, preserving its order.
func normalizeUIDs(raw []string) []string {
	seen := make(map[string]bool, len(raw))
	uids := make([]string, 0, len(raw))
	for _, value := range raw {
		uid := strings.TrimSpace(value)
		if uid == "" || seen[uid] {
			continue
		}
		seen[uid] = true
		uids = append(uids, uid)
	}
	return uids
}

func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	if s.deps.RunActive != nil && s.deps.RunActive() {
		writeJSON(w, map[string]string{"status": "busy"}, http.StatusConflict)
		return
	}
	s.mu.Lock()
	if !s.lastRefresh.IsZero() {
		remaining := 60*time.Second - s.deps.Now().Sub(s.lastRefresh)
		if remaining > 0 {
			s.mu.Unlock()
			// Round up so a client never retries before the window ends.
			seconds := int((remaining + time.Second - 1) / time.Second)
			if seconds < 1 {
				seconds = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(seconds))
			writeJSON(w, map[string]any{"status": "cooldown", "retry_after": seconds}, http.StatusTooManyRequests)
			return
		}
	}
	s.mu.Unlock()
	if s.deps.RunAsync == nil {
		writeJSON(w, map[string]string{"status": "run is not configured"}, http.StatusInternalServerError)
		return
	}
	if err := s.deps.RunAsync(true); err != nil {
		if errors.Is(err, ErrBusy) {
			writeJSON(w, map[string]string{"status": "busy"}, http.StatusConflict)
			return
		}
		writeJSON(w, map[string]string{"status": "start failed", "detail": err.Error()}, http.StatusInternalServerError)
		return
	}
	s.mu.Lock()
	s.lastRefresh = s.deps.Now()
	s.mu.Unlock()
	writeJSON(w, map[string]string{"status": "started"}, http.StatusAccepted)
}
