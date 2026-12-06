package httpapi

import (
	"net/http"

	"github.com/Fridmak/maillens/internal/web"
)

// handleFont serves one embedded WOFF2 face.
//
// Fonts are immutable for a given build, so they get a long cache lifetime.
// Unknown names and traversal attempts are rejected by web.Font's allow-list.
func (s *Server) handleFont(w http.ResponseWriter, r *http.Request) {
	payload, ok := web.Font(r.PathValue("name"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "font/woff2")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	_, _ = w.Write(payload)
}
