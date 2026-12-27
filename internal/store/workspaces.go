package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// Workspace represents a tenant in Aqueduct.
type Workspace struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Slug         string    `json:"slug"`
	APIKeyPrefix string    `json:"api_key_prefix"`
	APIKeyHash   string    `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// GenerateAPIKey returns a plaintext bearer API key, its display prefix, and
// its SHA-256 hex digest. Only the prefix and digest are persisted.
func GenerateAPIKey() (plain, prefix, hash string, err error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", "", "", fmt.Errorf("generate api key: %w", err)
	}
	plain = "aq_" + hex.EncodeToString(buf)
	prefix = plain[:11]
	hash = HashAPIKey(plain)
	return plain, prefix, hash, nil
}

// HashAPIKey computes the SHA-256 hex digest of an API key.
func HashAPIKey(plain string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(plain)))
	return hex.EncodeToString(sum[:])
}

// VerifyAPIKey compares a plaintext key against a stored SHA-256 hex hash in
// constant time.
func VerifyAPIKey(plain, storedHash string) bool {
	computed := HashAPIKey(plain)
	if len(computed) != len(storedHash) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(computed), []byte(storedHash)) == 1
}

// CreateWorkspace inserts a workspace and returns the created record alongside
// its plaintext API key (shown once).
func (s *Store) CreateWorkspace(ctx context.Context, name, slug string) (Workspace, string, error) {
	plain, prefix, hash, err := GenerateAPIKey()
	if err != nil {
		return Workspace{}, "", err
	}
	return s.CreateWorkspaceWithKey(ctx, name, slug, plain, prefix, hash)
}

// CreateWorkspaceWithKey inserts a workspace using a pre-generated key triplet
// (useful for deterministic dev seeding).
func (s *Store) CreateWorkspaceWithKey(ctx context.Context, name, slug, plain, prefix, hash string) (Workspace, string, error) {
	var ws Workspace
	err := s.pool.QueryRow(ctx, `
		INSERT INTO workspaces (name, slug, api_key_prefix, api_key_hash)
		VALUES ($1, $2, $3, $4)
		RETURNING id, name, slug, api_key_prefix, api_key_hash, created_at, updated_at
	`, strings.TrimSpace(name), strings.TrimSpace(slug), prefix, hash).Scan(
		&ws.ID, &ws.Name, &ws.Slug, &ws.APIKeyPrefix, &ws.APIKeyHash, &ws.CreatedAt, &ws.UpdatedAt,
	)
	if err != nil {
		return Workspace{}, "", MapError(err)
	}
	return ws, plain, nil
}

// GetWorkspaceByID retrieves a workspace by UUID.
func (s *Store) GetWorkspaceByID(ctx context.Context, id string) (Workspace, error) {
	var ws Workspace
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, slug, api_key_prefix, api_key_hash, created_at, updated_at
		FROM workspaces
		WHERE id = $1
	`, id).Scan(
		&ws.ID, &ws.Name, &ws.Slug, &ws.APIKeyPrefix, &ws.APIKeyHash, &ws.CreatedAt, &ws.UpdatedAt,
	)
	if err != nil {
		return Workspace{}, MapError(err)
	}
	return ws, nil
}

// GetWorkspaceBySlug retrieves a workspace by slug.
func (s *Store) GetWorkspaceBySlug(ctx context.Context, slug string) (Workspace, error) {
	var ws Workspace
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, slug, api_key_prefix, api_key_hash, created_at, updated_at
		FROM workspaces
		WHERE slug = $1
	`, strings.TrimSpace(slug)).Scan(
		&ws.ID, &ws.Name, &ws.Slug, &ws.APIKeyPrefix, &ws.APIKeyHash, &ws.CreatedAt, &ws.UpdatedAt,
	)
	if err != nil {
		return Workspace{}, MapError(err)
	}
	return ws, nil
}

// GetWorkspaceByAPIKeyHash retrieves a workspace matching the SHA-256 hex key hash.
func (s *Store) GetWorkspaceByAPIKeyHash(ctx context.Context, hash string) (Workspace, error) {
	var ws Workspace
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, slug, api_key_prefix, api_key_hash, created_at, updated_at
		FROM workspaces
		WHERE api_key_hash = $1
	`, hash).Scan(
		&ws.ID, &ws.Name, &ws.Slug, &ws.APIKeyPrefix, &ws.APIKeyHash, &ws.CreatedAt, &ws.UpdatedAt,
	)
	if err != nil {
		return Workspace{}, MapError(err)
	}
	return ws, nil
}

// UpdateWorkspace updates mutable workspace fields.
func (s *Store) UpdateWorkspace(ctx context.Context, id, name string) (Workspace, error) {
	var ws Workspace
	err := s.pool.QueryRow(ctx, `
		UPDATE workspaces
		SET name = $2, updated_at = now()
		WHERE id = $1
		RETURNING id, name, slug, api_key_prefix, api_key_hash, created_at, updated_at
	`, id, strings.TrimSpace(name)).Scan(
		&ws.ID, &ws.Name, &ws.Slug, &ws.APIKeyPrefix, &ws.APIKeyHash, &ws.CreatedAt, &ws.UpdatedAt,
	)
	if err != nil {
		return Workspace{}, MapError(err)
	}
	return ws, nil
}
