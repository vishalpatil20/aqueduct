package slack

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/vishalpatil20/aqueduct/internal/connector"
)

type slackMessage struct {
	Type     string `json:"type"`
	User     string `json:"user"`
	Text     string `json:"text"`
	TS       string `json:"ts"`
	ThreadTS string `json:"thread_ts,omitempty"`
	Channel  string `json:"channel,omitempty"`
}

func mapMessage(channelID string, msg slackMessage) (connector.CanonicalRecord, error) {
	ch := msg.Channel
	if ch == "" {
		ch = channelID
	}
	occ := parseSlackTS(msg.TS)
	payload, err := json.Marshal(map[string]any{
		"source":    "slack",
		"entity":    "messages",
		"channel":   ch,
		"user":      msg.User,
		"text":      msg.Text,
		"ts":        msg.TS,
		"thread_ts": msg.ThreadTS,
	})
	if err != nil {
		return connector.CanonicalRecord{}, err
	}
	return connector.CanonicalRecord{
		Entity:     "messages",
		ExternalID: ch + ":" + msg.TS,
		OccurredAt: occ,
		Payload:    payload,
	}, nil
}

func parseSlackTS(ts string) *time.Time {
	if ts == "" {
		return nil
	}
	secPart := ts
	if idx := strings.IndexByte(ts, '.'); idx >= 0 {
		secPart = ts[:idx]
	}
	secs, err := strconv.ParseInt(secPart, 10, 64)
	if err != nil {
		return nil
	}
	t := time.Unix(secs, 0).UTC()
	return &t
}
