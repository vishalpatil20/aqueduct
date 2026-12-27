package api

import (
	"html/template"
	"net/http"

	"github.com/vishalpatil20/aqueduct/internal/connector"
	"github.com/vishalpatil20/aqueduct/internal/version"
)

var statusTmpl = template.Must(template.New("status").Parse(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>Aqueduct Status</title>
  <style>
    body { font-family: system-ui, -apple-system, sans-serif; max-width: 680px; margin: 48px auto; padding: 0 20px; color: #1f2937; }
    h1 { font-size: 1.5rem; margin-bottom: 0.25rem; }
    .meta { color: #6b7280; font-size: 0.9rem; margin-bottom: 1.5rem; }
    .card { border: 1px solid #e5e7eb; border-radius: 8px; padding: 16px 20px; margin-bottom: 16px; }
    .ok { color: #059669; font-weight: 600; }
    .down { color: #dc2626; font-weight: 600; }
    ul { margin: 8px 0 0; padding-left: 20px; }
    code { background: #f3f4f6; padding: 2px 6px; border-radius: 4px; font-size: 0.85rem; }
  </style>
</head>
<body>
  <h1>Aqueduct</h1>
  <div class="meta">Version <code>{{.Version}}</code> &middot; Commit <code>{{.Commit}}</code> &middot; Built <code>{{.BuildDate}}</code></div>
  <div class="card">
    <div>Database: <span class="{{if .DBHealthy}}ok{{else}}down{{end}}">{{if .DBHealthy}}Ready{{else}}Unavailable{{end}}</span></div>
  </div>
  <div class="card">
    <div>Registered Connectors:</div>
    <ul>
      {{range .Connectors}}<li><code>{{.}}</code></li>{{else}}<li>none</li>{{end}}
    </ul>
  </div>
  <div class="card">
    <div>Endpoints: <code>/healthz</code> &middot; <code>/readyz</code> &middot; <code>/v1/workspaces</code> &middot; <code>/v1/sources</code> &middot; <code>/v1/records</code> &middot; <code>/v1/runs</code> &middot; <code>/v1/webhooks/{connector}/{sourceID}</code></div>
  </div>
</body>
</html>
`))

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	dbOK := s.store != nil && s.store.Ping(r.Context()) == nil
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = statusTmpl.Execute(w, map[string]any{
		"Version":    version.Version,
		"Commit":     version.Commit,
		"BuildDate":  version.BuildDate,
		"DBHealthy":  dbOK,
		"Connectors": connector.Names(),
	})
}
