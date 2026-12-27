package github

import (
	"encoding/json"
	"strconv"
	"time"

	"github.com/vishalpatil20/aqueduct/internal/connector"
)

type ghUser struct {
	Login string `json:"login"`
}

type ghLabel struct {
	Name string `json:"name"`
}

type ghIssue struct {
	ID          int64     `json:"id"`
	Number      int       `json:"number"`
	Title       string    `json:"title"`
	Body        string    `json:"body"`
	State       string    `json:"state"`
	HTMLURL     string    `json:"html_url"`
	User        ghUser    `json:"user"`
	Labels      []ghLabel `json:"labels"`
	PullRequest *struct{} `json:"pull_request,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type ghPullRequest struct {
	ID        int64      `json:"id"`
	Number    int        `json:"number"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	State     string     `json:"state"`
	HTMLURL   string     `json:"html_url"`
	Draft     bool       `json:"draft"`
	MergedAt  *time.Time `json:"merged_at,omitempty"`
	User      ghUser     `json:"user"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

func mapIssue(item ghIssue, repoFull string) (connector.CanonicalRecord, time.Time, error) {
	labels := make([]string, 0, len(item.Labels))
	for _, l := range item.Labels {
		labels = append(labels, l.Name)
	}
	payload, err := json.Marshal(map[string]any{
		"source":     "github",
		"entity":     "issues",
		"repository": repoFull,
		"number":     item.Number,
		"title":      item.Title,
		"body":       item.Body,
		"state":      item.State,
		"author":     item.User.Login,
		"labels":     labels,
		"url":        item.HTMLURL,
		"created_at": item.CreatedAt.UTC(),
		"updated_at": item.UpdatedAt.UTC(),
	})
	if err != nil {
		return connector.CanonicalRecord{}, time.Time{}, err
	}
	occ := item.UpdatedAt.UTC()
	return connector.CanonicalRecord{
		Entity:     "issues",
		ExternalID: strconv.FormatInt(item.ID, 10),
		OccurredAt: &occ,
		Payload:    payload,
	}, occ, nil
}

func mapPullRequest(item ghPullRequest, repoFull string) (connector.CanonicalRecord, time.Time, error) {
	payload, err := json.Marshal(map[string]any{
		"source":     "github",
		"entity":     "pull_requests",
		"repository": repoFull,
		"number":     item.Number,
		"title":      item.Title,
		"body":       item.Body,
		"state":      item.State,
		"draft":      item.Draft,
		"merged_at":  item.MergedAt,
		"author":     item.User.Login,
		"url":        item.HTMLURL,
		"created_at": item.CreatedAt.UTC(),
		"updated_at": item.UpdatedAt.UTC(),
	})
	if err != nil {
		return connector.CanonicalRecord{}, time.Time{}, err
	}
	occ := item.UpdatedAt.UTC()
	return connector.CanonicalRecord{
		Entity:     "pull_requests",
		ExternalID: strconv.FormatInt(item.ID, 10),
		OccurredAt: &occ,
		Payload:    payload,
	}, occ, nil
}
