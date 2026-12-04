package report

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/packratlabs/packrat-cli/internal/query"
)

// NothingYet is printed for a signal that no source sends.
const NothingYet = "nothing yet"

// FirstSource is printed when a source sends a signal that the app keeps from another source.
const FirstSource = "  Packrat keeps the first source of exceptions and of traces.\n  To use a different source, ask us to switch it."

// NoApps is printed when the key opens no app.
const NoApps = "No data has arrived for this org.\n\nStart the app and load a page. Then run: packrat apps"

// Fresh is how recently data must have arrived for an app to count as sending.
const Fresh = time.Hour

// A source's time is written at most once a minute, so a younger age is not known.
const exact = 2 * time.Minute

// browser is everything a page's browser sends, one row left out of the count of connected signals: an agent's
// setup loads pages with curl, which runs no JavaScript.
const browser = "browser"

var signalLabels = map[string]string{
	"exceptions": "Exceptions", "traces": "Traces", "logs": "Logs", "metrics": "Metrics", "replays": "Replays",
	browser: "Browser events",
}

// Apps writes one line for each app the key opens, and says how to connect the services that have no repository.
func Apps(w io.Writer, apps query.Apps) error {
	if len(apps.Apps) == 0 {
		return put(w, NoApps+"\n")
	}
	width, orgWidth, idWidth, lastWidth, orgs := len("APP"), len("ORG"), len("ORG ID"), len("LAST DATA"), map[string]bool{}
	lasts := make([]string, len(apps.Apps))
	for i, app := range apps.Apps {
		width = max(width, len(app.App))
		orgWidth = max(orgWidth, len(app.OrgName))
		idWidth = max(idWidth, len(app.Org))
		orgs[app.Org] = true
		lasts[i] = "none"
		if app.LastDataAt != nil {
			lasts[i] = Ago(apps.Now.Sub(*app.LastDataAt))
		}
		lastWidth = max(lastWidth, len(lasts[i]))
	}
	// An API older than SENT BY and HOSTS gives neither, and the table keeps its old shape.
	described, repoWidth, sentWidth := false, len("REPOSITORY"), len("SENT BY")
	for _, app := range apps.Apps {
		described = described || app.SentBy != "" || app.Hosts != nil
		repoWidth = max(repoWidth, len(repositoryOf(app)))
		sentWidth = max(sentWidth, len(app.SentBy))
	}
	var b strings.Builder
	// With more than one org a command needs --org, which takes the id: two orgs can share a name.
	row := func(name, org, id, last, repository, sentBy, hosts string) {
		var line string
		if len(orgs) > 1 {
			line = fmt.Sprintf("%-*s  %-*s  %-*s  %-*s  ", width, name, orgWidth, org, idWidth, id, lastWidth, last)
		} else {
			line = fmt.Sprintf("%-*s  %-*s  ", width, name, lastWidth, last)
		}
		if described {
			line += fmt.Sprintf("%-*s  %-*s  %s", repoWidth, repository, sentWidth, sentBy, hosts)
		} else {
			line += repository
		}
		b.WriteString(strings.TrimRight(line, " ") + "\n")
	}
	row("APP", "ORG", "ORG ID", "LAST DATA", "REPOSITORY", "SENT BY", "HOSTS")
	// setup --app connects every environment of a service, so a service with one connected is not named.
	connected := map[[2]string]bool{}
	for _, app := range apps.Apps {
		if app.Repository != "" {
			connected[[2]string{app.Org, serviceOf(app)}] = true
		}
	}
	// Packrat verifies a pull request in production, so only a production app is marked.
	var unverified []query.App
	for i, app := range apps.Apps {
		repository := app.Repository
		if repository == "" {
			repository = "none"
			if service := serviceOf(app); service != claudeCode && envOf(app) == "production" && !connected[[2]string{app.Org, service}] {
				repository = "none*"
				unverified = append(unverified, app)
			}
		}
		sentBy := app.SentBy
		if sentBy == "" {
			sentBy = "-"
		}
		row(app.App, app.OrgName, app.Org, lasts[i], repository, sentBy, hostsOf(app))
	}
	switch len(unverified) {
	case 0:
	case 1:
		fmt.Fprintf(&b, "\n* Packrat can't verify pull requests for %s.\n  Set up its GitHub integration by running packrat setup --app %s in its repository.\n",
			unverified[0].App, serviceOf(unverified[0]))
	default:
		names := make([]string, len(unverified))
		for i, app := range unverified {
			names[i] = app.App
		}
		fmt.Fprintf(&b, "\n* Packrat can't verify pull requests for %s.\n  Set up their GitHub integration by running packrat setup --app <service> in each app's repository.\n",
			strings.Join(names, ", "))
	}
	return put(w, b.String())
}

// hostWidth is the most of a host's name the apps table prints: a pod's name runs past 40 characters.
const hostWidth = 28

// repositoryOf is as wide as the column needs: an app with none may be marked none*.
func repositoryOf(app query.App) string {
	if app.Repository == "" {
		return "none*"
	}
	return app.Repository
}

// hostsOf reads "2  enable-production-web-…": how many hosts sent data in the app's last day, and the latest.
func hostsOf(app query.App) string {
	if app.Hosts == nil || app.Hosts.Count == 0 {
		return "-"
	}
	latest := []rune(app.Hosts.Latest)
	if len(latest) > hostWidth {
		latest = append(latest[:hostWidth-1], '…')
	}
	return strings.TrimRight(fmt.Sprintf("%d  %s", app.Hosts.Count, string(latest)), " ")
}

// claudeCode is the service of Claude Code's own telemetry, which has no repository to connect.
const claudeCode = "claude-code"

func envOf(app query.App) string {
	if app.Env != "" {
		return app.Env
	}
	_, env, _ := strings.Cut(app.App, "/")
	return env
}

func serviceOf(app query.App) string {
	if app.Service != "" {
		return app.Service
	}
	service, _, _ := strings.Cut(app.App, "/")
	return service
}

// Status writes each signal of one app, with a line for each source that sends it.
func Status(w io.Writer, s query.Status) error {
	var b strings.Builder
	b.WriteString("packrat status  " + s.App.App + "\n\n")
	unkept, connected := false, 0
	width, labelWidth := len("Datadog browser"), len("Exceptions")
	for _, signal := range s.Signals {
		labelWidth = max(labelWidth, len(signalLabel(signal.Signal)))
		for _, source := range signal.Sources {
			width = max(width, len(source.Name))
		}
	}
	fmt.Fprintf(&b, "  %-*s  %-*s  %-4s  %s\n", labelWidth, "SIGNAL", width, "SOURCE", "KEPT", "LAST DATA")
	for _, signal := range s.Signals {
		label := signalLabel(signal.Signal)
		if len(signal.Sources) == 0 {
			fmt.Fprintf(&b, "  %-*s  %s\n", labelWidth, label, NothingYet)
			continue
		}
		if signal.Signal != browser {
			connected++
		}
		for i, source := range signal.Sources {
			if i > 0 {
				label = ""
			}
			unkept = unkept || !source.Kept
			line := fmt.Sprintf("  %-*s  %-*s  %-4s  %s", labelWidth, label, width, source.Name, kept(source), seen(s, signal, source))
			b.WriteString(strings.TrimRight(line, " ") + "\n")
		}
	}
	for _, signal := range s.Signals {
		if signal.Quiet {
			b.WriteString("\n" + quiet(s, signal) + "\n")
		}
	}
	if unkept {
		b.WriteString("\n" + FirstSource + "\n")
	}
	b.WriteString("\n" + statusSummary(s, connected) + "\n")
	writeHosts(&b, s)
	return put(w, b.String())
}

// writeHosts lists the hosts that sent the app data, and under the latest one that sent a boot line, each
// setting the library settled on and where its value came from.
func writeHosts(b *strings.Builder, s query.Status) {
	if len(s.HostList) == 0 {
		return
	}
	nameCol, sentWidth, commandWidth := len("HOST"), len("SENT BY"), len("COMMAND")
	for _, host := range s.HostList {
		nameCol = max(nameCol, len(host.Host))
		sentWidth = max(sentWidth, len(orDash(host.SentBy)))
		commandWidth = max(commandWidth, len(orDash(host.Command)))
	}
	b.WriteString("\n  Hosts\n")
	fmt.Fprintf(b, "  %-*s  %-*s  %-*s  %s\n", nameCol, "HOST", sentWidth, "SENT BY", commandWidth, "COMMAND", "LAST DATA")
	var booted *query.Host
	for i, host := range s.HostList {
		last := "none"
		if host.LastSeenAt != nil {
			last = Ago(s.Now.Sub(*host.LastSeenAt))
		}
		fmt.Fprintf(b, "  %-*s  %-*s  %-*s  %s\n", nameCol, host.Host, sentWidth, orDash(host.SentBy), commandWidth, orDash(host.Command), last)
		if booted == nil && host.Boot != nil && len(host.Boot.Settings) > 0 {
			booted = &s.HostList[i]
		}
	}
	if booted == nil {
		return
	}
	var about []string
	if booted.Boot.Command != "" {
		about = append(about, booted.Boot.Command)
	}
	if booted.Boot.At != nil {
		about = append(about, Ago(s.Now.Sub(*booted.Boot.At)))
	}
	heading := "Settings at boot on " + booted.Host
	if len(about) > 0 {
		heading += " (" + strings.Join(about, ", ") + ")"
	}
	b.WriteString("\n  " + heading + "\n")
	nameWidth, valueWidth := 0, 0
	for _, setting := range booted.Boot.Settings {
		nameWidth = max(nameWidth, len(setting.Name))
		valueWidth = max(valueWidth, len(orDash(setting.Value)))
	}
	for _, setting := range booted.Boot.Settings {
		line := fmt.Sprintf("  %-*s  %-*s", nameWidth, setting.Name, valueWidth, orDash(setting.Value))
		if setting.Source != "" {
			line += "  (" + setting.Source + ")"
		}
		b.WriteString(strings.TrimRight(line, " ") + "\n")
	}
}

func orDash(text string) string {
	if text == "" {
		return "-"
	}
	return text
}

// DeletingJSON writes the answer of the API as it was read.
func DeletingJSON(w io.Writer, deleting query.Deleting) error {
	return putJSON(w, deleting)
}

// Deleting writes one line for each app Packrat is deleting.
func Deleting(w io.Writer, deleting query.Deleting) error {
	var b strings.Builder
	for _, app := range deleting.Deleting {
		fmt.Fprintf(&b, "Deleting %s. Its data and files are gone in about a minute.\n", app)
	}
	return put(w, b.String())
}

// Statuses writes the status of each app, with a blank line between two apps.
func Statuses(w io.Writer, statuses []query.Status) error {
	for i, s := range statuses {
		if i > 0 {
			if err := put(w, "\n"); err != nil {
				return err
			}
		}
		if err := Status(w, s); err != nil {
			return err
		}
	}
	return nil
}

// StatusesJSON writes the answers of the API for several apps as one list.
func StatusesJSON(w io.Writer, statuses []query.Status) error {
	return putJSON(w, statuses)
}

// StatusJSON writes the answer of the API as it was read.
func StatusJSON(w io.Writer, s query.Status) error {
	return putJSON(w, s)
}

// AppsJSON writes the answer of the API as it was read.
func AppsJSON(w io.Writer, apps query.Apps) error {
	return putJSON(w, apps)
}

// Sending is false when nothing arrived within Fresh, or when a kept source stopped while another
// source sends. It decides the exit status of packrat status.
func Sending(s query.Status) bool {
	for _, signal := range s.Signals {
		if signal.Quiet {
			return false
		}
	}
	last := Last(s)
	return last != nil && s.Now.Sub(*last) <= Fresh
}

func serverSignals(s query.Status) int {
	n := 0
	for _, signal := range s.Signals {
		if signal.Signal != browser {
			n++
		}
	}
	return n
}

// Last is the newest time anything arrived for the app, or nil when nothing did.
func Last(s query.Status) *time.Time {
	last := s.LastDataAt
	for _, signal := range s.Signals {
		for _, source := range signal.Sources {
			if source.LastSeenAt != nil && (last == nil || source.LastSeenAt.After(*last)) {
				last = source.LastSeenAt
			}
		}
	}
	return last
}

// statusSummary counts a signal with a source as connected, whether or not that source has sent yet.
func statusSummary(s query.Status, connected int) string {
	last := Last(s)
	switch {
	case last == nil:
		return "No data has arrived for this app."
	case s.Now.Sub(*last) > Fresh:
		return "Nothing has arrived for " + span(s.Now.Sub(*last)) + "."
	case connected == 1:
		return fmt.Sprintf("1 of %d signals is connected.", serverSignals(s))
	default:
		return fmt.Sprintf("%d of %d signals are connected.", connected, serverSignals(s))
	}
}

func quiet(s query.Status, signal query.Signal) string {
	var keptName, keptAge string
	var others []string
	for _, source := range signal.Sources {
		switch {
		case source.Kept && keptName == "":
			keptName = source.Name
			keptAge = "has sent nothing"
			if source.LastSeenAt != nil {
				keptAge = "last sent " + Ago(s.Now.Sub(*source.LastSeenAt))
			}
		case !source.Kept:
			others = append(others, source.Name)
		}
	}
	return fmt.Sprintf("  %s come from %s, which %s. %s sends them now, and they are not kept.\n  Ask us to switch the source.",
		signalLabel(signal.Signal), keptName, keptAge, strings.Join(others, " and "))
}

func signalLabel(name string) string {
	if label, ok := signalLabels[name]; ok {
		return label
	}
	return name
}

func kept(source query.Source) string {
	if source.Kept {
		return "yes"
	}
	return "no"
}

func seen(s query.Status, signal query.Signal, source query.Source) string {
	if source.LastSeenAt == nil {
		return "no " + signal.Signal + " yet"
	}
	return Ago(s.Now.Sub(*source.LastSeenAt))
}

// Ago is how long ago, in the words status uses: "now", "4 minutes ago".
func Ago(age time.Duration) string {
	if age < exact {
		return "now"
	}
	return span(age) + " ago"
}

func span(age time.Duration) string {
	switch {
	case age < time.Hour:
		return count(int(age/time.Minute), "minute")
	case age < 48*time.Hour:
		return count(int(age/time.Hour), "hour")
	default:
		return count(int(age/(24*time.Hour)), "day")
	}
}

func count(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return fmt.Sprintf("%d %ss", n, unit)
}

func put(w io.Writer, text string) error {
	if _, err := io.WriteString(w, text); err != nil {
		return fmt.Errorf("writing the answer: %w", err)
	}
	return nil
}

func putJSON(w io.Writer, value any) error {
	doc, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding the answer: %w", err)
	}
	return put(w, string(doc)+"\n")
}
