// Command packrat is the CLI to interact with Packrat.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"runtime"
	"strings"
	"time"

	"github.com/packratlabs/packrat-cli/internal/auth"
	"github.com/packratlabs/packrat-cli/internal/detect"
	"github.com/packratlabs/packrat-cli/internal/host"
	"github.com/packratlabs/packrat-cli/internal/query"
	"github.com/packratlabs/packrat-cli/internal/rails"
	"github.com/packratlabs/packrat-cli/internal/report"
)

const (
	exitOK     = 0
	exitFailed = 1
	exitUsage  = 2
	// exitNotWatched is a repository Packrat does not verify: a hook lets it through, and the pane says to set it up.
	exitNotWatched = 3
)

const (
	pollEvery   = 3 * time.Second
	waitLimit   = 5 * time.Minute
	settleLimit = 15 * time.Second
	// recentFor is how old data may be on the first answer and still end a wait: setup starts the app and loads a
	// page before it waits, and the API moves a source's last_seen_at at most once a minute.
	recentFor = 2 * time.Minute
	httpLimit = 30 * time.Second
	// A query, or a draft whose every check's SQL runs before the answer, may take up to the query app's
	// 100 seconds; giving up sooner leaves it running there and saved when it finishes.
	queryLimit  = 2 * time.Minute
	updateLimit = 5 * time.Minute
)

// world is what a command reads from outside its arguments. Tests give their own.
type world struct {
	getenv func(string) string
	sleep  func(time.Duration)
	store  auth.Store
	stdin  io.Reader
	http   *http.Client
	// slow is http with the query app's time, for a request that runs SQL there (waiting).
	slow     *http.Client
	hostname func() (string, error)
	origin   func() string
	browse   func(string) error
	now      func() time.Time
	// heard collects what the API says about releases, for the notice after the command.
	heard      *query.Heard
	releases   query.Releases
	executable func() (string, error)
	// org is --org, which any command takes.
	org string
	// program runs another program and gives its output, and replace becomes it. Both are for claude.
	program  func(name string, args ...string) (string, error)
	replace  func(env []string, name string, args ...string) error
	readFile func(string) ([]byte, error)
	// terminal says whether a person is at the keyboard, and colour whether stdout takes colour.
	terminal bool
	// width is the terminal's width in columns, 0 when it is not known.
	width func() int
	// probe is what setup detect --host runs.
	probe  func() detect.Host
	colour bool
	// yes is setup's --yes: every question is answered yes without being asked.
	yes bool
	// hide stops the terminal echoing what is typed, for a secret, and gives back what turns it on again.
	hide func() func()
}

// orgName is the variable that names the org when there is no --org.
const orgName = "PACKRAT_ORG"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	w, err := newWorld()
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat: %v\n", err), exitFailed)
	}
	return runIn(w, args, stdout, stderr)
}

// newWorld is the real machine.
func newWorld() (world, error) {
	w := world{getenv: os.Getenv, sleep: time.Sleep, stdin: os.Stdin, http: &http.Client{Timeout: httpLimit}, slow: &http.Client{Timeout: queryLimit},
		hostname: os.Hostname, origin: gitOrigin, browse: browse, now: time.Now, heard: &query.Heard{},
		releases:   query.Releases{API: query.ReleasesAPI, Download: query.ReleasesDownload, HTTP: &http.Client{Timeout: updateLimit}},
		executable: os.Executable, program: runProgram, replace: becomeProgram, readFile: os.ReadFile,
		terminal: isTerminal(os.Stdin) && isTerminal(os.Stdout), width: terminalWidth, hide: hideTyping, colour: isTerminal(os.Stdout) && os.Getenv("NO_COLOR") == "",
		probe: host.Default().Probe}
	dir, err := auth.Dir(os.Getenv)
	if err != nil {
		return w, fmt.Errorf("finding where the sign-in is kept: %w", err)
	}
	w.store = auth.Store{Dir: dir}
	if runtime.GOOS == "darwin" {
		w.store.Secrets = auth.Keychain{}
	}
	return w, nil
}

func runIn(w world, args []string, stdout, stderr io.Writer) int {
	args, org, ok := takeOrg(args)
	if !ok {
		return say(stderr, "packrat: --org needs an org's public id, such as --org org_5k2m9x0qv7ha. Run packrat auth status to list yours.\n", exitUsage)
	}
	w.org = org
	code := dispatch(w, args, stdout, stderr)
	notify(w, args, stderr)
	return code
}

func dispatch(w world, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return say(stderr, topLevelHelp(), exitUsage)
	}
	if words, asked := helpAsked(args); asked {
		text, found := helpFor(words)
		if !found {
			return say(stderr, fmt.Sprintf("packrat: no help for %q. Run packrat help to see all commands.\n", strings.Join(words, " ")), exitUsage)
		}
		return say(stdout, text, exitOK)
	}
	switch args[0] {
	case "setup":
		return runSetup(w, args[1:], stdout, stderr)
	case "apps":
		return runApps(w, args[1:], stdout, stderr)
	case "status":
		return runStatus(w, args[1:], stdout, stderr)
	case "login":
		return runLogin(w, args[1:], stdout, stderr)
	case "logout":
		return runLogout(w, args[1:], stdout, stderr)
	case "auth":
		return runAuth(w, args[1:], stdout, stderr)
	case "sql":
		return runSQL(w, args[1:], stdout, stderr)
	case "pr":
		return runPR(w, args[1:], stdout, stderr)
	case "issues":
		return runIssues(w, args[1:], stdout, stderr)
	// watch is the name before 2026-10-17.
	case "check", "watch":
		return runCheck(w, args[1:], stdout, stderr)
	case "open":
		return runOpen(w, args[1:], stdout, stderr)
	case "update":
		return runUpdate(w, args[1:], stdout, stderr)
	case "feedback":
		return runFeedback(w, args[1:], stdout, stderr)
	case "keys":
		return runKeys(w, args[1:], stdout, stderr)
	case "queue":
		return runQueue(w, args[1:], stdout, stderr)
	case "settings":
		return runSettings(w, args[1:], stdout, stderr)
	case "org":
		return runOrg(w, args[1:], stdout, stderr)
	case "goals":
		return runGoals(w, args[1:], stdout, stderr)
	default:
		return say(stderr, fmt.Sprintf("packrat: %q is not a packrat command. Run packrat help to see all commands.\n", args[0]), exitUsage)
	}
}

func runApps(w world, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "delete" {
		return runAppsDelete(w, args[1:], stdout, stderr)
	}
	fs := flag.NewFlagSet("apps", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "")
	extra, err := parseInterleaved(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return say(stdout, topLevelHelp(), exitOK)
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat apps: %v\n", err), exitUsage)
	}
	if len(extra) > 0 {
		return say(stderr, "packrat apps: this command takes no arguments\n", exitUsage)
	}
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat apps: %v\n", err), exitUsage)
	}
	apps, err := client.Apps(context.Background())
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat apps: %v\n", err), exitFailed)
	}
	write := report.Apps
	if *asJSON {
		write = report.AppsJSON
	}
	if err := write(stdout, apps); err != nil {
		return say(stderr, fmt.Sprintf("packrat apps: %v\n", err), exitFailed)
	}
	return exitOK
}

const deleteUsage = "packrat apps delete: name one app, such as packrat apps delete shop/staging, or a service with --all-envs, such as packrat apps delete shop --all-envs\n"

// runAppsDelete deletes one app, or every environment of a service, after the person types its name back.
func runAppsDelete(w world, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("apps delete", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	allEnvs := fs.Bool("all-envs", false, "")
	yes := fs.Bool("yes", false, "")
	fs.BoolVar(yes, "y", false, "")
	force := fs.Bool("force", false, "")
	asJSON := fs.Bool("json", false, "")
	extra, err := parseInterleaved(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		text, _ := helpFor([]string{"apps", "delete"})
		return say(stdout, text, exitOK)
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat apps delete: %v\n", err), exitUsage)
	}
	if len(extra) != 1 || extra[0] == "" {
		return say(stderr, deleteUsage, exitUsage)
	}
	name := extra[0]
	service, env, named := strings.Cut(name, "/")
	switch {
	case *allEnvs && named:
		return say(stderr, fmt.Sprintf("packrat apps delete: --all-envs takes a service, not an app: packrat apps delete %s --all-envs\n", service), exitUsage)
	case !*allEnvs && (!named || service == "" || env == ""):
		return say(stderr, deleteUsage, exitUsage)
	}
	if !*yes {
		if !w.terminal {
			return say(stderr, fmt.Sprintf("packrat apps delete: nobody is at a terminal to confirm. To delete %s, pass --yes.\n", name), exitUsage)
		}
		what := name
		if *allEnvs {
			what = "every environment of " + name
		}
		if code := say(stdout, fmt.Sprintf("This deletes %s: its data, files, issues and checks. You can't undo it.\nType %s to confirm: ", what, name), exitOK); code != exitOK {
			return code
		}
		typed, _ := bufio.NewReader(w.stdin).ReadString('\n')
		if strings.TrimSpace(typed) != name {
			return say(stderr, "packrat apps delete: the name you typed doesn't match, so nothing was deleted.\n", exitFailed)
		}
	}
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat apps delete: %v\n", err), exitUsage)
	}
	deleting, err := client.DeleteApps(context.Background(), name, *allEnvs, *force)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat apps delete: %v\n", err), exitFailed)
	}
	write := report.Deleting
	if *asJSON {
		write = report.DeletingJSON
	}
	if err := write(stdout, deleting); err != nil {
		return say(stderr, fmt.Sprintf("packrat apps delete: %v\n", err), exitFailed)
	}
	return exitOK
}

func runStatus(w world, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	app := fs.String("app", "", "")
	wait := fs.Bool("wait", false, "")
	asJSON := fs.Bool("json", false, "")
	extra, err := parseInterleaved(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return say(stdout, topLevelHelp(), exitOK)
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat status: %v\n", err), exitUsage)
	}
	if len(extra) > 0 {
		return say(stderr, "packrat status: specify the app with --app SERVICE/ENV, not as an argument. Run packrat apps to list your apps.\n", exitUsage)
	}
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat status: %v\n", err), exitUsage)
	}
	var status query.Status
	switch {
	case *wait && *app == "":
		if !*asJSON {
			if code := say(stdout, "Waiting for data from your app. Start your app and load a page.\n\n", exitOK); code != exitOK {
				return code
			}
		}
		var name string
		if name, err = awaitApp(w, client); err == nil {
			status, err = client.Status(context.Background(), name)
		}
		if err == nil {
			status = settled(w, client, status)
		}
	case *wait:
		if !*asJSON {
			if code := say(stdout, fmt.Sprintf("Waiting for data from %s. Start your app and load a page.\n\n", *app), exitOK); code != exitOK {
				return code
			}
		}
		if status, err = awaitData(w, client, *app); err == nil {
			status = settled(w, client, status)
		}
	case *app == "":
		return statusOfEach(client, *asJSON, stdout, stderr)
	default:
		status, err = client.Status(context.Background(), *app)
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat status: %v\n", err), exitFailed)
	}
	write := report.Status
	if *asJSON {
		write = report.StatusJSON
	}
	if err := write(stdout, status); err != nil {
		return say(stderr, fmt.Sprintf("packrat status: %v\n", err), exitFailed)
	}
	if !report.Sending(status) {
		return exitFailed
	}
	return exitOK
}

// statusOfEach is packrat status with no app named: the status of every app the key opens, one
// after another. With --json, one app is its status document and several are a list of them.
func statusOfEach(client query.Client, asJSON bool, stdout, stderr io.Writer) int {
	names, err := appNames(client)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat status: %v\n", err), exitFailed)
	}
	statuses := make([]query.Status, 0, len(names))
	for _, name := range names {
		status, err := client.Status(context.Background(), name)
		if err != nil {
			return say(stderr, fmt.Sprintf("packrat status: asking for %s: %v\n", name, err), exitFailed)
		}
		statuses = append(statuses, status)
	}
	switch {
	case asJSON && len(statuses) == 1:
		err = report.StatusJSON(stdout, statuses[0])
	case asJSON:
		err = report.StatusesJSON(stdout, statuses)
	default:
		err = report.Statuses(stdout, statuses)
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat status: %v\n", err), exitFailed)
	}
	for _, status := range statuses {
		if !report.Sending(status) {
			return exitFailed
		}
	}
	return exitOK
}

var (
	errNoNewData = errors.New("no new data arrived within 5 minutes")
	errNoApps    = errors.New("no app has sent data yet. Run packrat status --wait, then start your app")
)

// appNames are the apps status reports when none is named: every app the key opens.
func appNames(client query.Client) ([]string, error) {
	apps, err := client.Apps(context.Background())
	if err != nil {
		return nil, fmt.Errorf("asking for your apps: %w", err)
	}
	if len(apps.Apps) == 0 {
		return nil, errNoApps
	}
	names := make([]string, len(apps.Apps))
	for i, app := range apps.Apps {
		names[i] = app.App
	}
	return names, nil
}

// awaitApp asks for the apps until one is new, or one of this checkout's has sent data since the first answer, and
// names it. On the first answer, data that arrived in the last recentFor counts as well. That is the app being set up, whichever name it reports under. A key from packrat login opens every
// org its person belongs to, so another app that is merely busy is not the answer: in a checkout, an app that was
// already there counts only when it is connected to the checkout's repository.
func awaitApp(w world, client query.Client) (string, error) {
	var first map[string]time.Time
	var known map[string]bool
	for waited := time.Duration(0); ; waited += pollEvery {
		apps, err := client.Apps(context.Background())
		if err != nil {
			return "", fmt.Errorf("asking for your apps: %w", err)
		}
		seen := make(map[string]time.Time, len(apps.Apps))
		for _, app := range apps.Apps {
			if app.LastDataAt != nil {
				seen[app.App] = *app.LastDataAt
			}
		}
		if waited == 0 {
			first, known = seen, make(map[string]bool, len(apps.Apps))
			for _, app := range apps.Apps {
				known[app.Org+"/"+app.App] = true
			}
			for _, app := range apps.Apps {
				here := client.Repo == "" || strings.EqualFold(app.Repository, client.Repo)
				fresh := app.LastDataAt != nil && apps.Now.Sub(*app.LastDataAt) < recentFor
				if fresh && (here || apps.Now.Sub(app.FirstSeenAt) < recentFor) {
					return app.App, nil
				}
			}
		} else {
			for _, app := range apps.Apps {
				here := client.Repo == "" || strings.EqualFold(app.Repository, client.Repo)
				if last, ok := seen[app.App]; ok && last.After(first[app.App]) && (here || !known[app.Org+"/"+app.App]) {
					return app.App, nil
				}
			}
		}
		if waited >= waitLimit {
			return "", errNoNewData
		}
		w.sleep(pollEvery)
	}
}

// awaitData asks until the sources of the app differ from the first answer, which is the proof
// that something arrived after the command started, unless the first answer shows data from the last recentFor. An app that is not there yet is an empty answer.
func awaitData(w world, client query.Client, app string) (query.Status, error) {
	var first []query.Signal
	for waited := time.Duration(0); ; waited += pollEvery {
		status, err := client.Status(context.Background(), app)
		var absent *query.NotFoundError
		if err != nil && !errors.As(err, &absent) {
			return query.Status{}, fmt.Errorf("asking for %s: %w", app, err)
		}
		switch {
		case waited == 0 && err == nil && recent(status):
			return status, nil
		case waited == 0:
			first = status.Signals
		case err == nil && !reflect.DeepEqual(first, status.Signals):
			return status, nil
		case waited >= waitLimit:
			return query.Status{}, errNoNewData
		}
		w.sleep(pollEvery)
	}
}

// recent is data that arrived within recentFor of the answer.
func recent(status query.Status) bool {
	for _, signal := range status.Signals {
		for _, source := range signal.Sources {
			if source.LastSeenAt != nil && status.Now.Sub(*source.LastSeenAt) < recentFor {
				return true
			}
		}
	}
	return false
}

// settled gives the signals that follow the first a little time to arrive: a log line from the app's boot comes
// before the first request's trace, and an answer taken between the two reads as tracing not working. It ends
// early once traces and logs both have a source.
func settled(w world, client query.Client, status query.Status) query.Status {
	for waited := time.Duration(0); waited < settleLimit && !reporting(status, "traces", "logs"); waited += pollEvery {
		w.sleep(pollEvery)
		next, err := client.Status(context.Background(), status.App.App)
		if err != nil {
			break
		}
		status = next
	}
	return status
}

func reporting(status query.Status, signals ...string) bool {
	sending := map[string]bool{}
	for _, signal := range status.Signals {
		sending[signal.Signal] = len(signal.Sources) > 0
	}
	for _, signal := range signals {
		if !sending[signal] {
			return false
		}
	}
	return true
}

// takeOrg takes --org ORG or --org=ORG out of args, wherever it is. ok is false for an --org with no ORG.
func takeOrg(args []string) (rest []string, org string, ok bool) {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--org":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return nil, "", false
			}
			org = args[i+1]
			i++
		case strings.HasPrefix(args[i], "--org="):
			org = strings.TrimPrefix(args[i], "--org=")
			if org == "" {
				return nil, "", false
			}
		default:
			rest = append(rest, args[i])
		}
	}
	return rest, org, true
}

// newClient asks the API with the key, naming the org (--org, then PACKRAT_ORG) and this checkout's
// repository, which is how the API picks one of the orgs a key from packrat login opens.
func newClient(w world) (query.Client, error) {
	key, err := query.Key(w.getenv, w.store)
	if err != nil {
		return query.Client{}, fmt.Errorf("finding the key: %w", err)
	}
	base := w.getenv("PACKRAT_QUERY_URL")
	if base == "" {
		base = query.DefaultURL
	}
	org := w.org
	if org == "" {
		org = strings.TrimSpace(w.getenv(orgName))
	}
	return query.Client{BaseURL: base, Key: key, Org: org, Repo: originRepo(w), HTTP: w.http, Version: version,
		Agent: query.Agent(w.getenv), Heard: w.heard, SetupRun: query.SetupRun(w.getenv)}, nil
}

// waiting is newClient for a request that runs SQL at Packrat before it answers.
func waiting(w world) (query.Client, error) {
	client, err := newClient(w)
	if err == nil && w.slow != nil {
		client.HTTP = w.slow
	}
	return client, err
}

// runSetup is the setup topic: detect and plan, which read a project before it sends anything.
func runSetup(w world, args []string, stdout, stderr io.Writer) int {
	switch {
	case len(args) > 0 && args[0] == "detect":
		return runDetect(w, args[1:], stdout, stderr)
	case len(args) > 0 && args[0] == "plan":
		return runPlan(w, args[1:], stdout, stderr)
	default:
		return runSetupSteps(w, args, stdout, stderr)
	}
}

func runPlan(w world, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("plan", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	app := fs.String("app", "", "")
	asJSON := fs.Bool("json", false, "")
	verbose := fs.Bool("verbose", false, "")
	fs.BoolVar(verbose, "v", false, "")
	paths, err := parseInterleaved(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return say(stdout, topLevelHelp(), exitOK)
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat setup plan: %v\n", err), exitUsage)
	}
	if len(paths) > 1 {
		return say(stderr, "packrat setup plan: specify at most one path\n", exitUsage)
	}
	path := "."
	if len(paths) == 1 {
		path = paths[0]
	}
	result, err := detect.Run(path, rails.DetectOptions())
	if errors.Is(err, detect.ErrNotDirectory) {
		return say(stderr, fmt.Sprintf("packrat setup plan: %v\n", err), exitUsage)
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat setup plan: %v\n", err), exitFailed)
	}
	if !report.Planned(result) {
		return say(stderr, fmt.Sprintf("packrat setup plan: %s\n", report.NoPlan), exitFailed)
	}
	var status *query.Status
	if *app != "" {
		client, err := newClient(w)
		if err != nil {
			return say(stderr, fmt.Sprintf("packrat setup plan: %v\n", err), exitUsage)
		}
		answer, err := client.Status(context.Background(), *app)
		if err != nil {
			return say(stderr, fmt.Sprintf("packrat setup plan: %v\n", err), exitFailed)
		}
		status = &answer
	}
	if *asJSON {
		err = report.PlanJSONFor(stdout, result, status)
	} else {
		err = report.PlanFor(stdout, result, status, *verbose)
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat setup plan: %v\n", err), exitFailed)
	}
	return exitOK
}

func runDetect(w world, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("detect", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "")
	probe := fs.Bool("host", false, "")
	verbose := fs.Bool("verbose", false, "")
	fs.BoolVar(verbose, "v", false, "")
	paths, err := parseInterleaved(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return say(stdout, topLevelHelp(), exitOK)
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat setup detect: %v\n", err), exitUsage)
	}
	if len(paths) > 1 {
		return say(stderr, "packrat setup detect: specify at most one path\n", exitUsage)
	}
	path := "."
	if len(paths) == 1 {
		path = paths[0]
	}
	opts := rails.DetectOptions()
	if *probe {
		opts.Host = w.probe
	}
	result, err := detect.Run(path, opts)
	if errors.Is(err, detect.ErrNotDirectory) {
		return say(stderr, fmt.Sprintf("packrat setup detect: %v\n", err), exitUsage)
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat setup detect: %v\n", err), exitFailed)
	}
	write := report.Text
	switch {
	case *asJSON:
		write = report.JSON
	case *verbose:
		write = report.Verbose
	}
	if err := write(stdout, result); err != nil {
		return say(stderr, fmt.Sprintf("packrat setup detect: %v\n", err), exitFailed)
	}
	return exitOK
}

// parseInterleaved accepts flags before and after the path. The flag package alone stops at the
// first argument that is not a flag.
func parseInterleaved(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, fmt.Errorf("parsing flags: %w", err)
		}
		if fs.NArg() == 0 {
			return positional, nil
		}
		positional = append(positional, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func say(w io.Writer, msg string, code int) int {
	if _, err := io.WriteString(w, msg); err != nil && code == exitOK {
		return exitFailed
	}
	return code
}
