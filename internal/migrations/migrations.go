package migrations

import (
	"io/fs"

	sqlmigrations "github.com/vishalpatil20/aqueduct/migrations"
)

// FS returns an embedded filesystem containing the SQL migration files.
// Go's //go:embed forbids parent traversal (../../migrations), so this
// package re-exports the embedded FS from migrations/embed.go.
func FS() fs.FS {
	return sqlmigrations.FS
}
