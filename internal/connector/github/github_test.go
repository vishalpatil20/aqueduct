package github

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

func TestGitHubListAndPagination(t *testing.T) {
	t.Setenv("TEST_GH_TOKEN", "ghp_test")

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer ghp_test", r.Header.Get("Authorization"))
		w.Header().Set("X-RateLimit-Limit", "5000")
		w.Header().Set("X-RateLimit-Remaining", "4999")
		w.Header().Set("X-RateLimit-Reset", "1800000000")

		if r.URL.Query().Get("page") == "2" {
			w.Header().Set("ETag", `"page-2"`)
			_, _ = w.Write([]byte(`[
				{"id":102,"number":2,"title":"Second","body":"desc","state":"closed","html_url":"https://github.com/o/r/issues/2","user":{"login":"bob"},"labels":[],"created_at":"2026-12-01T10:00:00Z","updated_at":"2026-12-02T12:00:00Z"}
			]`))
			return
		}
		if r.Header.Get("If-None-Match") == `"page-1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"page-1"`)
		w.Header().Set("Link", `<`+srv.URL+`/repos/o/r/issues?page=2>; rel="next"`)
		_, _ = w.Write([]byte(`[
			{"id":101,"number":1,"title":"First","body":"body","state":"open","html_url":"https://github.com/o/r/issues/1","user":{"login":"alice"},"labels":[{"name":"bug"}],"created_at":"2026-12-01T09:00:00Z","updated_at":"2026-12-01T11:00:00Z"},
			{"id":999,"number":3,"title":"Ignore PR","state":"open","pull_request":{},"user":{"login":"alice"},"created_at":"2026-12-01T09:00:00Z","updated_at":"2026-12-01T11:00:00Z"}
		]`))
	}))
	defer srv.Close()

	cfg, _ := json.Marshal(Config{Owner: "o", Repo: "r", BaseURL: srv.URL, Entities: []string{"issues"}})
	c, err := New(connector.SourceSpec{
		ID:             "src-1",
		Connector:      Name,
		CredentialsRef: "TEST_GH_TOKEN",
		Config:         cfg,
	}, srv.Client())
	require.NoError(t, err)

	// Page 1 filters out pull_request entries and reports next link + rate limit.
	resp1, err := c.List(context.Background(), connector.ListRequest{Entity: "issues", PageSize: 50})
	require.NoError(t, err)
	require.Len(t, resp1.Records, 1)
	assert.Equal(t, "101", resp1.Records[0].ExternalID)
	assert.True(t, resp1.HasMore)
	assert.NotNil(t, resp1.RateLimit)
	assert.Equal(t, 4999, resp1.RateLimit.Remaining)

	// Repeating page 1 returns 304 NotModified thanks to ETag cache.
	notMod, err := c.List(context.Background(), connector.ListRequest{Entity: "issues", PageSize: 50})
	require.NoError(t, err)
	assert.True(t, notMod.NotModified)

	// Page 2 advances checkpoint.
	resp2, err := c.List(context.Background(), connector.ListRequest{Entity: "issues", Cursor: resp1.NextCursor})
	require.NoError(t, err)
	require.Len(t, resp2.Records, 1)
	assert.Equal(t, "102", resp2.Records[0].ExternalID)
	assert.False(t, resp2.HasMore)
	assert.JSONEq(t, `{"since":"2026-12-02T12:00:00Z"}`, string(resp2.NextCheckpoint))
}

func TestGitHubVerifyWebhook(t *testing.T) {
	cfg, _ := json.Marshal(Config{Owner: "o", Repo: "r"})
	c, err := New(connector.SourceSpec{Config: cfg}, nil)
	require.NoError(t, err)

	body := []byte(`{"action":"opened","repository":{"full_name":"o/r"},"issue":{"id":555,"number":7,"title":"Hook issue","state":"open","user":{"login":"carol"},"created_at":"2026-12-05T10:00:00Z","updated_at":"2026-12-05T10:05:00Z"}}`)
	secret := "whsec_test"
	validSig := "sha256=" + framework.ComputeHMACSHA256Hex(secret, body)

	cases := []struct {
		name      string
		event     string
		sig       string
		wantErr   bool
		wantCount int
	}{
		{name: "valid issue webhook", event: "issues", sig: validSig, wantCount: 1},
		{name: "valid ping ignored", event: "ping", sig: validSig, wantCount: 0},
		{name: "invalid signature", event: "issues", sig: "sha256=deadbeef", wantErr: true},
		{name: "missing signature", event: "issues", sig: "", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recs, err := c.VerifyWebhook(context.Background(), connector.WebhookRequest{
				EventType: tc.event,
				Headers:   map[string]string{"X-Hub-Signature-256": tc.sig},
				Body:      body,
				Secret:    secret,
			})
			if tc.wantErr {
				require.Error(t, err)
				assert.Equal(t, connector.ErrKindBadWebhook, connector.KindOf(err))
				return
			}
			require.NoError(t, err)
			assert.Len(t, recs, tc.wantCount)
		})
	}
}
