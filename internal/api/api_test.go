package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/vishalpatil20/aqueduct/internal/store"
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
