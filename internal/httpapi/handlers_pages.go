package httpapi

import (
	"net/http"
	"strings"

	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/web"
)

// handleIndex renders the digest of the active mailbox.
func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	accountID := ""
	var d domain.Digest
	if s.deps.DigestWithAccount != nil {
		value, id, err := s.deps.DigestWithAccount()
		if err != nil {
			http.Error(w, "digest is not available", http.StatusInternalServerError)
			return
		}
		d, accountID = value, id
	} else {
		value, err := s.deps.Digest()
		if err != nil {
			http.Error(w, "digest is not available", http.StatusInternalServerError)
			return
		}
		d = value
	}
	presenter := web.NewPresenter(s.deps.Location(), s.deps.Now())
	presenter.AccountID = accountID
	writeHTML(w, renderDigest(d, presenter))
}

// handleOpenAccount activates a mailbox from a notification link and redirects
// to the clean digest page.
//
// Only top-level navigations are accepted: a cross-site image or prefetch must
// not rewrite the stored active account. Clients that omit Fetch Metadata
// (older WebViews, curl) stay supported.
func (s *Server) handleOpenAccount(w http.ResponseWriter, r *http.Request) {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "none" && site != "same-origin" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if mode := r.Header.Get("Sec-Fetch-Mode"); mode != "" && mode != "navigate" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id != "" && s.deps.SetActiveAccount != nil {
		if err := s.deps.SetActiveAccount(id); err != nil && s.deps.Logger != nil {
			s.deps.Logger("open account: " + err.Error())
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.deps.LoadConfig()
	if err != nil {
		http.Error(w, "config is not available", http.StatusInternalServerError)
		return
	}
	instructions, err := s.deps.Instructions()
	if err != nil {
		http.Error(w, "prompt is not available", http.StatusInternalServerError)
		return
	}
	passwordSet, apiKeySet := s.secretStatus()
	writeHTML(w, renderSettings(cfg, instructions, s.deps.Contract, passwordSet, apiKeySet, s.maskedAPIKey(), s.secretProblem(), s.deps.Version))
}

// handleSettingsSwitch applies the mailbox picked in the settings selector and
// redirects back to the page.
//
// The selector is a plain form, so switching accounts works before any script
// runs. A missing or unknown identifier is rejected without touching the
// stored config.
func (s *Server) handleSettingsSwitch(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	id := strings.TrimSpace(r.PostFormValue("account"))
	if id == "" || s.deps.SetActiveAccount == nil {
		http.Error(w, "account is not available", http.StatusBadRequest)
		return
	}
	if err := s.deps.SetActiveAccount(id); err != nil {
		http.Error(w, "account is not available", http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/settings", http.StatusSeeOther)
}

func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request) {
	writeHTML(w, renderCheck())
}

func (s *Server) handleHelpPassword(w http.ResponseWriter, r *http.Request) {
	writeHTML(w, web.RenderHelpPassword())
}

// digestResponse is the JSON view of the digest.
//
// Running is transport state from the run lock and is never written to
// digest.json, so the file keeps the domain.Digest contract.
type digestResponse struct {
	domain.Digest
	Running bool `json:"running"`
}

func (s *Server) handleDigest(w http.ResponseWriter, r *http.Request) {
	d, err := s.deps.Digest()
	if err != nil {
		http.Error(w, "digest is not available", http.StatusInternalServerError)
		return
	}
	running := s.deps.RunActive != nil && s.deps.RunActive()
	writeJSON(w, digestResponse{Digest: d, Running: running}, http.StatusOK)
}
