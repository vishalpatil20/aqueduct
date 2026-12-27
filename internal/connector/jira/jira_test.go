package jira

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/vishalpatil20/aqueduct/internal/connector"
	"github.com/vishalpatil20/aqueduct/internal/connector/framework"
)

func TestJiraListPaginationAndWebhook(t *testing.T) {
	t.Setenv("TEST_JIRA_TOKEN", "jtok")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Contains(t, r.Header.Get("Authorization"), "Basic ")
		if r.URL.Query().Get("startAt") == "1" {
			_, _ = w.Write([]byte(`{"startAt":1,"maxResults":1,"total":2,"issues":[{"id":"1002","key":"AQ-2","fields":{"summary":"Second","status":{"name":"Done"},"created":"2026-12-01T10:00:00Z","updated":"2026-12-03T10:00:00Z"}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"startAt":0,"maxResults":1,"total":2,"issues":[{"id":"1001","key":"AQ-1","fields":{"summary":"First","status":{"name":"Open"},"created":"2026-12-01T09:00:00Z","updated":"2026-12-02T09:00:00Z"}}]}`))
	}))
	defer srv.Close()

	cfg, _ := json.Marshal(Config{BaseURL: srv.URL, ProjectKey: "AQ", Email: "ops@example.com"})
	c, err := New(connector.SourceSpec{CredentialsRef: "TEST_JIRA_TOKEN", Config: cfg}, srv.Client())
	require.NoError(t, err)

	p1, err := c.List(context.Background(), connector.ListRequest{Entity: "issues", PageSize: 1})
	require.NoError(t, err)
	require.Len(t, p1.Records, 1)
	assert.Equal(t, "1001", p1.Records[0].ExternalID)
	assert.True(t, p1.HasMore)
	assert.Equal(t, "1", p1.NextCursor)

	p2, err := c.List(context.Background(), connector.ListRequest{Entity: "issues", Cursor: p1.NextCursor, PageSize: 1})
	require.NoError(t, err)
	require.Len(t, p2.Records, 1)
	assert.Equal(t, "1002", p2.Records[0].ExternalID)
	assert.False(t, p2.HasMore)

	body := []byte(`{"webhookEvent":"jira:issue_updated","issue":{"id":"2001","key":"AQ-9","fields":{"summary":"Webhook","status":{"name":"In Progress"},"created":"2026-12-04T09:00:00Z","updated":"2026-12-04T10:00:00Z"}}}`)
	sig := "sha256=" + framework.ComputeHMACSHA256Hex("secret", body)
	recs, err := c.VerifyWebhook(context.Background(), connector.WebhookRequest{
		Headers: map[string]string{"X-Hub-Signature": sig},
		Body:    body,
		Secret:  "secret",
	})
	require.NoError(t, err)
	require.Len(t, recs, 1)
	assert.Equal(t, "2001", recs[0].ExternalID)
}
