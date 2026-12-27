package slack

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/vishalpatil20/aqueduct/internal/connector"
	"github.com/vishalpatil20/aqueduct/internal/connector/framework"
)

type slackEventEnvelope struct {
	Type  string        `json:"type"`
	Event *slackMessage `json:"event,omitempty"`
}

// VerifyWebhook verifies Slack's v0 HMAC-SHA256 signing scheme over
// "v0:<X-Slack-Request-Timestamp>:<body>".
func (s *Connector) VerifyWebhook(_ context.Context, req connector.WebhookRequest) ([]connector.CanonicalRecord, error) {
	ts := framework.HeaderLookup(req.Headers, "X-Slack-Request-Timestamp")
	sig := framework.HeaderLookup(req.Headers, "X-Slack-Signature")
	if ts == "" || sig == "" {
		return nil, &connector.Error{
			Kind:    connector.ErrKindBadWebhook,
			Message: "missing Slack signature headers",
		}
	}
	baseString := append([]byte("v0:"+ts+":"), req.Body...)
	if !framework.VerifyHMACSHA256(req.Secret, baseString, sig, "v0=") {
		return nil, &connector.Error{
			Kind:    connector.ErrKindBadWebhook,
			Message: "invalid Slack X-Slack-Signature",
		}
	}

	var env slackEventEnvelope
	if err := json.Unmarshal(req.Body, &env); err != nil {
		return nil, &connector.Error{
			Kind:    connector.ErrKindBadWebhook,
			Message: "decode slack event payload",
			Cause:   err,
		}
	}
	if env.Type == "url_verification" || env.Event == nil || env.Event.Type != "message" {
		return nil, nil
	}
	rec, err := mapMessage(s.cfg.ChannelID, *env.Event)
	if err != nil {
		return nil, fmt.Errorf("map slack webhook message: %w", err)
	}
	return []connector.CanonicalRecord{rec}, nil
}
