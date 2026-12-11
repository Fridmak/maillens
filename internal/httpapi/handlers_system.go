package httpapi

import (
	"io"
	"net/http"

	"github.com/Fridmak/maillens/internal/web"
)

type selfcheckPayload struct {
	LLM bool `json:"llm"`
}

func (s *Server) handleSelfcheck(w http.ResponseWriter, r *http.Request) {
	if !s.localRequest(r) {
		writeJSON(w, map[string]string{"status": "forbidden"}, http.StatusForbidden)
		return
	}
	payload, err := decodeJSON[selfcheckPayload](w, r)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	if s.deps.Selfcheck == nil {
		writeJSON(w, map[string]string{"status": "selfcheck is not configured"}, http.StatusInternalServerError)
		return
	}
	checks := s.deps.Selfcheck(r.Context(), payload.LLM)
	allOK := true
	for _, check := range checks {
		if !check.OK {
			allOK = false
		}
	}
	writeJSON(w, map[string]any{"checks": checks, "ok": allOK}, http.StatusOK)
}

func (s *Server) handleCSS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, s.deps.CSS())
}

// handleManifest serves the PWA manifest from the root so its scope covers
// the whole app.
func (s *Server) handleManifest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(web.Manifest())
}

// handleServiceWorker serves the root-scoped service worker.
func (s *Server) handleServiceWorker(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Service-Worker-Allowed", "/")
	_, _ = w.Write(web.ServiceWorker())
}

// handleIcon serves the PNG icons referenced by the manifest.
func (s *Server) handleIcon(w http.ResponseWriter, r *http.Request) {
	var payload []byte
	switch r.URL.Path {
	case "/assets/icon-192.png":
		payload = web.Icon192()
	case "/assets/icon-512.png":
		payload = web.Icon512()
	case "/assets/icon-1024.png":
		payload = web.Icon1024()
	case "/assets/icon-maskable-512.png":
		payload = web.IconMaskable()
	default:
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(payload)
}

func (s *Server) handleFavicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(s.deps.Favicon())
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	payload := map[string]any{"status": "ok", "app": "MailLens", "port": s.port, "version": s.deps.Version}
	if s.deps.Digest != nil {
		if d, err := s.deps.Digest(); err == nil {
			payload["digest"] = map[string]any{
				"generated": d.Generated,
				"total":     d.Total,
				"mode":      d.Mode,
			}
		}
	}
	writeJSON(w, payload, http.StatusOK)
}

// handleUpdate reports the latest published release.
func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	if s.deps.UpdateCheck == nil {
		writeJSON(w, map[string]string{"status": "update check is not configured"}, http.StatusNotImplemented)
		return
	}
	result, err := s.deps.UpdateCheck(r.Context())
	if err != nil {
		writeJSON(w, map[string]string{"status": "error", "detail": err.Error()}, http.StatusBadGateway)
		return
	}
	writeJSON(w, result, http.StatusOK)
}
