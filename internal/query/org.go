package query

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// OrgSettings are the settings of the org a request names, which every key that opens it reads and changes.
type OrgSettings struct {
	Org          string `json:"org"`
	Name         string `json:"name"`
	PullComments bool   `json:"pull_comments"`
}

// OrgSettings reads the settings of the client's org.
func (c Client) OrgSettings(ctx context.Context) (OrgSettings, error) {
	var settings OrgSettings
	if err := c.get(ctx, "/org", &settings); err != nil {
		return OrgSettings{}, err
	}
	return settings, nil
}

// SetPullComments turns Packrat's comments on the org's pull requests on or off, and answers with the settings after it.
func (c Client) SetPullComments(ctx context.Context, on bool) (OrgSettings, error) {
	payload, err := json.Marshal(map[string]bool{"pull_comments": on})
	if err != nil {
		return OrgSettings{}, fmt.Errorf("writing the change: %w", err)
	}
	body, err := c.send(ctx, "PATCH", "/org", "application/json", "application/json", strings.NewReader(string(payload)))
	if err != nil {
		return OrgSettings{}, err
	}
	var settings OrgSettings
	return settings, decode(c.BaseURL, body, &settings)
}
