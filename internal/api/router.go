package api

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/vishalpatil20/aqueduct/internal/store"
	"github.com/vishalpatil20/aqueduct/internal/sync"
	"github.com/vishalpatil20/aqueduct/internal/telemetry"
)

// ServerOptions bundles dependencies for the HTTP API server.
type ServerOptions struct {
	Store            *store.Store
	Sync             *sync.Service
	Instruments      *telemetry.Instruments
	Logger           *slog.Logger
	BootstrapEnabled bool
	BootstrapToken   string
}

// Server owns the HTTP dependencies and router.
type Server struct {
	store            *store.Store
	sync             *sync.Service
	instruments      *telemetry.Instruments
	logger           *slog.Logger
	bootstrapEnabled bool
	bootstrapToken   string
}

// NewRouter builds the chi router with middleware order and the full route table.
func NewRouter(opts ServerOptions) http.Handler {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{
		store:            opts.Store,
		sync:             opts.Sync,
		instruments:      opts.Instruments,
		logger:           logger,
		bootstrapEnabled: opts.BootstrapEnabled,
		bootstrapToken:   opts.BootstrapToken,
	}

	r := chi.NewRouter()
	r.Use(RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(MetricsMiddleware(opts.Instruments))
	r.Use(middleware.Timeout(60 * time.Second))

	// Unauthenticated operational endpoints.
	r.Get("/healthz", s.handleHealthz)
	r.Get("/readyz", s.handleReadyz)
	r.Get("/status", s.handleStatus)

	r.Route("/v1", func(v1 chi.Router) {
		// Bootstrap workspace creation (gated by AQUEDUCT_BOOTSTRAP_TOKEN).
		v1.With(s.RequireBootstrapToken).Post("/workspaces", s.handleCreateWorkspace)

		// Inbound webhooks verify connector HMAC signatures instead of workspace API keys.
		v1.Post("/webhooks/{connector}/{sourceID}", s.handleWebhook)

		// Authenticated tenant API.
		v1.Group(func(authed chi.Router) {
			authed.Use(s.RequireAPIKey)

			authed.Get("/workspaces/current", s.handleGetCurrentWorkspace)
			authed.Patch("/workspaces/current", s.handleUpdateCurrentWorkspace)

			authed.Post("/sources", s.handleCreateSource)
			authed.Get("/sources", s.handleListSources)
			authed.Get("/sources/{sourceID}", s.handleGetSource)
			authed.Patch("/sources/{sourceID}", s.handleUpdateSource)
			authed.Delete("/sources/{sourceID}", s.handleDeleteSource)
			authed.Post("/sources/{sourceID}/enable", s.handleSetSourceEnabled(true))
			authed.Post("/sources/{sourceID}/disable", s.handleSetSourceEnabled(false))
			authed.Post("/sources/{sourceID}/sync", s.handleTriggerSync)

			authed.Get("/records", s.handleListRecords)
			authed.Get("/records/{recordID}", s.handleGetRecord)

			authed.Get("/runs", s.handleListRuns)
			authed.Get("/runs/{runID}", s.handleGetRun)
		})
	})

	return r
}
