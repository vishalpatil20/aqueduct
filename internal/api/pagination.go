package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"
)

type keysetCursor struct {
	UpdatedAt time.Time `json:"u"`
	ID        string    `json:"i"`
}

func encodeCursor(updatedAt time.Time, id string) string {
	b, err := json.Marshal(keysetCursor{UpdatedAt: updatedAt.UTC(), ID: id})
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(raw string) (*time.Time, string, error) {
	if raw == "" {
		return nil, "", nil
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, "", fmt.Errorf("invalid cursor encoding")
	}
	var c keysetCursor
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, "", fmt.Errorf("invalid cursor payload")
	}
	if c.ID == "" || c.UpdatedAt.IsZero() {
		return nil, "", fmt.Errorf("incomplete cursor")
	}
	u := c.UpdatedAt.UTC()
	return &u, c.ID, nil
}
