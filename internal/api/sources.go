package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/vishalpatil20/aqueduct/internal/connector"
	"github.com/vishalpatil20/aqueduct/internal/store"
)

type createSourceRequest struct {
	Name             string          `json:"name"`
	Connector        string          `json:"connector"`
	CredentialsRef   string          `json:"credentials_ref"`
	WebhookSecretRef string          `json:"webhook_secret_ref"`
	Config           json.RawMessage `json:"config"`
	ScheduleInterval int             `json:"schedule_interval"`
	Enabled          *bool           `json:"enabled"`
}

type updateSourceRequest struct {
	Name             *string         `json:"name"`
	CredentialsRef   *string         `json:"credentials_ref"`
	WebhookSecretRef *string         `json:"webhook_secret_ref"`
	Config           json.RawMessage `json:"config"`
	ScheduleInterval *int            `json:"schedule_interval"`
}

func (s *Server) handleCreateSource(w http.ResponseWriter, r *http.Request) {
	ws := workspaceFromContext(r.Context())
	var req createSourceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errBadRequest(w, r, "invalid JSON body")
		return
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Connector) == "" || strings.TrimSpace(req.CredentialsRef) == "" {
		errBadRequest(w, r, "name, connector, and credentials_ref are required")
		return
	}
	if req.ScheduleInterval < 0 {
		errBadRequest(w, r, "schedule_interval must be >= 0")
		return
	}
	// Validate connector config early without calling upstream APIs.
	if _, err := connector.New(req.Connector, connector.SourceSpec{
		Name:             req.Name,
		Connector:        req.Connector,
		CredentialsRef:   req.CredentialsRef,
		WebhookSecretRef: req.WebhookSecretRef,
		Config:           req.Config,
	}, nil); err != nil {
		errBadRequest(w, r, err.Error())
		return
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	interval := req.ScheduleInterval
	if interval == 0 {
		interval = 300
	}
	src, err := s.store.CreateSource(r.Context(), store.CreateSourceInput{
		WorkspaceID:      ws.ID,
		Name:             strings.TrimSpace(req.Name),
		Connector:        strings.TrimSpace(req.Connector),
		CredentialsRef:   strings.TrimSpace(req.CredentialsRef),
		WebhookSecretRef: strings.TrimSpace(req.WebhookSecretRef),
		Config:           req.Config,
		ScheduleInterval: interval,
		Enabled:          enabled,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			errConflict(w, r, "source name already exists in workspace")
			return
		}
		errInternal(w, r, "failed to create source")
		return
	}
	writeJSON(w, http.StatusCreated, src)
}

func (s *Server) handleListSources(w http.ResponseWriter, r *http.Request) {
	ws := workspaceFromContext(r.Context())
	sources, err := s.store.ListSources(r.Context(), ws.ID)
	if err != nil {
		errInternal(w, r, "failed to list sources")
		return
	}
	if sources == nil {
		sources = []store.Source{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": sources})
}

func (s *Server) handleGetSource(w http.ResponseWriter, r *http.Request) {
	ws := workspaceFromContext(r.Context())
	src, err := s.store.GetSource(r.Context(), ws.ID, chi.URLParam(r, "sourceID"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrInvalidInput) {
			errNotFound(w, r, "source not found")
			return
		}
		errInternal(w, r, "failed to fetch source")
		return
	}
	writeJSON(w, http.StatusOK, src)
}

func (s *Server) handleUpdateSource(w http.ResponseWriter, r *http.Request) {
	ws := workspaceFromContext(r.Context())
	var req updateSourceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errBadRequest(w, r, "invalid JSON body")
		return
	}
	src, err := s.store.UpdateSource(r.Context(), ws.ID, chi.URLParam(r, "sourceID"), store.UpdateSourceInput{
		Name:             req.Name,
		CredentialsRef:   req.CredentialsRef,
		WebhookSecretRef: req.WebhookSecretRef,
		Config:           req.Config,
		ScheduleInterval: req.ScheduleInterval,
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrInvalidInput) {
			errNotFound(w, r, "source not found")
			return
		}
		if errors.Is(err, store.ErrConflict) {
			errConflict(w, r, "source name already exists")
			return
		}
		errInternal(w, r, "failed to update source")
		return
	}
	writeJSON(w, http.StatusOK, src)
}

func (s *Server) handleDeleteSource(w http.ResponseWriter, r *http.Request) {
	ws := workspaceFromContext(r.Context())
	if err := s.store.DeleteSource(r.Context(), ws.ID, chi.URLParam(r, "sourceID")); err != nil {
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrInvalidInput) {
			errNotFound(w, r, "source not found")
			return
		}
		errInternal(w, r, "failed to delete source")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSetSourceEnabled(enabled bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ws := workspaceFromContext(r.Context())
		src, err := s.store.SetSourceEnabled(r.Context(), ws.ID, chi.URLParam(r, "sourceID"), enabled)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrInvalidInput) {
				errNotFound(w, r, "source not found")
				return
			}
			errInternal(w, r, "failed to update source state")
			return
		}
		writeJSON(w, http.StatusOK, src)
	}
}

func (s *Server) handleTriggerSync(w http.ResponseWriter, r *http.Request) {
	ws := workspaceFromContext(r.Context())
	src, err := s.store.GetSource(r.Context(), ws.ID, chi.URLParam(r, "sourceID"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrInvalidInput) {
			errNotFound(w, r, "source not found")
			return
		}
		errInternal(w, r, "failed to fetch source")
		return
	}
	if s.sync == nil {
		errInternal(w, r, "sync service unavailable")
		return
	}
	run, err := s.sync.EnqueueSource(r.Context(), src, "manual")
	if err != nil {
		errInternal(w, r, "failed to enqueue sync run")
		return
	}
	writeJSON(w, http.StatusAccepted, run)
}
