package httpapi

import (
	"errors"
	"net/http"
	"strings"
)

// writeAccountError maps a mailbox mutation failure to a client or server
// status: rejected input stays 400, while a failed config, keystore or journal
// write is a server-side problem and must not look like a bad form value.
func writeAccountError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	if errors.Is(err, ErrStorage) {
		status = http.StatusInternalServerError
	}
	writeJSON(w, map[string]string{"status": "error", "detail": err.Error()}, status)
}

// handleAccounts lists the mailboxes for the header switcher.
func (s *Server) handleAccounts(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.deps.LoadConfig()
	if err != nil {
		writeJSON(w, map[string]string{"status": "config is not available"}, http.StatusInternalServerError)
		return
	}
	cfg = cfg.Normalized()
	accounts := make([]map[string]any, 0, len(cfg.Accounts))
	for _, account := range cfg.Accounts {
		accounts = append(accounts, map[string]any{
			"id":           account.ID,
			"email":        account.Email,
			"active":       account.ID == cfg.ActiveAccount,
			"private_mode": account.PrivateMode,
		})
	}
	writeJSON(w, map[string]any{"accounts": accounts, "active": cfg.ActiveAccount}, http.StatusOK)
}

// handleAccountSelect switches the account shown in the UI.
func (s *Server) handleAccountSelect(w http.ResponseWriter, r *http.Request) {
	if !s.localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	if s.deps.SetActiveAccount == nil {
		writeJSON(w, map[string]string{"status": "accounts are not configured"}, http.StatusNotImplemented)
		return
	}
	payload, err := decodeJSON[struct {
		ID string `json:"id"`
	}](w, r)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	if err := s.deps.SetActiveAccount(strings.TrimSpace(payload.ID)); err != nil {
		writeAccountError(w, err)
		return
	}
	writeJSON(w, map[string]string{"status": "ok"}, http.StatusOK)
}

// handleAccountAdd creates one mailbox profile.
func (s *Server) handleAccountAdd(w http.ResponseWriter, r *http.Request) {
	if !s.localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	if s.deps.AddAccount == nil {
		writeJSON(w, map[string]string{"status": "accounts are not configured"}, http.StatusNotImplemented)
		return
	}
	payload, err := decodeJSON[struct {
		Email       string `json:"email"`
		IMAPHost    string `json:"imap_host"`
		Password    string `json:"password"`
		PrivateMode *bool  `json:"private_mode"`
	}](w, r)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	privateMode := false
	if s.deps.PrivateDefault != nil {
		privateMode = s.deps.PrivateDefault()
	}
	if payload.PrivateMode != nil {
		privateMode = *payload.PrivateMode
	}
	account, err := s.deps.AddAccount(payload.Email, payload.IMAPHost, payload.Password, privateMode)
	if err != nil {
		writeAccountError(w, err)
		return
	}
	writeJSON(w, map[string]any{"status": "ok", "id": account.ID}, http.StatusOK)
}

// handleAccountRemove deletes one mailbox profile, keeping its files.
func (s *Server) handleAccountRemove(w http.ResponseWriter, r *http.Request) {
	if !s.localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	if s.deps.RemoveAccount == nil {
		writeJSON(w, map[string]string{"status": "accounts are not configured"}, http.StatusNotImplemented)
		return
	}
	payload, err := decodeJSON[struct {
		ID string `json:"id"`
	}](w, r)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	if err := s.deps.RemoveAccount(strings.TrimSpace(payload.ID)); err != nil {
		writeAccountError(w, err)
		return
	}
	writeJSON(w, map[string]string{"status": "ok"}, http.StatusOK)
}
