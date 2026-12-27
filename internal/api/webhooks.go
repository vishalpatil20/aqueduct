package api

import (
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/vishalpatil20/aqueduct/internal/connector"
	"github.com/vishalpatil20/aqueduct/internal/store"
)

const maxWebhookBytes = 5 << 20

func (s *Server) handleWebhook(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	connName := chi.URLParam(r, "connector")
	sourceID := chi.URLParam(r, "sourceID")

	recordMetric := func(outcome string) {
		if s.instruments == nil {
			return
		}
		attrs := metric.WithAttributes(
			attribute.String("connector", connName),
			attribute.String("outcome", outcome),
		)
		s.instruments.WebhooksTotal.Add(r.Context(), 1, attrs)
		s.instruments.WebhookDuration.Record(r.Context(), time.Since(start).Seconds(), attrs)
	}

	src, err := s.store.GetSourceByID(r.Context(), sourceID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrInvalidInput) {
			recordMetric("not_found")
			errNotFound(w, r, "source not found")
			return
		}
		recordMetric("error")
		errInternal(w, r, "failed to load source")
		return
	}
	if src.Connector != connName {
		recordMetric("mismatch")
		errBadRequest(w, r, "connector does not match source")
		return
	}

	secret := ""
	if ref := strings.TrimSpace(src.WebhookSecretRef); ref != "" {
		secret = os.Getenv(ref)
	}
	if secret == "" {
		recordMetric("unconfigured")
		errForbidden(w, r, "webhook secret is not configured for this source")
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxWebhookBytes))
	if err != nil {
		recordMetric("error")
		errBadRequest(w, r, "failed to read request body")
		return
	}

	conn, err := connector.New(src.Connector, connector.SourceSpec{
		ID:               src.ID,
		WorkspaceID:      src.WorkspaceID,
		Name:             src.Name,
		Connector:        src.Connector,
		CredentialsRef:   src.CredentialsRef,
		WebhookSecretRef: src.WebhookSecretRef,
		Config:           src.Config,
	}, nil)
	if err != nil {
		recordMetric("error")
		errBadRequest(w, r, err.Error())
		return
	}

	headers := make(map[string]string, len(r.Header))
	for k, vals := range r.Header {
		if len(vals) > 0 {
			headers[k] = vals[0]
		}
	}

	records, err := conn.VerifyWebhook(r.Context(), connector.WebhookRequest{
		Headers: headers,
		Body:    body,
		Secret:  secret,
	})
	if err != nil {
		recordMetric("rejected")
		errUnauthorized(w, r, err.Error())
		return
	}

	inputs := make([]store.UpsertRecordInput, 0, len(records))
	for _, rec := range records {
		inputs = append(inputs, store.UpsertRecordInput{
			WorkspaceID: src.WorkspaceID,
			SourceID:    src.ID,
			Connector:   src.Connector,
			Entity:      rec.Entity,
			ExternalID:  rec.ExternalID,
			Origin:      "webhook",
			Payload:     rec.Payload,
			OccurredAt:  rec.OccurredAt,
		})
	}
	upserted, err := s.store.UpsertRecordsBatch(r.Context(), inputs)
	if err != nil {
		recordMetric("error")
		errInternal(w, r, "failed to persist webhook records")
		return
	}

	if s.instruments != nil {
		for _, rec := range records {
			s.instruments.RecordsUpserted.Add(r.Context(), 1, metric.WithAttributes(
				attribute.String("connector", src.Connector),
				attribute.String("entity", rec.Entity),
				attribute.String("origin", "webhook"),
			))
		}
	}
	recordMetric("accepted")
	writeJSON(w, http.StatusAccepted, map[string]any{
		"accepted": true,
		"upserted": upserted,
	})
}
