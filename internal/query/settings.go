package query

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// Settings are a person's own, not an org's, so only a key from packrat login reads them.
type Settings struct {
	Email       string `json:"email"`
	IssueAlerts bool   `json:"issue_alerts"`
}

// Settings reads the settings of the person whose key asks.
func (c Client) Settings(ctx context.Context) (Settings, error) {
	var settings Settings
	if err := c.get(ctx, "/settings", &settings); err != nil {
		return Settings{}, err
	}
	return settings, nil
}

// SetIssueAlerts turns the person's mail for each new issue on or off, and answers with the settings after it.
func (c Client) SetIssueAlerts(ctx context.Context, on bool) (Settings, error) {
	payload, err := json.Marshal(map[string]bool{"issue_alerts": on})
	if err != nil {
		return Settings{}, fmt.Errorf("writing the change: %w", err)
	}
	body, err := c.send(ctx, "PATCH", "/settings", "application/json", "application/json", strings.NewReader(string(payload)))
	if err != nil {
		return Settings{}, err
	}
	var settings Settings
	return settings, decode(c.BaseURL, body, &settings)
}
