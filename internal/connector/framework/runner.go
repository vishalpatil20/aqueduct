package framework

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/vishalpatil20/aqueduct/internal/connector"
)

// Sink persists batches of normalized records and checkpoints during a sync loop.
type Sink interface {
	Upsert(ctx context.Context, records []connector.CanonicalRecord) (int64, error)
	SaveCheckpoint(ctx context.Context, checkpoint json.RawMessage) error
	OnRateLimit(connectorName, sourceID string, rl *connector.RateLimit)
}

// RunParams configures a single Runner execution.
type RunParams struct {
	SourceID          string
	Connector         connector.Connector
	Entities          []string
	InitialCheckpoint json.RawMessage
	PageSize          int
	RequestTimeout    time.Duration
	Sink              Sink
}

// RunResult summarizes a completed or partial sync run.
type RunResult struct {
	RecordsUpserted int64
	PagesFetched    int
	FinalCheckpoint json.RawMessage
}

// Runner drives the checkpoint -> page -> upsert loop inherited by every connector.
type Runner struct {
	Backoff     Backoff
	RateLimiter *RateLimiter
}

// NewRunner returns a Runner with default retry and rate-limiting settings.
func NewRunner(rl *RateLimiter) *Runner {
	if rl == nil {
		rl = NewRateLimiter()
	}
	return &Runner{
		Backoff:     DefaultBackoff(),
		RateLimiter: rl,
	}
}

// Run executes an incremental sync across all requested entities, persisting
// checkpoints after every page so a killed process resumes cleanly.
func (r *Runner) Run(ctx context.Context, p RunParams) (RunResult, error) {
	if p.Connector == nil {
		return RunResult{}, &connector.Error{Kind: connector.ErrKindBadConfig, Message: "nil connector"}
	}
	if p.Sink == nil {
		return RunResult{}, &connector.Error{Kind: connector.ErrKindBadConfig, Message: "nil sink"}
	}
	entities := p.Entities
	if len(entities) == 0 {
		entities = p.Connector.Entities()
	}
	pageSize := p.PageSize
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 100
	}
	reqTimeout := p.RequestTimeout
	if reqTimeout <= 0 {
		reqTimeout = 30 * time.Second
	}

	state := map[string]json.RawMessage{}
	if len(p.InitialCheckpoint) > 0 && string(p.InitialCheckpoint) != "null" {
		_ = json.Unmarshal(p.InitialCheckpoint, &state)
	}

	res := RunResult{
		FinalCheckpoint: cloneRaw(p.InitialCheckpoint),
	}

	for _, entity := range entities {
		cursor := ""
		etag := ""
		entityCheckpoint := state[entity]

		for {
			if err := ctx.Err(); err != nil {
				return res, err
			}
			if err := r.RateLimiter.Wait(ctx, p.SourceID); err != nil {
				return res, err
			}

			resp, err := r.listWithRetry(ctx, p.SourceID, p.Connector, connector.ListRequest{
				Entity:     entity,
				Checkpoint: entityCheckpoint,
				Cursor:     cursor,
				PageSize:   pageSize,
				ETag:       etag,
			}, reqTimeout)
			if resp.RateLimit != nil {
				r.RateLimiter.Update(p.SourceID, resp.RateLimit)
				p.Sink.OnRateLimit(p.Connector.Name(), p.SourceID, resp.RateLimit)
			}
			if err != nil {
				return res, err
			}

			if resp.NotModified {
				break
			}

			res.PagesFetched++
			if len(resp.Records) > 0 {
				n, err := p.Sink.Upsert(ctx, resp.Records)
				if err != nil {
					return res, fmt.Errorf("upsert %s page: %w", entity, err)
				}
				res.RecordsUpserted += n
			}

			if len(resp.NextCheckpoint) > 0 {
				entityCheckpoint = resp.NextCheckpoint
				state[entity] = resp.NextCheckpoint
				merged, err := json.Marshal(state)
				if err != nil {
					return res, fmt.Errorf("marshal checkpoint: %w", err)
				}
				if err := p.Sink.SaveCheckpoint(ctx, merged); err != nil {
					return res, fmt.Errorf("save checkpoint: %w", err)
				}
				res.FinalCheckpoint = merged
			}

			if resp.ETag != "" {
				etag = resp.ETag
			}
			if !resp.HasMore || resp.NextCursor == "" {
				break
			}
			cursor = resp.NextCursor
		}
	}

	return res, nil
}

func (r *Runner) listWithRetry(ctx context.Context, sourceID string, c connector.Connector, req connector.ListRequest, timeout time.Duration) (connector.ListResponse, error) {
	maxRetries := r.Backoff.MaxRetries
	var lastErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		reqCtx, cancel := context.WithTimeout(ctx, timeout)
		resp, err := c.List(reqCtx, req)
		cancel()
		if err == nil {
			return resp, nil
		}
		lastErr = err
		if !connector.IsRetryable(err) || ctx.Err() != nil {
			return resp, err
		}
		if attempt == maxRetries {
			break
		}
		wait := r.Backoff.Duration(attempt)
		var ce *connector.Error
		if errors.As(err, &ce) && ce.RetryAfter > wait {
			wait = ce.RetryAfter
		}
		if err := Sleep(ctx, wait); err != nil {
			return resp, err
		}
	}
	return connector.ListResponse{}, lastErr
}

func cloneRaw(in json.RawMessage) json.RawMessage {
	if len(in) == 0 {
		return json.RawMessage(`{}`)
	}
	out := make(json.RawMessage, len(in))
	copy(out, in)
	return out
}
