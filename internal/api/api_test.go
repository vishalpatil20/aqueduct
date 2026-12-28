package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/vishalpatil20/aqueduct/internal/connector/framework"
	_ "github.com/vishalpatil20/aqueduct/internal/connector/github"
	"github.com/vishalpatil20/aqueduct/internal/migrations"
	"github.com/vishalpatil20/aqueduct/internal/store"
	"github.com/vishalpatil20/aqueduct/internal/telemetry"
)

func TestHealthStatusAndAuthGuards(t *testing.T) {
	router := NewRouter(ServerOptions{
		BootstrapEnabled: false,
	})

	// /healthz returns 200 and propagates/generates X-Request-Id.
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.NotEmpty(t, rec.Header().Get("X-Request-Id"))

	// Explicit X-Request-Id is echoed back.
	req = httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("X-Request-Id", "req-custom-123")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	assert.Equal(t, "req-custom-123", rec.Header().Get("X-Request-Id"))

	// /readyz without DB returns 503 problem+json.
	req = httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Contains(t, rec.Header().Get("Content-Type"), "application/problem+json")

	// /status renders static HTML page.
	req = httptest.NewRequest(http.MethodGet, "/status", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Aqueduct")

	// /v1/records without bearer key returns 401 problem+json.
	req = httptest.NewRequest(http.MethodGet, "/v1/records", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Contains(t, rec.Header().Get("Content-Type"), "application/problem+json")

	// /v1/workspaces when bootstrap disabled returns 403.
	req = httptest.NewRequest(http.MethodPost, "/v1/workspaces", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusForbidden, rec.Code)
}

func TestCursorRoundTripAndAPIKeyVerification(t *testing.T) {
	now := time.Date(2026, 12, 27, 8, 0, 0, 123000000, time.UTC)
	cur := encodeCursor(now, "11111111-1111-1111-1111-111111111111")
	require.NotEmpty(t, cur)

	gotTime, gotID, err := decodeCursor(cur)
	require.NoError(t, err)
	require.NotNil(t, gotTime)
	assert.Equal(t, now, *gotTime)
	assert.Equal(t, "11111111-1111-1111-1111-111111111111", gotID)

	_, _, err = decodeCursor("not-valid-base64!!!")
	assert.Error(t, err)

	plain, prefix, hash, err := store.GenerateAPIKey()
	require.NoError(t, err)
	assert.Equal(t, plain[:11], prefix)
	assert.True(t, store.VerifyAPIKey(plain, hash))
	assert.False(t, store.VerifyAPIKey(plain+"x", hash))
}

func openAPITestStore(t *testing.T) *store.Store {
	t.Helper()
	dbURL := os.Getenv("AQUEDUCT_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("set AQUEDUCT_TEST_DATABASE_URL to run API Postgres integration tests")
	}

	src, err := iofs.New(migrations.FS(), ".")
	require.NoError(t, err)
	migURL := dbURL
	if len(migURL) > len("postgres://") && migURL[:len("postgres://")] == "postgres://" {
		migURL = "pgx5://" + migURL[len("postgres://"):]
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, migURL)
	require.NoError(t, err)
	defer func() { _, _ = m.Close() }()
	err = m.Up()
	if err != nil && !errors.Is(err, migrate.ErrNoChange) {
		require.NoError(t, err)
	}

	ctx := context.Background()
	st, err := store.New(ctx, dbURL, 1, 4)
	require.NoError(t, err)
	t.Cleanup(st.Close)
	require.NoError(t, store.MigrateRiver(ctx, st.Pool()))
	_, err = st.Pool().Exec(ctx, `TRUNCATE TABLE sync_runs, records, sources, workspaces, river_job RESTART IDENTITY CASCADE`)
	require.NoError(t, err)
	return st
}

func TestAPIWorkspacesSourcesWebhooksRecordsAndRuns(t *testing.T) {
	st := openAPITestStore(t)
	ctx := context.Background()
	tel, err := telemetry.Setup(ctx, "aqueduct-api-test", "error", "json")
	require.NoError(t, err)
	defer func() { _ = tel.Shutdown(ctx) }()

	t.Setenv("TEST_API_WH_SECRET", "whsec_api_test")

	router := NewRouter(ServerOptions{
		Store:            st,
		Instruments:      tel.Instruments,
		Logger:           tel.Logger,
		BootstrapEnabled: true,
		BootstrapToken:   "boot-secret",
	})

	do := func(method, path, auth string, body any, extraHeaders map[string]string) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		switch v := body.(type) {
		case nil:
		case []byte:
			buf.Write(v)
		default:
			require.NoError(t, json.NewEncoder(&buf).Encode(v))
		}
		req := httptest.NewRequest(method, path, &buf)
		if auth != "" {
			req.Header.Set("Authorization", "Bearer "+auth)
		}
		for k, val := range extraHeaders {
			req.Header.Set(k, val)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// 1. /readyz returns 200 when DB is healthy.
	assert.Equal(t, http.StatusOK, do(http.MethodGet, "/readyz", "", nil, nil).Code)

	// 2. Bootstrap workspace creation: wrong token -> 401, valid -> 201, dup slug -> 409.
	assert.Equal(t, http.StatusUnauthorized, do(http.MethodPost, "/v1/workspaces", "wrong", map[string]string{"name": "A", "slug": "a"}, nil).Code)
	wsRec := do(http.MethodPost, "/v1/workspaces", "boot-secret", map[string]string{"name": "Acme", "slug": "acme"}, nil)
	require.Equal(t, http.StatusCreated, wsRec.Code)
	var wsResp struct {
		APIKey    string          `json:"api_key"`
		Workspace store.Workspace `json:"workspace"`
	}
	require.NoError(t, json.Unmarshal(wsRec.Body.Bytes(), &wsResp))
	apiKey := wsResp.APIKey
	assert.Equal(t, http.StatusConflict, do(http.MethodPost, "/v1/workspaces", "boot-secret", map[string]string{"name": "Acme2", "slug": "acme"}, nil).Code)

	// 3. GET & PATCH /v1/workspaces/current.
	assert.Equal(t, http.StatusOK, do(http.MethodGet, "/v1/workspaces/current", apiKey, nil, nil).Code)
	patchWS := do(http.MethodPatch, "/v1/workspaces/current", apiKey, map[string]string{"name": "Acme Renamed"}, nil)
	assert.Equal(t, http.StatusOK, patchWS.Code)
	assert.Contains(t, patchWS.Body.String(), "Acme Renamed")

	// 4. Sources CRUD + enable/disable.
	badSrc := do(http.MethodPost, "/v1/sources", apiKey, map[string]any{"name": "bad", "connector": "unknown", "credentials_ref": "TOK"}, nil)
	assert.Equal(t, http.StatusBadRequest, badSrc.Code)

	srcRec := do(http.MethodPost, "/v1/sources", apiKey, map[string]any{
		"name":               "gh-main",
		"connector":          "github",
		"credentials_ref":    "GITHUB_TOKEN_DEV",
		"webhook_secret_ref": "TEST_API_WH_SECRET",
		"config":             map[string]any{"owner": "acme", "repo": "demo", "entities": []string{"issues"}},
		"schedule_interval":  300,
	}, nil)
	require.Equal(t, http.StatusCreated, srcRec.Code)
	var src store.Source
	require.NoError(t, json.Unmarshal(srcRec.Body.Bytes(), &src))

	assert.Equal(t, http.StatusOK, do(http.MethodGet, "/v1/sources", apiKey, nil, nil).Code)
	assert.Equal(t, http.StatusOK, do(http.MethodGet, "/v1/sources/"+src.ID, apiKey, nil, nil).Code)
	assert.Equal(t, http.StatusNotFound, do(http.MethodGet, "/v1/sources/00000000-0000-0000-0000-000000000000", apiKey, nil, nil).Code)
	assert.Equal(t, http.StatusOK, do(http.MethodPatch, "/v1/sources/"+src.ID, apiKey, map[string]any{"schedule_interval": 600}, nil).Code)
	assert.Equal(t, http.StatusOK, do(http.MethodPost, "/v1/sources/"+src.ID+"/disable", apiKey, nil, nil).Code)
	assert.Equal(t, http.StatusOK, do(http.MethodPost, "/v1/sources/"+src.ID+"/enable", apiKey, nil, nil).Code)

	// 5. Signed inbound webhooks -> invalid sig 401, valid sigs 202.
	whBody1 := []byte(`{"action":"opened","repository":{"full_name":"acme/demo"},"issue":{"id":101,"number":1,"title":"One","state":"open","user":{"login":"a"},"created_at":"2026-12-20T10:00:00Z","updated_at":"2026-12-21T10:00:00Z"}}`)
	whBody2 := []byte(`{"action":"opened","repository":{"full_name":"acme/demo"},"issue":{"id":102,"number":2,"title":"Two","state":"open","user":{"login":"b"},"created_at":"2026-12-20T10:00:00Z","updated_at":"2026-12-22T10:00:00Z"}}`)

	badWH := do(http.MethodPost, "/v1/webhooks/github/"+src.ID, "", whBody1, map[string]string{
		"X-GitHub-Event":      "issues",
		"X-Hub-Signature-256": "sha256=deadbeef",
	})
	assert.Equal(t, http.StatusUnauthorized, badWH.Code)

	for _, body := range [][]byte{whBody1, whBody2} {
		sig := "sha256=" + framework.ComputeHMACSHA256Hex("whsec_api_test", body)
		okWH := do(http.MethodPost, "/v1/webhooks/github/"+src.ID, "", body, map[string]string{
			"X-GitHub-Event":      "issues",
			"X-Hub-Signature-256": sig,
		})
		require.Equal(t, http.StatusAccepted, okWH.Code)
	}

	// 6. Records list with keyset pagination (limit=1) + GET /v1/records/{id}.
	p1 := do(http.MethodGet, "/v1/records?limit=1", apiKey, nil, nil)
	require.Equal(t, http.StatusOK, p1.Code)
	var page1 struct {
		Data       []store.Record `json:"data"`
		NextCursor string         `json:"next_cursor"`
		HasMore    bool           `json:"has_more"`
	}
	require.NoError(t, json.Unmarshal(p1.Body.Bytes(), &page1))
	require.Len(t, page1.Data, 1)
	assert.True(t, page1.HasMore)
	assert.NotEmpty(t, page1.NextCursor)

	p2 := do(http.MethodGet, "/v1/records?limit=1&cursor="+page1.NextCursor, apiKey, nil, nil)
	require.Equal(t, http.StatusOK, p2.Code)
	var page2 struct {
		Data    []store.Record `json:"data"`
		HasMore bool           `json:"has_more"`
	}
	require.NoError(t, json.Unmarshal(p2.Body.Bytes(), &page2))
	require.Len(t, page2.Data, 1)
	assert.False(t, page2.HasMore)
	assert.NotEqual(t, page1.Data[0].ID, page2.Data[0].ID)

	assert.Equal(t, http.StatusOK, do(http.MethodGet, "/v1/records/"+page1.Data[0].ID, apiKey, nil, nil).Code)
	assert.Equal(t, http.StatusNotFound, do(http.MethodGet, "/v1/records/00000000-0000-0000-0000-000000000000", apiKey, nil, nil).Code)

	// 7. Runs list & get (empty + 404).
	assert.Equal(t, http.StatusOK, do(http.MethodGet, "/v1/runs?source_id="+src.ID, apiKey, nil, nil).Code)
	assert.Equal(t, http.StatusNotFound, do(http.MethodGet, "/v1/runs/00000000-0000-0000-0000-000000000000", apiKey, nil, nil).Code)

	// 8. Delete source -> 204.
	assert.Equal(t, http.StatusNoContent, do(http.MethodDelete, "/v1/sources/"+src.ID, apiKey, nil, nil).Code)
}
