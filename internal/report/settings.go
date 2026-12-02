package report

import (
	"fmt"
	"io"

	"github.com/packratlabs/packrat-cli/internal/query"
)

// Settings writes where Packrat mails you and whether issue alerts are on, then how to turn them the other way.
func Settings(w io.Writer, s query.Settings) error {
	state, other := "off", "on"
	if s.IssueAlerts {
		state, other = "on", "off"
	}
	return put(w, fmt.Sprintf("Mail goes to   %s\nIssue alerts   %-3s    a mail for each new issue in an app you can see\n\n"+
		"Turn them %s with: packrat settings set issue-alerts %s\n", s.Email, state, other, other))
}

// SettingsSaved says what issue alerts are now.
func SettingsSaved(w io.Writer, s query.Settings) error {
	if s.IssueAlerts {
		return put(w, "Issue alerts are on. Packrat mails "+s.Email+" about each new issue in an app you can see.\n")
	}
	return put(w, "Issue alerts are off. Packrat won't mail "+s.Email+" about new issues.\n")
}

// SettingsJSON writes the API's answer as it was read.
func SettingsJSON(w io.Writer, s query.Settings) error { return putJSON(w, s) }
