package framework

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/vishalpatil20/aqueduct/internal/connector"
)

func TestBackoffDurationBoundsAndSleep(t *testing.T) {
	b := Backoff{Base: 10 * time.Millisecond, Max: 50 * time.Millisecond, MaxRetries: 3}
	for attempt := -1; attempt <= 5; attempt++ {
		d := b.Duration(attempt)
		assert.GreaterOrEqual(t, d, time.Duration(0))
		assert.LessOrEqual(t, d, b.Max)
	}

	// Sleep returns nil immediately for non-positive duration.
	require.NoError(t, Sleep(context.Background(), 0))

	// Sleep honors context cancellation promptly.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	assert.ErrorIs(t, Sleep(ctx, time.Second), context.Canceled)
}

func TestRateLimiterUpdateWaitAndRemaining(t *testing.T) {
	rl := NewRateLimiter()
	_, ok := rl.Remaining("src-1")
	assert.False(t, ok)

	// Remaining > 0 does not block.
	rl.Update("src-1", &connector.RateLimit{Limit: 100, Remaining: 5, ResetAt: time.Now().Add(time.Minute)})
	rem, ok := rl.Remaining("src-1")
	assert.True(t, ok)
	assert.Equal(t, 5, rem)
	require.NoError(t, rl.Wait(context.Background(), "src-1"))

	// Remaining == 0 with short reset sleeps briefly and succeeds.
	rl.Update("src-1", &connector.RateLimit{Limit: 100, Remaining: 0, ResetAt: time.Now().Add(15 * time.Millisecond)})
	start := time.Now()
	require.NoError(t, rl.Wait(context.Background(), "src-1"))
	assert.GreaterOrEqual(t, time.Since(start), 10*time.Millisecond)

	// Remaining == 0 with far reset respects context cancellation.
	rl.Update("src-1", &connector.RateLimit{Limit: 100, Remaining: 0, ResetAt: time.Now().Add(time.Hour)})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
	defer cancel()
	assert.ErrorIs(t, rl.Wait(ctx, "src-1"), context.DeadlineExceeded)
}

func TestHMACVerificationAndHeaderLookup(t *testing.T) {
	body := []byte(`{"event":"test"}`)
	secret := "whsec_123"
	hexSig := ComputeHMACSHA256Hex(secret, body)

	assert.True(t, VerifyHMACSHA256(secret, body, "sha256="+hexSig, "sha256="))
	assert.True(t, VerifyHMACSHA256(secret, body, hexSig, ""))
	assert.False(t, VerifyHMACSHA256(secret, body, hexSig, "sha256="))
	assert.False(t, VerifyHMACSHA256("wrong", body, "sha256="+hexSig, "sha256="))
	assert.False(t, VerifyHMACSHA256("", body, "sha256="+hexSig, "sha256="))
	assert.False(t, VerifyHMACSHA256(secret, body, "sha256=not-hex!", "sha256="))

	headers := map[string]string{"X-Hub-Signature-256": "sha256=abc"}
	assert.Equal(t, "sha256=abc", HeaderLookup(headers, "x-hub-signature-256"))
	assert.Equal(t, "", HeaderLookup(headers, "X-Missing"))
}

type scriptedConnector struct {
	calls int
	steps []func(req connector.ListRequest) (connector.ListResponse, error)
}

func (s *scriptedConnector) Name() string       { return "scripted" }
func (s *scriptedConnector) Entities() []string { return []string{"issues"} }
func (s *scriptedConnector) VerifyWebhook(context.Context, connector.WebhookRequest) ([]connector.CanonicalRecord, error) {
	return nil, nil
}
func (s *scriptedConnector) List(_ context.Context, req connector.ListRequest) (connector.ListResponse, error) {
	idx := s.calls
	s.calls++
	return s.steps[idx](req)
}

type testSink struct {
	upserted   int64
	checkpoint json.RawMessage
	lastRL     *connector.RateLimit
}

func (s *testSink) Upsert(_ context.Context, records []connector.CanonicalRecord) (int64, error) {
	s.upserted += int64(len(records))
	return int64(len(records)), nil
}
func (s *testSink) SaveCheckpoint(_ context.Context, cp json.RawMessage) error {
	s.checkpoint = append(json.RawMessage(nil), cp...)
	return nil
}
func (s *testSink) OnRateLimit(_, _ string, rl *connector.RateLimit) {
	s.lastRL = rl
}

func TestRunnerRetryPaginationAndNotModified(t *testing.T) {
	runner := NewRunner(NewRateLimiter())
	runner.Backoff = Backoff{Base: 1 * time.Millisecond, Max: 5 * time.Millisecond, MaxRetries: 3}

	// 1. Transient error retried -> page 1 -> page 2 -> checkpoint saved.
	conn := &scriptedConnector{
		steps: []func(connector.ListRequest) (connector.ListResponse, error){
			func(connector.ListRequest) (connector.ListResponse, error) {
				return connector.ListResponse{}, &connector.Error{Kind: connector.ErrKindTransient, Message: "502"}
			},
			func(req connector.ListRequest) (connector.ListResponse, error) {
				return connector.ListResponse{
					Records:        []connector.CanonicalRecord{{Entity: "issues", ExternalID: "1", Payload: json.RawMessage(`{}`)}},
					NextCursor:     "p2",
					NextCheckpoint: json.RawMessage(`{"since":"t1"}`),
					HasMore:        true,
					ETag:           `"e1"`,
					RateLimit:      &connector.RateLimit{Limit: 100, Remaining: 99, ResetAt: time.Now().Add(time.Minute)},
				}, nil
			},
			func(req connector.ListRequest) (connector.ListResponse, error) {
				assert.Equal(t, "p2", req.Cursor)
				return connector.ListResponse{
					Records:        []connector.CanonicalRecord{{Entity: "issues", ExternalID: "2", Payload: json.RawMessage(`{}`)}},
					NextCheckpoint: json.RawMessage(`{"since":"t2"}`),
					HasMore:        false,
				}, nil
			},
		},
	}
	sink := &testSink{}
	res, err := runner.Run(context.Background(), RunParams{
		SourceID: "s1", Connector: conn, PageSize: 10, RequestTimeout: time.Second, Sink: sink,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(2), res.RecordsUpserted)
	assert.Equal(t, 2, res.PagesFetched)
	assert.JSONEq(t, `{"issues":{"since":"t2"}}`, string(sink.checkpoint))
	require.NotNil(t, sink.lastRL)
	assert.Equal(t, 99, sink.lastRL.Remaining)

	// 2. 304 NotModified exits cleanly with zero pages.
	conn304 := &scriptedConnector{
		steps: []func(connector.ListRequest) (connector.ListResponse, error){
			func(connector.ListRequest) (connector.ListResponse, error) {
				return connector.ListResponse{NotModified: true}, nil
			},
		},
	}
	res304, err := runner.Run(context.Background(), RunParams{
		SourceID: "s2", Connector: conn304, Sink: &testSink{},
	})
	require.NoError(t, err)
	assert.Equal(t, 0, res304.PagesFetched)

	// 3. Non-retryable auth error stops immediately without retrying.
	connAuth := &scriptedConnector{
		steps: []func(connector.ListRequest) (connector.ListResponse, error){
			func(connector.ListRequest) (connector.ListResponse, error) {
				return connector.ListResponse{}, &connector.Error{Kind: connector.ErrKindAuth, Message: "401"}
			},
		},
	}
	_, err = runner.Run(context.Background(), RunParams{
		SourceID: "s3", Connector: connAuth, Sink: &testSink{},
	})
	require.Error(t, err)
	assert.Equal(t, 1, connAuth.calls)
}
