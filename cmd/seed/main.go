package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/vishalpatil20/aqueduct/internal/store"
)

const (
	devWorkspaceSlug = "dev"
	devWorkspaceName = "Development Workspace"
	devSourceName    = "github-demo"
	devCredsRef      = "GITHUB_TOKEN_DEV"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	dbURL := os.Getenv("AQUEDUCT_DATABASE_URL")
	if dbURL == "" {
		logger.Error("AQUEDUCT_DATABASE_URL is required")
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st, err := store.New(ctx, dbURL, 1, 4)
	if err != nil {
		logger.Error("connect to postgres", "error", err)
		os.Exit(1)
	}
	defer st.Close()

	ws, err := st.GetWorkspaceBySlug(ctx, devWorkspaceSlug)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			logger.Error("lookup dev workspace", "error", err)
			os.Exit(1)
		}
		var plainKey string
		ws, plainKey, err = st.CreateWorkspace(ctx, devWorkspaceName, devWorkspaceSlug)
		if err != nil {
			logger.Error("create dev workspace", "error", err)
			os.Exit(1)
		}
		logger.Info("seeded dev workspace",
			"workspace_id", ws.ID,
			"slug", ws.Slug,
			"api_key", plainKey,
			"api_key_prefix", ws.APIKeyPrefix,
		)
	} else {
		logger.Info("dev workspace already exists", "workspace_id", ws.ID, "slug", ws.Slug, "api_key_prefix", ws.APIKeyPrefix)
	}

	sources, err := st.ListSources(ctx, ws.ID)
	if err != nil {
		logger.Error("list sources", "error", err)
		os.Exit(1)
	}
	for _, src := range sources {
		if src.Name == devSourceName {
			logger.Info("dev github source already exists", "source_id", src.ID, "enabled", src.Enabled)
			return
		}
	}

	cfg, _ := json.Marshal(map[string]any{
		"owner":    "vishalpatil20",
		"repo":     "aqueduct",
		"entities": []string{"issues"},
	})
	src, err := st.CreateSource(ctx, store.CreateSourceInput{
		WorkspaceID:      ws.ID,
		Name:             devSourceName,
		Connector:        "github",
		CredentialsRef:   devCredsRef,
		WebhookSecretRef: "GITHUB_WEBHOOK_SECRET_DEV",
		Config:           cfg,
		ScheduleInterval: 300,
		Enabled:          false,
	})
	if err != nil {
		logger.Error("create dev github source", "error", err)
		os.Exit(1)
	}
	logger.Info("seeded disabled dev github source", "source_id", src.ID, "name", src.Name, "credentials_ref", src.CredentialsRef)
}
