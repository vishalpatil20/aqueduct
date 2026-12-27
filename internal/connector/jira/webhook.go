package jira

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/vishalpatil20/aqueduct/internal/connector"
	"github.com/vishalpatil20/aqueduct/internal/connector/framework"
)

type jiraWebhookPayload struct {
	WebhookEvent string     `json:"webhookEvent"`
	Issue        *jiraIssue `json:"issue,omitempty"`
}

// VerifyWebhook verifies X-Hub-Signature (sha256=...) and maps Jira issue events.
func (j *Connector) VerifyWebhook(_ context.Context, req connector.WebhookRequest) ([]connector.CanonicalRecord, error) {
	sig := framework.HeaderLookup(req.Headers, "X-Hub-Signature")
	if !framework.VerifyHMACSHA256(req.Secret, req.Body, sig, "sha256=") {
		return nil, &connector.Error{
			Kind:    connector.ErrKindBadWebhook,
			Message: "invalid Jira X-Hub-Signature",
		}
	}
	var env jiraWebhookPayload
	if err := json.Unmarshal(req.Body, &env); err != nil {
		return nil, &connector.Error{
			Kind:    connector.ErrKindBadWebhook,
			Message: "decode jira webhook payload",
			Cause:   err,
		}
	}
	if env.Issue == nil {
		return nil, nil
	}
	rec, _, err := mapIssue(*env.Issue)
	if err != nil {
		return nil, fmt.Errorf("map jira webhook issue: %w", err)
	}
	return []connector.CanonicalRecord{rec}, nil
}
