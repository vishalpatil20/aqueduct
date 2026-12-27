package jira

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/vishalpatil20/aqueduct/internal/connector"
)

type client struct {
	baseURL    string
	email      string
	token      string
	httpClient *http.Client
}

func newClient(baseURL, email, token string, httpClient *http.Client) *client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		email:      strings.TrimSpace(email),
		token:      strings.TrimSpace(token),
		httpClient: httpClient,
	}
}

func (c *client) searchIssues(ctx context.Context, projectKey, updatedAfter string, startAt, maxResults int) ([]byte, *connector.RateLimit, error) {
	jql := fmt.Sprintf(`project = "%s"`, strings.ReplaceAll(projectKey, `"`, `\"`))
	if updatedAfter != "" {
		jql += fmt.Sprintf(` AND updated >= "%s"`, updatedAfter)
	}
	jql += " ORDER BY updated ASC"

	u, err := url.Parse(c.baseURL + "/rest/api/3/search")
	if err != nil {
		return nil, nil, &connector.Error{Kind: connector.ErrKindBadConfig, Message: "invalid jira base_url", Cause: err}
	}
	q := u.Query()
	q.Set("jql", jql)
	q.Set("startAt", strconv.Itoa(startAt))
	q.Set("maxResults", strconv.Itoa(maxResults))
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil, &connector.Error{Kind: connector.ErrKindBadConfig, Message: "build jira request", Cause: err}
	}
	req.Header.Set("Accept", "application/json")
	if c.token != "" {
		if c.email != "" {
			creds := base64.StdEncoding.EncodeToString([]byte(c.email + ":" + c.token))
			req.Header.Set("Authorization", "Basic "+creds)
		} else {
			req.Header.Set("Authorization", "Bearer "+c.token)
		}
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, nil, &connector.Error{Kind: connector.ErrKindTransient, Message: "jira request failed", Cause: err}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, nil, &connector.Error{Kind: connector.ErrKindTransient, Message: "read jira response", Cause: err}
	}

	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return body, parseRateLimit(resp.Header), nil
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, nil, &connector.Error{Kind: connector.ErrKindAuth, Message: fmt.Sprintf("jira auth failed with status %d", resp.StatusCode)}
	case resp.StatusCode == http.StatusTooManyRequests:
		retry := 30 * time.Second
		if v := resp.Header.Get("Retry-After"); v != "" {
			if secs, err := strconv.Atoi(v); err == nil && secs > 0 {
				retry = time.Duration(secs) * time.Second
			}
		}
		return nil, nil, &connector.Error{Kind: connector.ErrKindRateLimit, Message: "jira rate limit exceeded", RetryAfter: retry}
	case resp.StatusCode >= 500:
		return nil, nil, &connector.Error{Kind: connector.ErrKindTransient, Message: fmt.Sprintf("jira server error %d", resp.StatusCode)}
	default:
		return nil, nil, &connector.Error{Kind: connector.ErrKindBadConfig, Message: fmt.Sprintf("jira unexpected status %d", resp.StatusCode)}
	}
}

func parseRateLimit(h http.Header) *connector.RateLimit {
	remStr := h.Get("X-RateLimit-Remaining")
	if remStr == "" {
		return nil
	}
	rl := &connector.RateLimit{}
	if v, err := strconv.Atoi(remStr); err == nil {
		rl.Remaining = v
	}
	if v, err := strconv.Atoi(h.Get("X-RateLimit-Limit")); err == nil {
		rl.Limit = v
	}
	if v, err := strconv.Atoi(h.Get("Retry-After")); err == nil && v > 0 {
		rl.ResetAt = time.Now().UTC().Add(time.Duration(v) * time.Second)
	}
	return rl
}

type jiraCheckpoint struct {
	Updated string `json:"updated,omitempty"`
}

func decodeCheckpoint(raw json.RawMessage) jiraCheckpoint {
	var cp jiraCheckpoint
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &cp)
	}
	return cp
}

func encodeCheckpoint(updated string) json.RawMessage {
	if updated == "" {
		return nil
	}
	b, _ := json.Marshal(jiraCheckpoint{Updated: updated})
	return b
}
