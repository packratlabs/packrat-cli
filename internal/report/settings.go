package report

import (
	"fmt"
	"io"

	"github.com/packratlabs/packrat-cli/internal/query"
)

// Kinds are the kinds of mail a person can turn off, in the order packrat settings lists them, each with its name
// and when it is sent.
var Kinds = [][3]string{
	{"digest", "Morning digest", "a mail on a morning when something new needs you"},
	{"urgent", "Urgent issues", "a mail the moment an issue cannot wait"},
	{"quick_fix", "Weekly quick fix", "a mail on Monday with one small fix worth making"},
	{"went_well", "Went well", "a mail on a quiet morning about your pull requests that worked"},
}

// IsKind says whether name is a kind of mail.
func IsKind(name string) bool {
	for _, kind := range Kinds {
		if kind[0] == name {
			return true
		}
	}
	return false
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// Settings writes where Packrat mails you and which kinds of mail are on, then how to change one.
func Settings(w io.Writer, s query.Settings) error {
	out := fmt.Sprintf("Mail goes to     %s\n", s.Email)
	for _, kind := range Kinds {
		out += fmt.Sprintf("%-16s %-3s    %s\n", kind[1], onOff(s.Notifications[kind[0]]), kind[2])
	}
	if s.TimeZone != "" {
		out += fmt.Sprintf("%-16s %s    the morning digest arrives at 07:00 there\n", "Time zone", s.TimeZone)
	}
	return put(w, out+"\nChange one with: packrat settings set digest|urgent|quick_fix|went_well on|off, or packrat settings set timezone <zone>\n")
}

// TimeZoneSaved says the time zone the person is now in.
func TimeZoneSaved(w io.Writer, s query.Settings) error {
	return put(w, fmt.Sprintf("Your time zone is %s. The morning digest arrives at 07:00 there.\n", s.TimeZone))
}

// SettingsSaved says what the kind of mail that changed is now.
func SettingsSaved(w io.Writer, s query.Settings, changed string) error {
	for _, kind := range Kinds {
		if kind[0] != changed {
			continue
		}
		if s.Notifications[changed] {
			return put(w, fmt.Sprintf("%s mail is on. Packrat sends %s %s.\n", kind[1], s.Email, kind[2]))
		}
		return put(w, fmt.Sprintf("%s mail is off.\n", kind[1]))
	}
	return nil
}

// SettingsJSON writes the API's answer as it was read.
func SettingsJSON(w io.Writer, s query.Settings) error { return putJSON(w, s) }
