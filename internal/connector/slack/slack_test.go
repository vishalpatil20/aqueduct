package slack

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

func TestSlackListAndWebhook(t *testing.T) {
	t.Setenv("TEST_SLACK_TOKEN", "xoxb-test")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer xoxb-test", r.Header.Get("Authorization"))
		if r.URL.Query().Get("cursor") == "cur2" {
			_, _ = w.Write([]byte(`{"ok":true,"messages":[{"type":"message","user":"U2","text":"second","ts":"1700000002.000100"}],"has_more":false}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"messages":[{"type":"message","user":"U1","text":"first","ts":"1700000001.000100"}],"has_more":true,"response_metadata":{"next_cursor":"cur2"}}`))
	}))
	defer srv.Close()

	cfg, _ := json.Marshal(Config{ChannelID: "C123", BaseURL: srv.URL})
	c, err := New(connector.SourceSpec{CredentialsRef: "TEST_SLACK_TOKEN", Config: cfg}, srv.Client())
	require.NoError(t, err)

	p1, err := c.List(context.Background(), connector.ListRequest{Entity: "messages", PageSize: 50})
	require.NoError(t, err)
	require.Len(t, p1.Records, 1)
	assert.Equal(t, "C123:1700000001.000100", p1.Records[0].ExternalID)
	assert.True(t, p1.HasMore)

	p2, err := c.List(context.Background(), connector.ListRequest{Entity: "messages", Cursor: p1.NextCursor, PageSize: 50})
	require.NoError(t, err)
	require.Len(t, p2.Records, 1)
	assert.Equal(t, "C123:1700000002.000100", p2.Records[0].ExternalID)
	assert.JSONEq(t, `{"oldest_ts":"1700000002.000100"}`, string(p2.NextCheckpoint))

	body := []byte(`{"type":"event_callback","event":{"type":"message","channel":"C123","user":"U9","text":"hi","ts":"1700000099.000100"}}`)
	ts := "1700000100"
	sig := "v0=" + framework.ComputeHMACSHA256Hex("signing_secret", append([]byte("v0:"+ts+":"), body...))
	recs, err := c.VerifyWebhook(context.Background(), connector.WebhookRequest{
		Headers: map[string]string{
			"X-Slack-Request-Timestamp": ts,
			"X-Slack-Signature":         sig,
		},
		Body:   body,
		Secret: "signing_secret",
	})
	require.NoError(t, err)
	require.Len(t, recs, 1)
	assert.Equal(t, "C123:1700000099.000100", recs[0].ExternalID)
}
