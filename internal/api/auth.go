package api

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	"github.com/vishalpatil20/aqueduct/internal/store"
)

type ctxKeyWorkspace struct{}

func extractBearer(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) < 7 || !strings.EqualFold(auth[:7], "Bearer ") {
		return ""
	}
	return strings.TrimSpace(auth[7:])
}

// RequireAPIKey authenticates requests using a workspace bearer API key.
func (s *Server) RequireAPIKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := extractBearer(r)
		if token == "" {
			errUnauthorized(w, r, "missing bearer API key")
			return
		}
		hash := store.HashAPIKey(token)
		ws, err := s.store.GetWorkspaceByAPIKeyHash(r.Context(), hash)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				errUnauthorized(w, r, "invalid API key")
				return
			}
			errInternal(w, r, "authentication lookup failed")
			return
		}
		if !store.VerifyAPIKey(token, ws.APIKeyHash) {
			errUnauthorized(w, r, "invalid API key")
			return
		}
		ctx := context.WithValue(r.Context(), ctxKeyWorkspace{}, ws)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequireBootstrapToken gates workspace creation when bootstrap is enabled.
func (s *Server) RequireBootstrapToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.bootstrapEnabled {
			errForbidden(w, r, "workspace bootstrap is disabled")
			return
		}
		token := extractBearer(r)
		if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.bootstrapToken)) != 1 {
			errUnauthorized(w, r, "invalid bootstrap token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func workspaceFromContext(ctx context.Context) store.Workspace {
	ws, _ := ctx.Value(ctxKeyWorkspace{}).(store.Workspace)
	return ws
}
