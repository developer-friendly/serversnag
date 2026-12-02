package api

import (
	"context"
	"net/http"
	"time"

	"github.com/developer-friendly/serversnag/internal/httperr"
)

// ReadyResponse identifies the build answering, so the updater can tell a
// new build from the old one still shutting down.
type ReadyResponse struct {
	Version string `json:"version"`
	Digest  string `json:"digest"`
}

func (s *server) readyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if s.Ready == nil || s.Ready(ctx) != nil {
		httperr.WriteError(w, http.StatusServiceUnavailable, httperr.MsgUnavailable, httperr.CodeUnavailable)
		return
	}
	httperr.WriteBody(w, http.StatusOK, ReadyResponse{Version: s.Version, Digest: s.Digest})
}
