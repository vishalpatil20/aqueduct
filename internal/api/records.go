package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/vishalpatil20/aqueduct/internal/store"
)

func (s *Server) handleListRecords(w http.ResponseWriter, r *http.Request) {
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

	cursorUpdatedAt, cursorID, err := decodeCursor(q.Get("cursor"))
	if err != nil {
		errBadRequest(w, r, err.Error())
		return
	}

	records, hasMore, err := s.store.ListRecords(r.Context(), store.ListRecordsParams{
		WorkspaceID:     ws.ID,
		SourceID:        q.Get("source_id"),
		Entity:          q.Get("entity"),
		Connector:       q.Get("connector"),
		CursorUpdatedAt: cursorUpdatedAt,
		CursorID:        cursorID,
		Limit:           limit,
	})
	if err != nil {
		if errors.Is(err, store.ErrInvalidInput) {
			errBadRequest(w, r, "invalid filter parameter")
			return
		}
		errInternal(w, r, "failed to list records")
		return
	}

	nextCursor := ""
	if hasMore && len(records) > 0 {
		last := records[len(records)-1]
		nextCursor = encodeCursor(last.UpdatedAt, last.ID)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"data":        records,
		"next_cursor": nextCursor,
		"has_more":    hasMore,
	})
}

func (s *Server) handleGetRecord(w http.ResponseWriter, r *http.Request) {
	ws := workspaceFromContext(r.Context())
	rec, err := s.store.GetRecord(r.Context(), ws.ID, chi.URLParam(r, "recordID"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrInvalidInput) {
			errNotFound(w, r, "record not found")
			return
		}
		errInternal(w, r, "failed to fetch record")
		return
	}
	writeJSON(w, http.StatusOK, rec)
}
