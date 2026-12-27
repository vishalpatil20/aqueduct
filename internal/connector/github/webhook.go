package github

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/vishalpatil20/aqueduct/internal/connector"
	"github.com/vishalpatil20/aqueduct/internal/connector/framework"
)

type ghRepoRef struct {
	FullName string `json:"full_name"`
}

type ghWebhookEnvelope struct {
	Action      string         `json:"action"`
	Repository  ghRepoRef      `json:"repository"`
	Issue       *ghIssue       `json:"issue,omitempty"`
	PullRequest *ghPullRequest `json:"pull_request,omitempty"`
}

// VerifyWebhook verifies X-Hub-Signature-256 and maps supported GitHub events
// into canonical records.
func (g *Connector) VerifyWebhook(_ context.Context, req connector.WebhookRequest) ([]connector.CanonicalRecord, error) {
	sig := framework.HeaderLookup(req.Headers, "X-Hub-Signature-256")
	if !framework.VerifyHMACSHA256(req.Secret, req.Body, sig, "sha256=") {
		return nil, &connector.Error{
			Kind:    connector.ErrKindBadWebhook,
			Message: "invalid X-Hub-Signature-256 signature",
		}
	}

	var env ghWebhookEnvelope
	if err := json.Unmarshal(req.Body, &env); err != nil {
		return nil, &connector.Error{
			Kind:    connector.ErrKindBadWebhook,
			Message: "decode github webhook payload",
			Cause:   err,
		}
	}

	event := req.EventType
	if event == "" {
		event = framework.HeaderLookup(req.Headers, "X-GitHub-Event")
	}
	repoFull := env.Repository.FullName
	if repoFull == "" {
		repoFull = g.repoFull()
	}

	switch event {
	case "issues":
		if env.Issue == nil {
			return nil, nil
		}
		rec, _, err := mapIssue(*env.Issue, repoFull)
		if err != nil {
			return nil, fmt.Errorf("map webhook issue: %w", err)
		}
		return []connector.CanonicalRecord{rec}, nil
	case "pull_request":
		if env.PullRequest == nil {
			return nil, nil
		}
		rec, _, err := mapPullRequest(*env.PullRequest, repoFull)
		if err != nil {
			return nil, fmt.Errorf("map webhook pull request: %w", err)
		}
		return []connector.CanonicalRecord{rec}, nil
	default:
		// Acknowledge unsupported GitHub events (e.g., ping) with zero records.
		return nil, nil
	}
}
