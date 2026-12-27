package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/vishalpatil20/aqueduct/internal/store"
)

type createWorkspaceRequest struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type updateWorkspaceRequest struct {
	Name string `json:"name"`
}

func (s *Server) handleCreateWorkspace(w http.ResponseWriter, r *http.Request) {
	var req createWorkspaceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errBadRequest(w, r, "invalid JSON body")
		return
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Slug) == "" {
		errBadRequest(w, r, "name and slug are required")
		return
	}
	ws, apiKey, err := s.store.CreateWorkspace(r.Context(), req.Name, req.Slug)
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			errConflict(w, r, "workspace slug already exists")
			return
		}
		errInternal(w, r, "failed to create workspace")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"workspace": ws,
		"api_key":   apiKey,
	})
}

func (s *Server) handleGetCurrentWorkspace(w http.ResponseWriter, r *http.Request) {
	ws := workspaceFromContext(r.Context())
	writeJSON(w, http.StatusOK, ws)
}

func (s *Server) handleUpdateCurrentWorkspace(w http.ResponseWriter, r *http.Request) {
	ws := workspaceFromContext(r.Context())
	var req updateWorkspaceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errBadRequest(w, r, "invalid JSON body")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		errBadRequest(w, r, "name is required")
		return
	}
	updated, err := s.store.UpdateWorkspace(r.Context(), ws.ID, req.Name)
	if err != nil {
		errInternal(w, r, "failed to update workspace")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}
