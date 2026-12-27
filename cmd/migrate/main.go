package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/vishalpatil20/aqueduct/internal/migrations"
	"github.com/vishalpatil20/aqueduct/internal/store"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	dbURL := os.Getenv("AQUEDUCT_DATABASE_URL")
	if dbURL == "" {
		logger.Error("AQUEDUCT_DATABASE_URL is required")
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	// Step 1: Run application schema migrations via golang-migrate.
	srcDriver, err := iofs.New(migrations.FS(), ".")
	if err != nil {
		logger.Error("load embedded migrations", "error", err)
		os.Exit(1)
	}

	migrateURL := pgx5Scheme(dbURL)
	m, err := migrate.NewWithSourceInstance("iofs", srcDriver, migrateURL)
	if err != nil {
		logger.Error("initialize migrator", "error", err)
		os.Exit(1)
	}
	defer func() {
		_, _ = m.Close()
	}()

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		logger.Error("apply schema migrations", "error", err)
		os.Exit(1)
	}
	logger.Info("schema migrations applied")

	// Step 2: Run River queue schema migrations.
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		logger.Error("connect to postgres for river migrations", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := store.MigrateRiver(ctx, pool); err != nil {
		logger.Error("apply river migrations", "error", err)
		os.Exit(1)
	}
	logger.Info("river migrations applied")
}

// pgx5Scheme converts a postgres:// or postgresql:// URL to the pgx5:// scheme
// expected by golang-migrate's pgx/v5 driver.
func pgx5Scheme(raw string) string {
	switch {
	case len(raw) > len("postgresql://") && raw[:len("postgresql://")] == "postgresql://":
		return "pgx5://" + raw[len("postgresql://"):]
	case len(raw) > len("postgres://") && raw[:len("postgres://")] == "postgres://":
		return "pgx5://" + raw[len("postgres://"):]
	default:
		return raw
	}
}
