package query

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// Settings are a person's own, not an org's, so only a key from packrat login reads them. Notifications is each kind
// of mail Packrat sends the person (digest, urgent) and whether it is on. TimeZone is an IANA name: the morning digest
// arrives at 07:00 there.
type Settings struct {
	Email         string          `json:"email"`
	TimeZone      string          `json:"time_zone,omitempty"`
	Notifications map[string]bool `json:"notifications"`
}

// Settings reads the settings of the person whose key asks.
func (c Client) Settings(ctx context.Context) (Settings, error) {
	var settings Settings
	if err := c.get(ctx, "/settings", &settings); err != nil {
		return Settings{}, err
	}
	return settings, nil
}

// Notify turns one kind of the person's mail on or off, and answers with the settings after it.
func (c Client) Notify(ctx context.Context, kind string, on bool) (Settings, error) {
	return c.changeSettings(ctx, map[string]map[string]bool{"notifications": {kind: on}})
}

// SetTimeZone sets the person's time zone to an IANA name, and answers with the settings after it.
func (c Client) SetTimeZone(ctx context.Context, zone string) (Settings, error) {
	return c.changeSettings(ctx, map[string]string{"time_zone": zone})
}

func (c Client) changeSettings(ctx context.Context, change any) (Settings, error) {
	payload, err := json.Marshal(change)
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
