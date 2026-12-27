package api

import (
	"context"
	"net/http"
	"time"

	"github.com/vishalpatil20/aqueduct/internal/version"
)

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"version": version.Version,
	})
}

func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if s.store == nil {
		writeProblem(w, r, http.StatusServiceUnavailable, "about:blank", "Service Unavailable", "database store not initialized")
		return
	}
	if err := s.store.Ping(ctx); err != nil {
		writeProblem(w, r, http.StatusServiceUnavailable, "about:blank", "Service Unavailable", "database ping failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ready",
		"version": version.Version,
	})
}
