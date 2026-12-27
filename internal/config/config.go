package config

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/env"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
)

const envPrefix = "AQUEDUCT_"

// Config holds all validated runtime configuration for Aqueduct.
type Config struct {
	HTTPAddr           string        `koanf:"http_addr"`
	MetricsAddr        string        `koanf:"metrics_addr"`
	DatabaseURL        string        `koanf:"database_url"`
	DatabaseMaxConns   int32         `koanf:"database_max_conns"`
	DatabaseMinConns   int32         `koanf:"database_min_conns"`
	LogLevel           string        `koanf:"log_level"`
	LogFormat          string        `koanf:"log_format"`
	QueueWorkers       int           `koanf:"queue_workers"`
	SyncMaxConcurrent  int           `koanf:"sync_max_concurrent"`
	SyncPageSize       int           `koanf:"sync_page_size"`
	SyncRequestTimeout time.Duration `koanf:"sync_request_timeout"`
	BootstrapEnabled   bool          `koanf:"bootstrap_enabled"`
	BootstrapToken     string        `koanf:"bootstrap_token"`
}

// Defaults returns a Config populated with the documented default values.
func Defaults() Config {
	return Config{
		HTTPAddr:           ":8080",
		MetricsAddr:        ":9090",
		DatabaseMaxConns:   20,
		DatabaseMinConns:   2,
		LogLevel:           "info",
		LogFormat:          "json",
		QueueWorkers:       8,
		SyncMaxConcurrent:  4,
		SyncPageSize:       100,
		SyncRequestTimeout: 30 * time.Second,
		BootstrapEnabled:   false,
	}
}

// Load reads configuration from an optional YAML file at AQUEDUCT_CONFIG_FILE
// and overlays environment variables prefixed with AQUEDUCT_. Environment
// variables always take precedence over file values and defaults.
func Load() (Config, error) {
	k := koanf.New(".")

	if path := strings.TrimSpace(os.Getenv("AQUEDUCT_CONFIG_FILE")); path != "" {
		if err := k.Load(file.Provider(path), yaml.Parser()); err != nil {
			return Config{}, fmt.Errorf("config_file: load %q: %w", path, err)
		}
	}

	if err := k.Load(env.Provider(envPrefix, ".", func(s string) string {
		key := strings.TrimPrefix(s, envPrefix)
		if key == "CONFIG_FILE" {
			return ""
		}
		return strings.ToLower(key)
	}), nil); err != nil {
		return Config{}, fmt.Errorf("env: %w", err)
	}

	cfg := Defaults()
	if err := k.Unmarshal("", &cfg); err != nil {
		return Config{}, fmt.Errorf("unmarshal: %w", err)
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate checks every constraint on Config and returns an error naming the
// invalid configuration key when validation fails.
func (c Config) Validate() error {
	if strings.TrimSpace(c.HTTPAddr) == "" {
		return fmt.Errorf("AQUEDUCT_HTTP_ADDR must not be empty")
	}
	if strings.TrimSpace(c.MetricsAddr) == "" {
		return fmt.Errorf("AQUEDUCT_METRICS_ADDR must not be empty")
	}
	if strings.TrimSpace(c.DatabaseURL) == "" {
		return fmt.Errorf("AQUEDUCT_DATABASE_URL is required")
	}
	if c.DatabaseMinConns < 0 {
		return fmt.Errorf("AQUEDUCT_DATABASE_MIN_CONNS must be >= 0")
	}
	if c.DatabaseMaxConns < 1 {
		return fmt.Errorf("AQUEDUCT_DATABASE_MAX_CONNS must be >= 1")
	}
	if c.DatabaseMinConns > c.DatabaseMaxConns {
		return fmt.Errorf("AQUEDUCT_DATABASE_MIN_CONNS must be <= AQUEDUCT_DATABASE_MAX_CONNS")
	}
	if !slices.Contains([]string{"debug", "info", "warn", "error"}, strings.ToLower(c.LogLevel)) {
		return fmt.Errorf("AQUEDUCT_LOG_LEVEL must be one of debug, info, warn, error")
	}
	if !slices.Contains([]string{"json", "text"}, strings.ToLower(c.LogFormat)) {
		return fmt.Errorf("AQUEDUCT_LOG_FORMAT must be one of json, text")
	}
	if c.QueueWorkers < 1 {
		return fmt.Errorf("AQUEDUCT_QUEUE_WORKERS must be >= 1")
	}
	if c.SyncMaxConcurrent < 1 {
		return fmt.Errorf("AQUEDUCT_SYNC_MAX_CONCURRENT must be >= 1")
	}
	if c.SyncPageSize < 1 || c.SyncPageSize > 100 {
		return fmt.Errorf("AQUEDUCT_SYNC_PAGE_SIZE must be between 1 and 100")
	}
	if c.SyncRequestTimeout <= 0 {
		return fmt.Errorf("AQUEDUCT_SYNC_REQUEST_TIMEOUT must be > 0")
	}
	if c.BootstrapEnabled && strings.TrimSpace(c.BootstrapToken) == "" {
		return fmt.Errorf("AQUEDUCT_BOOTSTRAP_TOKEN is required when AQUEDUCT_BOOTSTRAP_ENABLED is true")
	}
	return nil
}
