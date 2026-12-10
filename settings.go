package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/packratlabs/packrat-cli/internal/query"
	"github.com/packratlabs/packrat-cli/internal/report"
)

const settingsUsage = "packrat settings: the commands are packrat settings, packrat settings set digest|urgent|quick_fix|went_well on|off and packrat settings set timezone <zone>. Run packrat help settings for details.\n"

// runSettings reads or changes the settings of the person signed in, which belong to no org.
func runSettings(w world, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("settings", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "")
	words, err := parseInterleaved(fs, args)
	switch {
	case err != nil:
		return say(stderr, settingsUsage, exitUsage)
	case len(words) == 0:
		return settingsShow(w, *asJSON, stdout, stderr)
	case words[0] == "set":
		return settingsSet(w, words[1:], *asJSON, stdout, stderr)
	default:
		return say(stderr, settingsUsage, exitUsage)
	}
}

func settingsShow(w world, asJSON bool, stdout, stderr io.Writer) int {
	const name = "settings"
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	settings, err := client.Settings(context.Background())
	if err != nil {
		return fail(stderr, name, name, err)
	}
	write := report.Settings
	if asJSON {
		write = report.SettingsJSON
	}
	if err := write(stdout, settings); err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	return exitOK
}

func settingsSet(w world, words []string, asJSON bool, stdout, stderr io.Writer) int {
	const name = "settings set"
	zone := len(words) == 2 && words[0] == "timezone"
	switch {
	case len(words) != 2:
		return say(stderr, "packrat "+name+": the command is packrat settings set digest|urgent|quick_fix|went_well on|off, or packrat settings set timezone <zone>\n", exitUsage)
	case zone:
	case !report.IsKind(words[0]):
		return say(stderr, fmt.Sprintf("packrat %s: there is no setting %q. The settings you can change are digest, urgent, quick_fix, went_well and timezone.\n", name, words[0]), exitUsage)
	case words[1] != "on" && words[1] != "off":
		return say(stderr, fmt.Sprintf("packrat %s: %s is on or off, not %q\n", name, words[0], words[1]), exitUsage)
	}
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	var settings query.Settings
	if zone {
		settings, err = client.SetTimeZone(context.Background(), words[1])
	} else {
		settings, err = client.Notify(context.Background(), words[0], words[1] == "on")
	}
	if err != nil {
		return fail(stderr, name, name, err)
	}
	switch {
	case asJSON:
		err = report.SettingsJSON(stdout, settings)
	case zone:
		err = report.TimeZoneSaved(stdout, settings)
	default:
		err = report.SettingsSaved(stdout, settings, words[0])
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	return exitOK
}
