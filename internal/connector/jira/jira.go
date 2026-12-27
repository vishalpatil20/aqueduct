package jira

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/vishalpatil20/aqueduct/internal/connector"
)

const Name = "jira"

func init() {
	connector.Register(Name, New)
}

// Config is stored in sources.config for Jira sources.
type Config struct {
	BaseURL    string `json:"base_url"`
	ProjectKey string `json:"project_key"`
	Email      string `json:"email,omitempty"`
}

// Connector implements connector.Connector for Jira Cloud projects.
type Connector struct {
	spec   connector.SourceSpec
	cfg    Config
	client *client
}

// New constructs a Jira connector reading its API token from spec.CredentialsRef.
func New(spec connector.SourceSpec, httpClient *http.Client) (connector.Connector, error) {
	var cfg Config
	if len(spec.Config) > 0 {
		if err := json.Unmarshal(spec.Config, &cfg); err != nil {
			return nil, &connector.Error{Kind: connector.ErrKindBadConfig, Message: "invalid jira config", Cause: err}
		}
	}
	if strings.TrimSpace(cfg.BaseURL) == "" || strings.TrimSpace(cfg.ProjectKey) == "" {
		return nil, &connector.Error{Kind: connector.ErrKindBadConfig, Message: "jira config requires base_url and project_key"}
	}
	token := ""
	if ref := strings.TrimSpace(spec.CredentialsRef); ref != "" {
		token = os.Getenv(ref)
	}
	return &Connector{
		spec:   spec,
		cfg:    cfg,
		client: newClient(cfg.BaseURL, cfg.Email, token, httpClient),
	}, nil
}

func (j *Connector) Name() string       { return Name }
func (j *Connector) Entities() []string { return []string{"issues"} }

type searchResponse struct {
	StartAt    int         `json:"startAt"`
	MaxResults int         `json:"maxResults"`
	Total      int         `json:"total"`
	Issues     []jiraIssue `json:"issues"`
}

// List fetches one page of Jira issues ordered by updated ascending.
func (j *Connector) List(ctx context.Context, req connector.ListRequest) (connector.ListResponse, error) {
	if req.Entity != "issues" {
		return connector.ListResponse{}, &connector.Error{Kind: connector.ErrKindBadConfig, Message: fmt.Sprintf("unsupported jira entity %q", req.Entity)}
	}
	startAt := 0
	if req.Cursor != "" {
		v, err := strconv.Atoi(req.Cursor)
		if err != nil || v < 0 {
			return connector.ListResponse{}, &connector.Error{Kind: connector.ErrKindBadConfig, Message: "invalid jira cursor"}
		}
		startAt = v
	}
	pageSize := req.PageSize
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 50
	}
	cp := decodeCheckpoint(req.Checkpoint)

	body, rl, err := j.client.searchIssues(ctx, j.cfg.ProjectKey, cp.Updated, startAt, pageSize)
	out := connector.ListResponse{RateLimit: rl}
	if err != nil {
		return out, err
	}

	var parsed searchResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return out, &connector.Error{Kind: connector.ErrKindTransient, Message: "decode jira search response", Cause: err}
	}

	maxUpdated := parseJiraTime(cp.Updated)
	for _, item := range parsed.Issues {
		rec, updated, err := mapIssue(item)
		if err != nil {
			return out, fmt.Errorf("map jira issue %s: %w", item.Key, err)
		}
		out.Records = append(out.Records, rec)
		if updated.After(maxUpdated) {
			maxUpdated = updated
		}
	}

	nextStart := parsed.StartAt + len(parsed.Issues)
	if len(parsed.Issues) > 0 && nextStart < parsed.Total {
		out.HasMore = true
		out.NextCursor = strconv.Itoa(nextStart)
	}
	if !maxUpdated.IsZero() {
		out.NextCheckpoint = encodeCheckpoint(maxUpdated.Format(time.RFC3339))
	}
	return out, nil
}
