package report

import (
	"fmt"
	"io"

	"github.com/packratlabs/packrat-cli/internal/query"
)

// OrgSettings says which org the settings are for, and whether Packrat comments on its pull requests.
func OrgSettings(w io.Writer, s query.OrgSettings) error {
	state, other := "off", "on"
	if s.PullComments {
		state, other = "on", "off"
	}
	return put(w, fmt.Sprintf("Org             %s (%s)\nPull comments   %-3s    a comment on a pull request when its verification changes\n\n"+
		"Turn them %s with: packrat org set pull-comments %s\n", s.Name, s.Org, state, other, other))
}

// OrgSettingsSaved says what pull request comments are now.
func OrgSettingsSaved(w io.Writer, s query.OrgSettings) error {
	if s.PullComments {
		return put(w, "Pull request comments are on. Packrat comments on the pull requests of every app in "+s.Name+".\n")
	}
	return put(w, "Pull request comments are off. Packrat won't comment on the pull requests of any app in "+s.Name+".\n")
}

// OrgSettingsJSON writes the API's answer as it was read.
func OrgSettingsJSON(w io.Writer, s query.OrgSettings) error { return putJSON(w, s) }
