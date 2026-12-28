package telemetry

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

func TestSetupInstrumentsAndPrometheusScrape(t *testing.T) {
	ctx := context.Background()
	p, err := Setup(ctx, "aqueduct-test", "debug", "json")
	require.NoError(t, err)
	require.NotNil(t, p.Logger)
	require.NotNil(t, p.Instruments)
	require.NotNil(t, p.Handler)

	// Record one sample on every synchronous instrument.
	p.Instruments.HTTPRequestsTotal.Add(ctx, 1, metric.WithAttributes(
		attribute.String("method", "GET"),
		attribute.String("route", "/v1/records"),
		attribute.String("status_class", "2xx"),
	))
	p.Instruments.HTTPRequestDuration.Record(ctx, 0.012, metric.WithAttributes(
		attribute.String("method", "GET"),
		attribute.String("route", "/v1/records"),
		attribute.String("status_class", "2xx"),
	))
	p.Instruments.SyncRunsTotal.Add(ctx, 1, metric.WithAttributes(
		attribute.String("connector", "github"),
		attribute.String("outcome", "succeeded"),
	))
	p.Instruments.SyncRunDuration.Record(ctx, 1.5, metric.WithAttributes(
		attribute.String("connector", "github"),
		attribute.String("outcome", "succeeded"),
	))
	p.Instruments.RecordsUpserted.Add(ctx, 4, metric.WithAttributes(
		attribute.String("connector", "github"),
		attribute.String("entity", "issues"),
		attribute.String("origin", "sync"),
	))
	p.Instruments.WebhooksTotal.Add(ctx, 1, metric.WithAttributes(
		attribute.String("connector", "github"),
		attribute.String("outcome", "accepted"),
	))
	p.Instruments.WebhookDuration.Record(ctx, 0.004, metric.WithAttributes(
		attribute.String("connector", "github"),
		attribute.String("outcome", "accepted"),
	))
	p.Instruments.RateLimitRemaining.Record(ctx, 4999, metric.WithAttributes(
		attribute.String("connector", "github"),
		attribute.String("source_id", "src-1"),
	))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	p.Handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	body := rec.Body.String()
	assert.Contains(t, body, "aqueduct_http_requests_total")
	assert.Contains(t, body, "aqueduct_http_request_duration_seconds_bucket")
	assert.Contains(t, body, "aqueduct_sync_runs_total")
	assert.Contains(t, body, "aqueduct_sync_run_duration_seconds_bucket")
	assert.Contains(t, body, "aqueduct_records_upserted_total")
	assert.Contains(t, body, "aqueduct_webhooks_received_total")
	assert.Contains(t, body, "aqueduct_webhook_duration_seconds_bucket")
	assert.Contains(t, body, "aqueduct_connector_ratelimit_remaining")

	require.NoError(t, p.Shutdown(ctx))
}

func TestNewLoggerLevelsAndFormats(t *testing.T) {
	for _, lvl := range []string{"debug", "info", "warn", "error", "unknown"} {
		for _, fmtName := range []string{"json", "text"} {
			l := NewLogger(lvl, fmtName)
			assert.NotNil(t, l)
		}
	}
}
