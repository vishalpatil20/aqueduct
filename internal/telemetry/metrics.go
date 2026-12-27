package telemetry

import (
	"fmt"

	"go.opentelemetry.io/otel/metric"
)

// Instruments holds every OpenTelemetry metric instrument used across Aqueduct.
type Instruments struct {
	HTTPRequestsTotal   metric.Int64Counter
	HTTPRequestDuration metric.Float64Histogram
	SyncRunsTotal       metric.Int64Counter
	SyncRunDuration     metric.Float64Histogram
	RecordsUpserted     metric.Int64Counter
	WebhooksTotal       metric.Int64Counter
	WebhookDuration     metric.Float64Histogram
	QueueDepth          metric.Int64ObservableGauge
	RateLimitRemaining  metric.Int64Gauge
}

// NewInstruments creates and registers all Aqueduct metric instruments on the
// provided meter.
func NewInstruments(meter metric.Meter) (*Instruments, error) {
	httpReqs, err := meter.Int64Counter(
		"aqueduct.http.requests",
		metric.WithUnit("{request}"),
		metric.WithDescription("Total HTTP requests handled by route, method, and status class."),
	)
	if err != nil {
		return nil, fmt.Errorf("instrument aqueduct.http.requests: %w", err)
	}

	httpDur, err := meter.Float64Histogram(
		"aqueduct.http.request.duration",
		metric.WithUnit("s"),
		metric.WithDescription("HTTP request latency in seconds."),
		metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10),
	)
	if err != nil {
		return nil, fmt.Errorf("instrument aqueduct.http.request.duration: %w", err)
	}

	syncRuns, err := meter.Int64Counter(
		"aqueduct.sync.runs",
		metric.WithUnit("{run}"),
		metric.WithDescription("Total connector sync runs by connector and outcome."),
	)
	if err != nil {
		return nil, fmt.Errorf("instrument aqueduct.sync.runs: %w", err)
	}

	syncDur, err := meter.Float64Histogram(
		"aqueduct.sync.run.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Connector sync run duration in seconds."),
		metric.WithExplicitBucketBoundaries(0.1, 0.5, 1, 2.5, 5, 10, 30, 60, 120, 300),
	)
	if err != nil {
		return nil, fmt.Errorf("instrument aqueduct.sync.run.duration: %w", err)
	}

	recordsUpserted, err := meter.Int64Counter(
		"aqueduct.records.upserted",
		metric.WithUnit("{record}"),
		metric.WithDescription("Total canonical records upserted by connector, entity, and origin."),
	)
	if err != nil {
		return nil, fmt.Errorf("instrument aqueduct.records.upserted: %w", err)
	}

	webhooks, err := meter.Int64Counter(
		"aqueduct.webhooks.received",
		metric.WithUnit("{event}"),
		metric.WithDescription("Total inbound webhooks received by connector and outcome."),
	)
	if err != nil {
		return nil, fmt.Errorf("instrument aqueduct.webhooks.received: %w", err)
	}

	webhookDur, err := meter.Float64Histogram(
		"aqueduct.webhook.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Inbound webhook processing duration in seconds."),
		metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5),
	)
	if err != nil {
		return nil, fmt.Errorf("instrument aqueduct.webhook.duration: %w", err)
	}

	queueDepth, err := meter.Int64ObservableGauge(
		"aqueduct.queue.depth",
		metric.WithUnit("{job}"),
		metric.WithDescription("Current number of available or running sync jobs in the Postgres queue."),
	)
	if err != nil {
		return nil, fmt.Errorf("instrument aqueduct.queue.depth: %w", err)
	}

	rateLimitRem, err := meter.Int64Gauge(
		"aqueduct.connector.ratelimit.remaining",
		metric.WithUnit("{request}"),
		metric.WithDescription("Last observed upstream rate limit remaining budget per connector and source."),
	)
	if err != nil {
		return nil, fmt.Errorf("instrument aqueduct.connector.ratelimit.remaining: %w", err)
	}

	return &Instruments{
		HTTPRequestsTotal:   httpReqs,
		HTTPRequestDuration: httpDur,
		SyncRunsTotal:       syncRuns,
		SyncRunDuration:     syncDur,
		RecordsUpserted:     recordsUpserted,
		WebhooksTotal:       webhooks,
		WebhookDuration:     webhookDur,
		QueueDepth:          queueDepth,
		RateLimitRemaining:  rateLimitRem,
	}, nil
}
