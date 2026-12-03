package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/packratlabs/packrat-cli/internal/report"
)

const orgUsage = "packrat org: the commands are packrat org and packrat org set pull-comments on|off. Run packrat help org for details.\n"

// runOrg reads or changes the settings of the org the command reads, which apply to every app in it.
func runOrg(w world, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("org", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "")
	words, err := parseInterleaved(fs, args)
	switch {
	case err != nil:
		return say(stderr, orgUsage, exitUsage)
	case len(words) == 0:
		return orgShow(w, *asJSON, stdout, stderr)
	case words[0] == "set":
		return orgSet(w, words[1:], *asJSON, stdout, stderr)
	default:
		return say(stderr, orgUsage, exitUsage)
	}
}

func orgShow(w world, asJSON bool, stdout, stderr io.Writer) int {
	const name = "org"
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	settings, err := client.OrgSettings(context.Background())
	if err != nil {
		return fail(stderr, name, name, err)
	}
	write := report.OrgSettings
	if asJSON {
		write = report.OrgSettingsJSON
	}
	if err := write(stdout, settings); err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	return exitOK
}

func orgSet(w world, words []string, asJSON bool, stdout, stderr io.Writer) int {
	const name = "org set"
	switch {
	case len(words) != 2:
		return say(stderr, "packrat "+name+": the command is packrat org set pull-comments on|off\n", exitUsage)
	case words[0] != "pull-comments":
		return say(stderr, fmt.Sprintf("packrat %s: there is no setting %q. The setting you can change is pull-comments.\n", name, words[0]), exitUsage)
	case words[1] != "on" && words[1] != "off":
		return say(stderr, fmt.Sprintf("packrat %s: pull-comments is on or off, not %q\n", name, words[1]), exitUsage)
	}
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	settings, err := client.SetPullComments(context.Background(), words[1] == "on")
	if err != nil {
		return fail(stderr, name, name, err)
	}
	write := report.OrgSettingsSaved
	if asJSON {
		write = report.OrgSettingsJSON
	}
	if err := write(stdout, settings); err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	return exitOK
}
