package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadValidationAndPrecedence(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	err := os.WriteFile(cfgPath, []byte(`
database_url: postgres://from-file/db
queue_workers: 3
sync_page_size: 40
log_format: text
`), 0o600)
	require.NoError(t, err)

	t.Setenv("AQUEDUCT_CONFIG_FILE", cfgPath)
	t.Setenv("AQUEDUCT_QUEUE_WORKERS", "12")

	cfg, err := Load()
	require.NoError(t, err)
	assert.Equal(t, "postgres://from-file/db", cfg.DatabaseURL)
	assert.Equal(t, 12, cfg.QueueWorkers) // env wins over YAML
	assert.Equal(t, 40, cfg.SyncPageSize) // YAML wins over default
	assert.Equal(t, "text", cfg.LogFormat)
	assert.Equal(t, 30*time.Second, cfg.SyncRequestTimeout)

	// Invalid page size fails naming the key.
	t.Setenv("AQUEDUCT_SYNC_PAGE_SIZE", "500")
	_, err = Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "AQUEDUCT_SYNC_PAGE_SIZE")

	// Bootstrap enabled without token fails naming the key.
	t.Setenv("AQUEDUCT_SYNC_PAGE_SIZE", "50")
	t.Setenv("AQUEDUCT_BOOTSTRAP_ENABLED", "true")
	_, err = Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "AQUEDUCT_BOOTSTRAP_TOKEN")
}
