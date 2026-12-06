package httpapi

import (
	"net/http"
)

// handleUsage returns the shared daily model usage.
//
// The response contains aggregate counts only: no subjects, addresses or
// prompt text. A server without the callback returns an empty status so a
// partially wired test server still renders a page.
func (s *Server) handleUsage(w http.ResponseWriter, _ *http.Request) {
	status := UsageStatus{}
	if s.deps.Usage != nil {
		status = s.deps.Usage()
	}
	writeJSON(w, status, http.StatusOK)
}
