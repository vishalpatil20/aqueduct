package slack

import (
	"context"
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

const defaultBaseURL = "https://slack.com/api"

type client struct {
	baseURL    string
	token      string
	httpClient *http.Client
}

func newClient(baseURL, token string, httpClient *http.Client) *client {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultBaseURL
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		token:      strings.TrimSpace(token),
		httpClient: httpClient,
	}
}

func (c *client) history(ctx context.Context, channelID, oldest, cursor string, limit int) ([]byte, *connector.RateLimit, error) {
	u, _ := url.Parse(c.baseURL + "/conversations.history")
	q := u.Query()
	q.Set("channel", channelID)
	q.Set("limit", strconv.Itoa(limit))
	if oldest != "" {
		q.Set("oldest", oldest)
	}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil, &connector.Error{Kind: connector.ErrKindBadConfig, Message: "build slack request", Cause: err}
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, nil, &connector.Error{Kind: connector.ErrKindTransient, Message: "slack request failed", Cause: err}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, nil, &connector.Error{Kind: connector.ErrKindTransient, Message: "read slack response", Cause: err}
	}

	if resp.StatusCode == http.StatusTooManyRequests {
		retry := 30 * time.Second
		if v := resp.Header.Get("Retry-After"); v != "" {
			if secs, err := strconv.Atoi(v); err == nil && secs > 0 {
				retry = time.Duration(secs) * time.Second
			}
		}
		rl := &connector.RateLimit{Remaining: 0, ResetAt: time.Now().UTC().Add(retry)}
		return nil, rl, &connector.Error{Kind: connector.ErrKindRateLimit, Message: "slack rate limited", RetryAfter: retry}
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, nil, &connector.Error{Kind: connector.ErrKindAuth, Message: fmt.Sprintf("slack auth failed with status %d", resp.StatusCode)}
	}
	if resp.StatusCode >= 500 {
		return nil, nil, &connector.Error{Kind: connector.ErrKindTransient, Message: fmt.Sprintf("slack server error %d", resp.StatusCode)}
	}
	if resp.StatusCode >= 400 {
		return nil, nil, &connector.Error{Kind: connector.ErrKindBadConfig, Message: fmt.Sprintf("slack unexpected status %d", resp.StatusCode)}
	}

	return body, nil, nil
}

type slackCheckpoint struct {
	OldestTS string `json:"oldest_ts,omitempty"`
}

func decodeCheckpoint(raw json.RawMessage) slackCheckpoint {
	var cp slackCheckpoint
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &cp)
	}
	return cp
}

func encodeCheckpoint(oldest string) json.RawMessage {
	if oldest == "" {
		return nil
	}
	b, _ := json.Marshal(slackCheckpoint{OldestTS: oldest})
	return b
}
