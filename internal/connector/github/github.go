package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/vishalpatil20/aqueduct/internal/connector"
)

const Name = "github"

func init() {
	connector.Register(Name, New)
}

// Config is stored inside sources.config for GitHub sources.
type Config struct {
	Owner    string   `json:"owner"`
	Repo     string   `json:"repo"`
	BaseURL  string   `json:"base_url,omitempty"`
	Entities []string `json:"entities,omitempty"`
}

// Connector implements connector.Connector for GitHub repositories.
type Connector struct {
	spec   connector.SourceSpec
	cfg    Config
	client *client
}

// New constructs a GitHub connector, resolving its bearer token from the env
// var named in spec.CredentialsRef.
func New(spec connector.SourceSpec, httpClient *http.Client) (connector.Connector, error) {
	var cfg Config
	if len(spec.Config) > 0 {
		if err := json.Unmarshal(spec.Config, &cfg); err != nil {
			return nil, &connector.Error{Kind: connector.ErrKindBadConfig, Message: "invalid github config", Cause: err}
		}
	}
	if strings.TrimSpace(cfg.Owner) == "" || strings.TrimSpace(cfg.Repo) == "" {
		return nil, &connector.Error{Kind: connector.ErrKindBadConfig, Message: "github config requires owner and repo"}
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

// Name returns "github".
func (g *Connector) Name() string { return Name }

// Entities returns the configured entity list, defaulting to issues and pull_requests.
func (g *Connector) Entities() []string {
	if len(g.cfg.Entities) > 0 {
		return g.cfg.Entities
	}
	return []string{"issues", "pull_requests"}
}

func (g *Connector) repoFull() string {
	return g.cfg.Owner + "/" + g.cfg.Repo
}

// List fetches one page of normalized issues or pull requests from GitHub.
func (g *Connector) List(ctx context.Context, req connector.ListRequest) (connector.ListResponse, error) {
	cp := decodeCheckpoint(req.Checkpoint)
	targetURL := req.Cursor
	if targetURL == "" {
		pageSize := req.PageSize
		if pageSize <= 0 || pageSize > 100 {
			pageSize = 100
		}
		targetURL = g.client.listURL(g.cfg.Owner, g.cfg.Repo, req.Entity, cp.Since, pageSize)
	}

	res, err := g.client.get(ctx, targetURL, req.ETag)
	out := connector.ListResponse{
		RateLimit:   res.RateLimit,
		ETag:        res.ETag,
		NotModified: res.NotModified,
	}
	if err != nil {
		return out, err
	}
	if res.NotModified {
		return out, nil
	}

	maxUpdated := parseTimeOrZero(cp.Since)
	switch req.Entity {
	case "issues":
		var items []ghIssue
		if err := json.Unmarshal(res.Body, &items); err != nil {
			return out, &connector.Error{Kind: connector.ErrKindTransient, Message: "decode github issues", Cause: err}
		}
		for _, item := range items {
			if item.PullRequest != nil {
				continue
			}
			rec, updated, err := mapIssue(item, g.repoFull())
			if err != nil {
				return out, fmt.Errorf("map issue %d: %w", item.Number, err)
			}
			out.Records = append(out.Records, rec)
			if updated.After(maxUpdated) {
				maxUpdated = updated
			}
		}
	case "pull_requests":
		var items []ghPullRequest
		if err := json.Unmarshal(res.Body, &items); err != nil {
			return out, &connector.Error{Kind: connector.ErrKindTransient, Message: "decode github pull requests", Cause: err}
		}
		for _, item := range items {
			rec, updated, err := mapPullRequest(item, g.repoFull())
			if err != nil {
				return out, fmt.Errorf("map pull request %d: %w", item.Number, err)
			}
			out.Records = append(out.Records, rec)
			if updated.After(maxUpdated) {
				maxUpdated = updated
			}
		}
	default:
		return out, &connector.Error{Kind: connector.ErrKindBadConfig, Message: fmt.Sprintf("unsupported github entity %q", req.Entity)}
	}

	if res.NextURL != "" {
		out.HasMore = true
		out.NextCursor = res.NextURL
	}
	if !maxUpdated.IsZero() {
		out.NextCheckpoint = encodeCheckpoint(maxUpdated.UTC().Format(time.RFC3339))
	}
	return out, nil
}

func parseTimeOrZero(raw string) time.Time {
	if raw == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}
