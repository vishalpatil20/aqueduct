package jira

import (
	"encoding/json"
	"time"

	"github.com/vishalpatil20/aqueduct/internal/connector"
)

type jiraIssue struct {
	ID     string `json:"id"`
	Key    string `json:"key"`
	Self   string `json:"self"`
	Fields struct {
		Summary string `json:"summary"`
		Status  struct {
			Name string `json:"name"`
		} `json:"status"`
		Priority struct {
			Name string `json:"name"`
		} `json:"priority"`
		Assignee *struct {
			DisplayName string `json:"displayName"`
		} `json:"assignee"`
		Labels  []string `json:"labels"`
		Created string   `json:"created"`
		Updated string   `json:"updated"`
	} `json:"fields"`
}

func mapIssue(item jiraIssue) (connector.CanonicalRecord, time.Time, error) {
	updatedAt := parseJiraTime(item.Fields.Updated)
	createdAt := parseJiraTime(item.Fields.Created)
	assignee := ""
	if item.Fields.Assignee != nil {
		assignee = item.Fields.Assignee.DisplayName
	}
	labels := item.Fields.Labels
	if labels == nil {
		labels = []string{}
	}
	payload, err := json.Marshal(map[string]any{
		"source":     "jira",
		"entity":     "issues",
		"key":        item.Key,
		"summary":    item.Fields.Summary,
		"status":     item.Fields.Status.Name,
		"priority":   item.Fields.Priority.Name,
		"assignee":   assignee,
		"labels":     labels,
		"url":        item.Self,
		"created_at": createdAt,
		"updated_at": updatedAt,
	})
	if err != nil {
		return connector.CanonicalRecord{}, time.Time{}, err
	}
	var occ *time.Time
	if !updatedAt.IsZero() {
		u := updatedAt.UTC()
		occ = &u
	}
	return connector.CanonicalRecord{
		Entity:     "issues",
		ExternalID: item.ID,
		OccurredAt: occ,
		Payload:    payload,
	}, updatedAt.UTC(), nil
}

func parseJiraTime(raw string) time.Time {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05.000-0700", "2006-01-02T15:04:05.000+0000"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
