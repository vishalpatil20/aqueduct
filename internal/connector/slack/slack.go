package slack

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/vishalpatil20/aqueduct/internal/connector"
)

const Name = "slack"

func init() {
	connector.Register(Name, New)
}

// Config is stored in sources.config for Slack sources.
type Config struct {
	ChannelID string `json:"channel_id"`
	BaseURL   string `json:"base_url,omitempty"`
}

// Connector implements connector.Connector for Slack channels.
type Connector struct {
	spec   connector.SourceSpec
	cfg    Config
	client *client
}

// New constructs a Slack connector reading its bot token from spec.CredentialsRef.
func New(spec connector.SourceSpec, httpClient *http.Client) (connector.Connector, error) {
	var cfg Config
	if len(spec.Config) > 0 {
		if err := json.Unmarshal(spec.Config, &cfg); err != nil {
			return nil, &connector.Error{Kind: connector.ErrKindBadConfig, Message: "invalid slack config", Cause: err}
		}
	}
	if strings.TrimSpace(cfg.ChannelID) == "" {
		return nil, &connector.Error{Kind: connector.ErrKindBadConfig, Message: "slack config requires channel_id"}
	}
	token := ""
	if ref := strings.TrimSpace(spec.CredentialsRef); ref != "" {
		token = os.Getenv(ref)
	}
	return &Connector{
		spec:   spec,
		cfg:    cfg,
		client: newClient(cfg.BaseURL, token, httpClient),
	}, nil
}

func (s *Connector) Name() string       { return Name }
func (s *Connector) Entities() []string { return []string{"messages"} }

type historyResponse struct {
	OK               bool           `json:"ok"`
	Error            string         `json:"error,omitempty"`
	Messages         []slackMessage `json:"messages"`
	HasMore          bool           `json:"has_more"`
	ResponseMetadata struct {
		NextCursor string `json:"next_cursor"`
	} `json:"response_metadata"`
}

// List fetches one page of channel messages from Slack.
func (s *Connector) List(ctx context.Context, req connector.ListRequest) (connector.ListResponse, error) {
	if req.Entity != "messages" {
		return connector.ListResponse{}, &connector.Error{Kind: connector.ErrKindBadConfig, Message: fmt.Sprintf("unsupported slack entity %q", req.Entity)}
	}
	pageSize := req.PageSize
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 100
	}
	cp := decodeCheckpoint(req.Checkpoint)

	body, rl, err := s.client.history(ctx, s.cfg.ChannelID, cp.OldestTS, req.Cursor, pageSize)
	out := connector.ListResponse{RateLimit: rl}
	if err != nil {
		return out, err
	}

	var parsed historyResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return out, &connector.Error{Kind: connector.ErrKindTransient, Message: "decode slack history", Cause: err}
	}
	if !parsed.OK {
		kind := connector.ErrKindTransient
		if parsed.Error == "invalid_auth" || parsed.Error == "not_authed" {
			kind = connector.ErrKindAuth
		}
		return out, &connector.Error{Kind: kind, Message: "slack api error: " + parsed.Error}
	}

	maxTS := cp.OldestTS
	for _, msg := range parsed.Messages {
		rec, err := mapMessage(s.cfg.ChannelID, msg)
		if err != nil {
			return out, fmt.Errorf("map slack message %s: %w", msg.TS, err)
		}
		out.Records = append(out.Records, rec)
		if msg.TS > maxTS {
			maxTS = msg.TS
		}
	}

	if parsed.HasMore && parsed.ResponseMetadata.NextCursor != "" {
		out.HasMore = true
		out.NextCursor = parsed.ResponseMetadata.NextCursor
	}
	if maxTS != "" {
		out.NextCheckpoint = encodeCheckpoint(maxTS)
	}
	return out, nil
}
