package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/vishalpatil20/aqueduct/internal/store"
)

func (s *Server) handleListRuns(w http.ResponseWriter, r *http.Request) {
	ws := workspaceFromContext(r.Context())
	q := r.URL.Query()
	limit := 50
	if raw := q.Get("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 200 {
			errBadRequest(w, r, "limit must be an integer between 1 and 200")
			return
		}
		limit = v
	}
	runs, err := s.store.ListSyncRuns(r.Context(), ws.ID, q.Get("source_id"), limit)
	if err != nil {
		if errors.Is(err, store.ErrInvalidInput) {
			errBadRequest(w, r, "invalid source_id")
			return
		}
		errInternal(w, r, "failed to list sync runs")
		return
	}
	if runs == nil {
		runs = []store.SyncRun{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": runs})
}

func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	ws := workspaceFromContext(r.Context())
	run, err := s.store.GetSyncRun(r.Context(), ws.ID, chi.URLParam(r, "runID"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrInvalidInput) {
			errNotFound(w, r, "sync run not found")
			return
		}
		errInternal(w, r, "failed to fetch sync run")
		return
	}
	writeJSON(w, http.StatusOK, run)
}
