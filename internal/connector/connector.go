package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrorKind classifies connector failures so the sync framework and River
// know whether to retry, throttle, or halt.
type ErrorKind string

const (
	ErrKindTransient  ErrorKind = "transient"
	ErrKindRateLimit  ErrorKind = "rate_limit"
	ErrKindAuth       ErrorKind = "auth"
	ErrKindBadConfig  ErrorKind = "bad_config"
	ErrKindNotFound   ErrorKind = "not_found"
	ErrKindBadWebhook ErrorKind = "bad_webhook"
)

// Error carries a classified failure from a connector implementation.
type Error struct {
	Kind       ErrorKind
	Message    string
	RetryAfter time.Duration
	Cause      error
}

func (e *Error) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Kind, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Kind, e.Message)
}

func (e *Error) Unwrap() error { return e.Cause }

// Retryable reports whether the error should be retried automatically.
func (e *Error) Retryable() bool {
	return e.Kind == ErrKindTransient || e.Kind == ErrKindRateLimit
}

// KindOf extracts the ErrorKind from an error, defaulting to ErrKindTransient.
func KindOf(err error) ErrorKind {
	var ce *Error
	if errors.As(err, &ce) {
		return ce.Kind
	}
	return ErrKindTransient
}

// IsRetryable reports whether err is worth retrying.
func IsRetryable(err error) bool {
	var ce *Error
	if errors.As(err, &ce) {
		return ce.Retryable()
	}
	return true
}

// SourceSpec describes the connector instance passed to constructors.
type SourceSpec struct {
	ID               string
	WorkspaceID      string
	Name             string
	Connector        string
	CredentialsRef   string
	WebhookSecretRef string
	Config           json.RawMessage
}

// RateLimit captures upstream API quota information parsed from response headers.
type RateLimit struct {
	Limit     int
	Remaining int
	ResetAt   time.Time
}

// ListRequest is sent to Connector.List to fetch one page of records.
type ListRequest struct {
	Entity     string
	Checkpoint json.RawMessage
	Cursor     string
	PageSize   int
	ETag       string
}

// CanonicalRecord is the normalized representation produced by every connector.
type CanonicalRecord struct {
	Entity     string
	ExternalID string
	OccurredAt *time.Time
	Payload    json.RawMessage
}

// ListResponse contains a page of normalized records plus pagination and
// checkpoint state.
type ListResponse struct {
	Records        []CanonicalRecord
	NextCursor     string
	NextCheckpoint json.RawMessage
	HasMore        bool
	NotModified    bool
	ETag           string
	RateLimit      *RateLimit
}

// WebhookRequest represents a verified inbound webhook delivery.
type WebhookRequest struct {
	EventType string
	Headers   map[string]string
	Body      []byte
	Secret    string
}

// Connector is the interface every SaaS connector implements.
type Connector interface {
	// Name returns the unique connector identifier (e.g., "github", "jira", "slack").
	Name() string
	// Entities lists the canonical entity types this connector supports.
	Entities() []string
	// List fetches one page of canonical records starting from Checkpoint/Cursor.
	List(ctx context.Context, req ListRequest) (ListResponse, error)
	// VerifyWebhook validates the signature and converts an inbound payload to records.
	VerifyWebhook(ctx context.Context, req WebhookRequest) ([]CanonicalRecord, error)
}
