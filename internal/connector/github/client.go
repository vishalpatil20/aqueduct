package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vishalpatil20/aqueduct/internal/connector"
)

const defaultBaseURL = "https://api.github.com"

type client struct {
	baseURL    string
	token      string
	httpClient *http.Client

	etagMu sync.RWMutex
	etags  map[string]string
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
		token:      token,
		httpClient: httpClient,
		etags:      make(map[string]string),
	}
}

type fetchResult struct {
	Body        []byte
	NextURL     string
	ETag        string
	NotModified bool
	RateLimit   *connector.RateLimit
}

func (c *client) get(ctx context.Context, targetURL, explicitETag string) (fetchResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return fetchResult{}, &connector.Error{Kind: connector.ErrKindBadConfig, Message: "build github request", Cause: err}
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	etag := explicitETag
	if etag == "" {
		c.etagMu.RLock()
		etag = c.etags[targetURL]
		c.etagMu.RUnlock()
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fetchResult{}, &connector.Error{Kind: connector.ErrKindTransient, Message: "github request failed", Cause: err}
	}
	defer resp.Body.Close()

	rl := parseRateLimit(resp.Header)
	res := fetchResult{
		ETag:      resp.Header.Get("ETag"),
		NextURL:   parseNextLink(resp.Header.Get("Link")),
		RateLimit: rl,
	}

	if resp.StatusCode == http.StatusNotModified {
		res.NotModified = true
		return res, nil
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return res, &connector.Error{Kind: connector.ErrKindTransient, Message: "read github response", Cause: err}
	}

	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		if res.ETag != "" {
			c.etagMu.Lock()
			c.etags[targetURL] = res.ETag
			c.etagMu.Unlock()
		}
		res.Body = body
		return res, nil
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		if rl != nil && rl.Remaining == 0 {
			retryAfter := time.Until(rl.ResetAt)
			if retryAfter < time.Second {
				retryAfter = time.Second
			}
			return res, &connector.Error{Kind: connector.ErrKindRateLimit, Message: "github rate limit exceeded", RetryAfter: retryAfter}
		}
		return res, &connector.Error{Kind: connector.ErrKindAuth, Message: fmt.Sprintf("github auth failed with status %d", resp.StatusCode)}
	case resp.StatusCode == http.StatusTooManyRequests:
		retryAfter := 30 * time.Second
		if v := resp.Header.Get("Retry-After"); v != "" {
			if secs, err := strconv.Atoi(v); err == nil && secs > 0 {
				retryAfter = time.Duration(secs) * time.Second
			}
		}
		return res, &connector.Error{Kind: connector.ErrKindRateLimit, Message: "github returned 429", RetryAfter: retryAfter}
	case resp.StatusCode == http.StatusNotFound:
		return res, &connector.Error{Kind: connector.ErrKindNotFound, Message: fmt.Sprintf("github resource not found: %s", targetURL)}
	case resp.StatusCode >= 500:
		return res, &connector.Error{Kind: connector.ErrKindTransient, Message: fmt.Sprintf("github server error %d", resp.StatusCode)}
	default:
		return res, &connector.Error{Kind: connector.ErrKindBadConfig, Message: fmt.Sprintf("github unexpected status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))}
	}
}

func (c *client) listURL(owner, repo, entity, since string, pageSize int) string {
	u, _ := url.Parse(fmt.Sprintf("%s/repos/%s/%s/%s", c.baseURL, url.PathEscape(owner), url.PathEscape(repo), entityPath(entity)))
	q := u.Query()
	q.Set("state", "all")
	q.Set("sort", "updated")
	q.Set("direction", "asc")
	q.Set("per_page", strconv.Itoa(pageSize))
	if since != "" && entity == "issues" {
		q.Set("since", since)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func entityPath(entity string) string {
	switch entity {
	case "pull_requests":
		return "pulls"
	default:
		return "issues"
	}
}

func parseRateLimit(h http.Header) *connector.RateLimit {
	remStr := h.Get("X-RateLimit-Remaining")
	limStr := h.Get("X-RateLimit-Limit")
	resetStr := h.Get("X-RateLimit-Reset")
	if remStr == "" && limStr == "" {
		return nil
	}
	rl := &connector.RateLimit{}
	if v, err := strconv.Atoi(limStr); err == nil {
		rl.Limit = v
	}
	if v, err := strconv.Atoi(remStr); err == nil {
		rl.Remaining = v
	}
	if v, err := strconv.ParseInt(resetStr, 10, 64); err == nil && v > 0 {
		rl.ResetAt = time.Unix(v, 0).UTC()
	}
	return rl
}

// parseNextLink extracts the URL with rel="next" from an RFC 8288 Link header.
func parseNextLink(header string) string {
	if header == "" {
		return ""
	}
	for _, part := range strings.Split(header, ",") {
		sections := strings.Split(strings.TrimSpace(part), ";")
		if len(sections) < 2 {
			continue
		}
		link := strings.TrimSpace(sections[0])
		if !strings.HasPrefix(link, "<") || !strings.HasSuffix(link, ">") {
			continue
		}
		for _, param := range sections[1:] {
			if strings.TrimSpace(param) == `rel="next"` {
				return strings.TrimSuffix(strings.TrimPrefix(link, "<"), ">")
			}
		}
	}
	return ""
}

type githubCheckpoint struct {
	Since string `json:"since,omitempty"`
}

func decodeCheckpoint(raw json.RawMessage) githubCheckpoint {
	var cp githubCheckpoint
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &cp)
	}
	return cp
}

func encodeCheckpoint(since string) json.RawMessage {
	if since == "" {
		return nil
	}
	b, _ := json.Marshal(githubCheckpoint{Since: since})
	return b
}
