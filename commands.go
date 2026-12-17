package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/packratlabs/packrat-cli/internal/auth"
	"github.com/packratlabs/packrat-cli/internal/query"
	"github.com/packratlabs/packrat-cli/internal/report"
)

const slowDown = 5 * time.Second

var (
	pullURL  = regexp.MustCompile(`github\.com/([^/\s]+/[^/\s]+)/pull/(\d+)`)
	pullNum  = regexp.MustCompile(`^#?(\d+)$`)
	issueURL = regexp.MustCompile(`^https://(?:[^/\s]+\.)?packrat\.sh/orgs/[^/\s]+/apps/([^/\s]+)/([^/\s?#]+)/issues/([A-Za-z0-9_]+-\d+)(?:[?#]|$)`)
	anyURL   = regexp.MustCompile(`https?://[^\s"'<>]+`)
	originRe = regexp.MustCompile(`github\.com[:/]([^/\s]+/[^/\s]+?)(\.git)?$`)
)

func runLogin(w world, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	noBrowser := fs.Bool("no-browser", false, "")
	if extra, err := parseInterleaved(fs, args); err != nil || len(extra) > 0 {
		return say(stderr, "packrat login: the only option is --no-browser\n", exitUsage)
	}
	site := siteClient(w, "")
	name, err := w.hostname()
	if err != nil || name == "" {
		name = "a machine"
	}
	ctx := context.Background()
	started, err := site.StartSignIn(ctx, name)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat login: %v\n", err), exitFailed)
	}
	msg := fmt.Sprintf("Open %s and enter the code %s\n", started.VerificationURI, started.UserCode)
	browser := !*noBrowser && strings.HasPrefix(started.Complete, strings.TrimRight(siteURL(w), "/")+"/")
	// A person at the keyboard says when the browser opens. The end of input is no answer, and opens nothing.
	if browser && w.terminal && !w.yes {
		if code := say(stdout, fmt.Sprintf("Your sign-in code is %s.\nPress Enter to open Packrat in your browser and sign in... ", started.UserCode), exitOK); code != exitOK {
			return code
		}
		_, err := bufio.NewReader(w.stdin).ReadString('\n')
		browser = err == nil
	}
	if browser && w.browse(started.Complete) == nil {
		msg = fmt.Sprintf("Opened your browser. If it did not open, go to:\n  %s\nConfirm that the page shows the code %s, then sign in.\n", started.Complete, started.UserCode)
	}
	if code := say(stdout, msg+"Waiting...\n", exitOK); code != exitOK {
		return code
	}
	token, err := awaitToken(w, site, started)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat login: %v\n", err), exitFailed)
	}
	if err := w.store.Save(auth.SignIn{Email: token.Email, Key: token.Key, Token: token.AccessToken}); err != nil {
		return say(stderr, fmt.Sprintf("packrat login: %v\n", err), exitFailed)
	}
	return say(stdout, fmt.Sprintf("Signed in as %s, in every org you belong to. Run packrat auth status to list them.\n", token.Email), exitOK)
}

func awaitToken(w world, site query.Client, started query.Started) (query.Token, error) {
	interval := time.Duration(started.Interval) * time.Second
	for waited := time.Duration(0); waited < time.Duration(started.ExpiresIn)*time.Second; waited += interval {
		w.sleep(interval)
		token, err := site.PollToken(context.Background(), started.DeviceCode)
		switch {
		case err == nil:
			return token, nil
		case errors.Is(err, query.ErrSlowDown):
			interval += slowDown
		case !errors.Is(err, query.ErrPending):
			return query.Token{}, fmt.Errorf("waiting for the browser: %w", err)
		}
	}
	return query.Token{}, query.ErrExpired
}

func runLogout(w world, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		return say(stderr, "packrat logout: this command takes no arguments\n", exitUsage)
	}
	signIn, err := w.store.Current()
	if errors.Is(err, auth.ErrNotSignedIn) {
		return say(stdout, "You're not signed in.\n", exitOK)
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat logout: %v\n", err), exitFailed)
	}
	if err := siteClient(w, signIn.Token).Revoke(context.Background()); err != nil && !errors.Is(err, query.ErrRefused) {
		return say(stderr, fmt.Sprintf("packrat logout: revoking the key: %v\n", err), exitFailed)
	}
	if err := w.store.Remove(); err != nil {
		return say(stderr, fmt.Sprintf("packrat logout: %v\n", err), exitFailed)
	}
	msg := fmt.Sprintf("Signed out %s. The key for this machine is revoked.\n", signIn.Email)
	if w.getenv(query.KeyName) != "" {
		msg += query.KeyName + " is still set, and commands still use it.\n"
	}
	return say(stdout, msg, exitOK)
}

func runAuth(w world, args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || args[0] != "status" {
		return say(stderr, "packrat auth: specify a command: status. Run packrat help auth for details.\n", exitUsage)
	}
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat auth status: %v\n", err), exitFailed)
	}
	who, err := siteClient(w, client.Key).WhoAmI(context.Background())
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat auth status: %v\n", err), exitFailed)
	}
	here, why := orgHere(w, client, who)
	if err := report.SignedIn(stdout, who, w.getenv(query.KeyName) != "", here, why); err != nil {
		return say(stderr, fmt.Sprintf("packrat auth status: %v\n", err), exitFailed)
	}
	return exitOK
}

// orgHere is the org that commands read in this directory, and why, or nothing when they must name one.
func orgHere(w world, client query.Client, who query.Who) (here, why string) {
	switch {
	case w.org != "":
		return w.org, "--org"
	case w.getenv(orgName) != "":
		return client.Org, orgName
	case len(who.Orgs) == 1:
		return who.Orgs[0].Org, "the only org the key opens"
	case client.Repo == "":
		return "", ""
	}
	apps, err := client.Apps(context.Background())
	if err != nil {
		return "", ""
	}
	orgs := map[string]bool{}
	for _, app := range apps.Apps {
		if strings.EqualFold(app.Repository, client.Repo) {
			orgs[app.Org] = true
			here = app.Org
		}
	}
	if len(orgs) != 1 {
		return "", ""
	}
	return here, "an app in it reads " + client.Repo + ", this checkout's origin"
}

func runSQL(w world, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("sql", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	app := fs.String("app", w.getenv("PACKRAT_APP"), "")
	file := fs.String("f", "", "")
	quiet := fs.Bool("quiet", false, "")
	scripts, err := parseInterleaved(fs, args)
	if err != nil || len(scripts) > 1 || (len(scripts) == 1 && *file != "") {
		return say(stderr, "packrat sql: specify one query, as an argument, with -f FILE, or on stdin\n", exitUsage)
	}
	var script []byte
	switch {
	case len(scripts) == 1:
		script = []byte(scripts[0])
	case *file != "":
		script, err = os.ReadFile(*file)
	default:
		script, err = io.ReadAll(w.stdin)
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat sql: reading the query: %v\n", err), exitUsage)
	}
	if len(bytes.TrimSpace(script)) == 0 {
		return say(stderr, "packrat sql: the query is empty\n", exitUsage)
	}
	client, err := waiting(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat sql: %v\n", err), exitUsage)
	}
	last, err := client.SQL(context.Background(), *app, string(script), stdout)
	if err != nil {
		return fail(stderr, "sql", "sql --app %s \"select 1\"", err)
	}
	var end struct {
		Type    string  `json:"type"`
		Rows    int     `json:"rows"`
		Seconds float64 `json:"seconds"`
		App     string  `json:"app"`
		Message string  `json:"message"`
	}
	if json.Unmarshal([]byte(last), &end) == nil {
		switch {
		case end.Type == "error":
			return say(stderr, "packrat sql: "+end.Message+"\n", exitFailed)
		case end.Type == "end" && !*quiet:
			return say(stderr, fmt.Sprintf("packrat sql: %d rows in %gs from %s\n", end.Rows, end.Seconds, end.App), exitOK)
		}
	}
	return exitOK
}

func runPR(w world, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pr", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	app := fs.String("app", w.getenv("PACKRAT_APP"), "")
	asJSON := fs.Bool("json", false, "")
	file := fs.String("file", "", "")
	dryRun := fs.Bool("dry-run", false, "")
	reason := fs.String("reason", "", "")
	all := fs.Bool("all", false, "")
	var change pullGoalChange
	fs.StringVar(&change.Measure, "measure", "", "")
	fs.StringVar(&change.Outcome, "outcome", "", "")
	words, err := parseInterleaved(fs, args)
	if err == nil && len(words) >= 1 && words[0] == "goal" {
		if len(words) != 3 {
			return say(stderr, "packrat pr goal: specify the pull request and a goal's key, or none: packrat pr goal 663 cb-search [--measure success] [--outcome TEXT] [--reason TEXT]\n", exitUsage)
		}
		change.Reason = *reason
		return moveToGoal(w, words[1], words[2], *app, change, *asJSON, stdout, stderr)
	}
	if err == nil && len(words) >= 1 && words[0] == "seen" {
		return markSeen(w, "pr", words[1:], *app, *all, *asJSON, stdout, stderr)
	}
	if err == nil && len(words) == 2 && words[0] == "checks" && words[1] == "setup" {
		return draftSetupChecks(w, stdout, stderr)
	}
	if err == nil && len(words) == 2 && words[0] == "checks" && words[1] == "draft" {
		return draftChecks(w, *file, stdout, stderr)
	}
	if err == nil && len(words) >= 2 && words[0] == "checks" && words[1] == "set" {
		return declareChecks(w, words[2:], *app, *file, *dryRun, *asJSON, stdout, stderr)
	}
	if err == nil && len(words) == 2 && (words[0] == "archive" || words[0] == "unarchive") {
		return archivePull(w, words[1], *app, words[0] == "archive", *reason, *asJSON, stdout, stderr)
	}
	if err != nil || len(words) != 2 || words[0] != "show" {
		return say(stderr, prUsage, exitUsage)
	}
	number, where, ok := pullRef(w, words[1], *app)
	if !ok {
		return say(stderr, fmt.Sprintf("packrat pr show: %q is not a pull request number or URL\n", words[1]), exitUsage)
	}
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat pr show: %v\n", err), exitUsage)
	}
	pull, err := client.Pull(context.Background(), number, where)
	if err != nil {
		return fail(stderr, "pr show", "pr show "+words[1]+" --app %s", err)
	}
	if *asJSON {
		err = report.PullJSON(stdout, pull)
	} else {
		err = report.Pull(stdout, pull, client.BaseURL, width(w))
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat pr show: %v\n", err), exitFailed)
	}
	return exitOK
}

func runIssues(w world, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("issues", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	app := fs.String("app", w.getenv("PACKRAT_APP"), "")
	asJSON := fs.Bool("json", false, "")
	var filter query.IssueFilter
	fs.StringVar(&filter.Status, "status", "", "")
	fs.StringVar(&filter.Kind, "kind", "", "")
	fs.StringVar(&filter.Sort, "sort", "priority", "")
	fs.StringVar(&filter.Period, "period", "", "")
	fs.IntVar(&filter.Limit, "limit", 0, "")
	var action query.IssueAction
	fs.StringVar(&action.Until, "until", "", "")
	fs.StringVar(&action.Reason, "reason", "", "")
	all := fs.Bool("all", false, "")
	words, err := parseInterleaved(fs, args)
	if err == nil && len(words) >= 1 && words[0] == "seen" {
		return markSeen(w, "issues", words[1:], *app, *all, *asJSON, stdout, stderr)
	}
	if err == nil && len(words) == 2 && words[0] == "show" {
		return showIssue(w, words[1], *app, *asJSON, stdout, stderr)
	}
	if err == nil && len(words) == 2 && (words[0] == "resolve" || words[0] == "archive" || words[0] == "reopen") {
		action.Do = words[0]
		return actOnIssue(w, words[1], *app, action, *asJSON, stdout, stderr)
	}
	if err == nil && len(words) >= 1 && words[0] == "priority" {
		if len(words) != 3 || (words[2] != "low" && words[2] != "high") {
			return say(stderr, "packrat issues priority: specify an issue ID and low or high, such as packrat issues priority SHOP-41 low\n", exitUsage)
		}
		action.Do, action.To = "priority", words[2]
		return actOnIssue(w, words[1], *app, action, *asJSON, stdout, stderr)
	}
	if err != nil || len(words) > 0 {
		return say(stderr, "packrat issues: specify only flags to list issues, or show, resolve, archive, reopen, priority or seen and an issue ID. Run packrat help issues for details.\n", exitUsage)
	}
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat issues: %v\n", err), exitUsage)
	}
	list, err := client.Issues(context.Background(), query.Where{App: *app, Repo: originRepo(w)}, filter)
	if err != nil {
		return fail(stderr, "issues", "issues --app %s", err)
	}
	if *asJSON {
		err = report.IssueListJSON(stdout, list)
	} else {
		err = report.IssueList(stdout, list, filter.Status, width(w))
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat issues: %v\n", err), exitFailed)
	}
	return exitOK
}

func showIssue(w world, id, app string, asJSON bool, stdout, stderr io.Writer) int {
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat issues show: %v\n", err), exitUsage)
	}
	issue, err := client.Issue(context.Background(), id, query.Where{App: app, Repo: originRepo(w)})
	if err != nil {
		return fail(stderr, "issues show", "issues show "+id+" --app %s", err)
	}
	if asJSON {
		err = report.IssueDetailJSON(stdout, issue)
	} else {
		err = report.IssueShow(stdout, issue, width(w))
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat issues show: %v\n", err), exitFailed)
	}
	return exitOK
}

func actOnIssue(w world, id, app string, action query.IssueAction, asJSON bool, stdout, stderr io.Writer) int {
	name := "issues " + action.Do
	if action.Until != "" && (action.Do != "archive" || (action.Until != "escalating" && action.Until != "forever")) {
		return say(stderr, "packrat "+name+": --until is escalating or forever, and only for packrat issues archive\n", exitUsage)
	}
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	issue, err := client.ActOnIssue(context.Background(), id, query.Where{App: app, Repo: originRepo(w)}, action)
	if err != nil {
		return fail(stderr, name, name+" "+id+" --app %s", err)
	}
	switch {
	case asJSON:
		err = report.IssueJSON(stdout, issue)
	case action.Do == "priority":
		err = report.IssuePrioritised(stdout, issue, action.To)
	default:
		err = report.IssueActed(stdout, issue)
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	return exitOK
}

// markSeen marks one pull request or issue seen by the person whose key asks, as opening it in the Claude Code pane
// does, or with all every one of the app.
func markSeen(w world, command string, refs []string, app string, all, asJSON bool, stdout, stderr io.Writer) int {
	name := command + " seen"
	if all == (len(refs) == 1) || len(refs) > 1 {
		return say(stderr, "packrat "+name+": specify one "+map[string]string{"pr": "pull request", "issues": "issue ID"}[command]+" or --all\n", exitUsage)
	}
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	ctx := context.Background()
	where := query.Where{App: app, Repo: originRepo(w)}
	var line string
	var answer any
	switch {
	case all:
		kind := map[string]string{"pr": "pulls", "issues": "issues"}[command]
		seen, err := client.SeenAll(ctx, kind, where)
		if err != nil {
			return fail(stderr, name, name+" --all --app %s", err)
		}
		noun := map[string]string{"pr": "pull request", "issues": "issue"}[command]
		if seen.Seen != 1 {
			noun += "s"
		}
		answer, line = seen, fmt.Sprintf("Marked %d %s in %s seen.", seen.Seen, noun, seen.App)
	case command == "pr":
		number, pullWhere, ok := pullRef(w, refs[0], app)
		if !ok {
			return say(stderr, fmt.Sprintf("packrat %s: %q is not a pull request number or URL\n", name, refs[0]), exitUsage)
		}
		pull, err := client.SeenPull(ctx, number, pullWhere)
		if err != nil {
			return fail(stderr, name, name+" "+refs[0]+" --app %s", err)
		}
		answer, line = pull, fmt.Sprintf("Marked #%d in %s seen.", pull.Pull, pull.App)
	default:
		issue, err := client.SeenIssue(ctx, refs[0], where)
		if err != nil {
			return fail(stderr, name, name+" "+refs[0]+" --app %s", err)
		}
		answer, line = issue, "Marked "+issue.ID+" seen."
	}
	if asJSON {
		err = report.SeenJSON(stdout, answer)
	} else {
		_, err = fmt.Fprintln(stdout, line)
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	return exitOK
}

func archivePull(w world, ref, app string, archived bool, reason string, asJSON bool, stdout, stderr io.Writer) int {
	name := "pr archive"
	if !archived {
		name = "pr unarchive"
	}
	number, where, ok := pullRef(w, ref, app)
	if !ok {
		return say(stderr, fmt.Sprintf("packrat %s: %q is not a pull request number or URL\n", name, ref), exitUsage)
	}
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	pull, err := client.ArchivePull(context.Background(), number, where, archived, reason)
	if err != nil {
		return fail(stderr, name, name+" "+ref+" --app %s", err)
	}
	if asJSON {
		err = report.PullJSON(stdout, pull)
	} else {
		err = report.PullArchived(stdout, pull)
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	return exitOK
}

// declareChecks sends the checks drafted in file for a pull request, or, with dryRun and no pull request,
// has the API validate the draft. A repository Packrat does not verify exits exitNotWatched, so a hook can
// let the pull request through.
func declareChecks(w world, words []string, app, file string, dryRun, asJSON bool, stdout, stderr io.Writer) int {
	const name = "pr checks set"
	if len(words) > 1 || file == "" || (len(words) == 0 && !dryRun) {
		return say(stderr, "packrat "+name+": specify the pull request and --file: packrat pr checks set NUMBER|URL --file checks.json (or --dry-run with no pull request)\n", exitUsage)
	}
	number, where := 0, query.Where{App: app, Repo: originRepo(w)}
	if len(words) == 1 {
		var ok bool
		if number, where, ok = pullRef(w, words[0], app); !ok {
			return say(stderr, fmt.Sprintf("packrat %s: %q is not a pull request number or URL\n", name, words[0]), exitUsage)
		}
	}
	var draft []byte
	var err error
	if file == "-" {
		draft, err = io.ReadAll(w.stdin)
	} else {
		draft, err = os.ReadFile(file) // #nosec G304 -- the file the user named
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: reading %s: %v\n", name, file, err), exitUsage)
	}
	client, err := waiting(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	declared, err := client.Declare(context.Background(), number, where, draft, dryRun)
	var notWatched *query.NotWatchedError
	if errors.As(err, &notWatched) {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, notWatched), exitNotWatched)
	}
	var late net.Error
	if errors.As(err, &late) && late.Timeout() && number > 0 {
		return say(stderr, fmt.Sprintf("packrat %s: Packrat did not answer in time, and may still have saved the checks. Run packrat pr show %d to see them before you send them again.\n", name, number), exitFailed)
	}
	if err != nil {
		return fail(stderr, name, name+" --app %s", err)
	}
	if asJSON {
		err = report.DeclarationJSON(stdout, declared)
	} else {
		err = report.Declaration(stdout, declared, width(w))
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	return exitOK
}

// setupDraft is the draft of the pull request that adds Packrat to an app: the app reaches Packrat after the deploy.
// It is fixed, because that pull request changes nothing else that production could show. Page views are read from
// packrat_logs, not packrat_replay_events, because a new app has no compacted hour and only the raw macros answer.
const setupDraft = `[
  { "title": "Packrat receives request traces",
    "claim": "After the deploy, Packrat receives at least one request trace from the app.",
    "sql": "SELECT count(*) AS seen FROM packrat_spans(since := getvariable('deployed_at'), until := getvariable('until')) WHERE parent_span_id IS NULL AND scope_name <> 'packrat.browser'",
    "pass_when": "seen >= 1",
    "window": "1d" },
  { "title": "Packrat receives log lines",
    "claim": "After the deploy, Packrat receives at least one log line from the app.",
    "sql": "SELECT count(*) AS seen FROM packrat_logs(since := getvariable('deployed_at'), until := getvariable('until')) WHERE scope_name <> 'packrat.browser'",
    "pass_when": "seen >= 1",
    "window": "1d" },
  { "title": "Packrat receives page views",
    "claim": "After the deploy, Packrat receives at least one page view from a visitor's browser.",
    "sql": "SELECT count(*) AS seen FROM packrat_logs(since := getvariable('deployed_at'), until := getvariable('until')) WHERE scope_name = 'packrat.browser' AND json_extract_string(log_attributes, '$.\"replay.kind\"') = 'page'",
    "pass_when": "seen >= 1",
    "window": "1d" }
]
`

// draftSetupChecks writes setupDraft as the draft of the branch it runs in, where the plugin's hook reads it.
func draftSetupChecks(w world, stdout, stderr io.Writer) int {
	const name = "pr checks setup"
	draft, err := writeDraft(w, []byte(setupDraft))
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	return say(stdout, "Wrote the setup checks to "+draft+"\nOpen the pull request with gh pr create. The Packrat plugin declares them once it has a number.\n", exitOK)
}

// draftChecks keeps the checks in file as the draft of the branch it runs in. The draft lives in the repository's
// .git directory, which a session in a worktree cannot write with its file tools, so the CLI writes it.
func draftChecks(w world, file string, stdout, stderr io.Writer) int {
	const name = "pr checks draft"
	var text []byte
	var err error
	switch file {
	case "":
		return say(stderr, "packrat "+name+": specify --file: packrat pr checks draft --file checks.json (- reads stdin)\n", exitUsage)
	case "-":
		text, err = io.ReadAll(w.stdin)
	default:
		text, err = os.ReadFile(file) // #nosec G304 -- the file the user named
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: reading %s: %v\n", name, file, err), exitUsage)
	}
	if !json.Valid(text) {
		return say(stderr, fmt.Sprintf("packrat %s: %s is not JSON. A draft is a list of checks, or {\"none\": \"why\"}.\n", name, file), exitUsage)
	}
	draft, err := writeDraft(w, text)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	return say(stdout, "Wrote the draft to "+draft+"\nValidate it with packrat pr checks set --dry-run --file "+draft+"\n", exitOK)
}

// writeDraft writes text as the checks draft of the branch it runs in, where the plugin's hook reads it.
func writeDraft(w world, text []byte) (string, error) {
	if w.program == nil {
		return "", errors.New("run it in a git checkout, on the branch of the pull request")
	}
	common, err := w.program("git", "rev-parse", "--path-format=absolute", "--git-common-dir")
	branch, branchErr := w.program("git", "branch", "--show-current")
	common, branch = strings.TrimSpace(common), strings.TrimSpace(branch)
	if err != nil || branchErr != nil || common == "" || branch == "" {
		return "", errors.New("run it in a git checkout, on the branch of the pull request")
	}
	drafts := filepath.Join(common, "packrat", "checks")
	draft := filepath.Join(drafts, branch+".json")
	if !strings.HasPrefix(draft, drafts+string(filepath.Separator)) {
		return "", fmt.Errorf("the branch %q does not name a draft inside %s", branch, drafts)
	}
	if err := os.MkdirAll(filepath.Dir(draft), 0o750); err != nil {
		return "", fmt.Errorf("making %s: %w", filepath.Dir(draft), err)
	}
	if err := os.WriteFile(draft, text, 0o600); err != nil { // #nosec G703 -- inside .git/packrat/checks, checked above
		return "", fmt.Errorf("writing %s: %w", draft, err)
	}
	return draft, nil
}

const prUsage = "packrat pr: specify a command: show NUMBER|URL, goal, archive, unarchive, seen, checks draft, checks set or checks setup. Run packrat help pr for details.\n"

func askCheck(w world, client query.Client, where query.Where, ask query.Ask, name, usage string, stdout, stderr io.Writer) int {
	text, err := io.ReadAll(w.stdin)
	if err != nil || len(bytes.TrimSpace(text)) == 0 {
		return say(stderr, "packrat "+name+": provide the check on stdin as JSON: {\"title\", \"claim\", \"sql\", \"pass_when\", \"fail_when\", \"min_seen\", \"window\", \"at_end\"}\n", exitUsage)
	}
	ask.JSON = string(text)
	check, err := client.Check(context.Background(), where, ask)
	if err == nil {
		err = report.CheckJSON(stdout, check)
	}
	if err != nil {
		return fail(stderr, name, usage, err)
	}
	if check.Warning != "" {
		return say(stderr, fmt.Sprintf("packrat %s: warning: %s\n", name, check.Warning), exitOK)
	}
	return exitOK
}

func runCheck(w world, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return say(stderr, checkUsage, exitUsage)
	}
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	app := fs.String("app", w.getenv("PACKRAT_APP"), "")
	pull := fs.Int("pull", 0, "")
	reportID := fs.String("report", "", "")
	asJSON := fs.Bool("json", false, "")
	var change replacement
	fs.StringVar(&change.Reason, "reason", "", "")
	fs.StringVar(&change.Title, "title", "", "")
	fs.StringVar(&change.Claim, "claim", "", "")
	fs.StringVar(&change.SQL, "sql", "", "")
	fs.StringVar(&change.FailWhen, "fail-when", "", "")
	fs.IntVar(&change.MinSeen, "min-seen", 0, "")
	fs.StringVar(&change.Lookback, "lookback", "", "")
	fs.StringVar(&change.PassWhen, "pass-when", "", "")
	fs.StringVar(&change.Window, "window", "", "")
	fs.StringVar(&change.AtEnd, "at-end", "", "")
	words, err := parseInterleaved(fs, args[1:])
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat check: %v\n", err), exitUsage)
	}
	client, err := waiting(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat check: %v\n", err), exitUsage)
	}
	switch {
	case args[0] == "add" && len(words) == 0:
		where := query.Where{App: *app}
		if *pull > 0 {
			_, where, _ = pullRef(w, strconv.Itoa(*pull), *app)
		}
		return askCheck(w, client, where, query.Ask{Pull: *pull, Report: *reportID}, "check add", "check add --app %s", stdout, stderr)
	case args[0] == "list" && len(words) == 0:
		checks, err := client.Checks(context.Background(), query.Where{App: *app}, *pull)
		if err == nil {
			if *asJSON {
				err = report.ChecksJSON(stdout, checks)
			} else {
				err = report.Checks(stdout, checks, width(w))
			}
		}
		if err != nil {
			return fail(stderr, "check list", "check list --app %s", err)
		}
		return exitOK
	case args[0] == "show" && len(words) == 1:
		check, err := client.ReadCheck(context.Background(), words[0])
		if err == nil {
			if *asJSON {
				err = report.CheckJSON(stdout, check)
			} else {
				err = report.Check(stdout, check, width(w))
			}
		}
		if err != nil {
			return say(stderr, fmt.Sprintf("packrat check show: %v\n", err), exitFailed)
		}
		return exitOK
	case args[0] == "replace" && len(words) == 1:
		return replaceCheck(w, client, words[0], change, *asJSON, stdout, stderr)
	case args[0] == "excuse" && len(words) == 1:
		return excuseCheck(client, words[0], change.Reason, *asJSON, stdout, stderr)
	case args[0] == "close" && len(words) == 1:
		check, err := client.CloseCheck(context.Background(), words[0])
		if err == nil {
			err = report.CheckJSON(stdout, check)
		}
		if err != nil {
			return say(stderr, fmt.Sprintf("packrat check close: %v\n", err), exitFailed)
		}
		return exitOK
	default:
		return say(stderr, checkUsage, exitUsage)
	}
}

const checkUsage = "packrat check: specify a command: add, list, show, replace, excuse or close. Run packrat help check for details.\n"

// replacement is what packrat check replace sends: a reason, and only the fields given, so the rest keep the old check's.
type replacement struct {
	Reason   string `json:"reason"`
	Title    string `json:"title,omitempty"`
	Claim    string `json:"claim,omitempty"`
	SQL      string `json:"sql,omitempty"`
	FailWhen string `json:"fail_when,omitempty"`
	PassWhen string `json:"pass_when,omitempty"`
	MinSeen  int    `json:"min_seen,omitempty"`
	Lookback string `json:"lookback,omitempty"`
	Window   string `json:"window,omitempty"`
	AtEnd    string `json:"at_end,omitempty"`
}

func replaceCheck(w world, client query.Client, id string, change replacement, asJSON bool, stdout, stderr io.Writer) int {
	if strings.TrimSpace(change.Reason) == "" {
		return say(stderr, "packrat check replace: give --reason: what the check measured wrongly, in one plain sentence\n", exitUsage)
	}
	if change.SQL == "-" {
		sql, err := io.ReadAll(w.stdin)
		if err != nil {
			return say(stderr, fmt.Sprintf("packrat check replace: reading the SQL: %v\n", err), exitFailed)
		}
		change.SQL = strings.TrimSpace(string(sql))
	}
	fields, err := json.Marshal(change)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat check replace: %v\n", err), exitFailed)
	}
	check, err := client.ReplaceCheck(context.Background(), id, string(fields))
	if err == nil {
		if asJSON {
			err = report.CheckJSON(stdout, check)
		} else {
			err = report.Check(stdout, check, width(w))
		}
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat check replace: %v\n", err), exitFailed)
	}
	return exitOK
}

func excuseCheck(client query.Client, id, reason string, asJSON bool, stdout, stderr io.Writer) int {
	if strings.TrimSpace(reason) == "" {
		return say(stderr, "packrat check excuse: give --reason: what the check's target assumed, with the numbers\n", exitUsage)
	}
	check, err := client.ExcuseCheck(context.Background(), id, reason)
	if err == nil {
		if asJSON {
			err = report.CheckJSON(stdout, check)
		} else {
			err = report.Excused(stdout, check)
		}
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat check excuse: %v\n", err), exitFailed)
	}
	return exitOK
}

// width is the terminal's, from COLUMNS, which shells set; 100 where nothing says.
func width(w world) int {
	if columns, err := strconv.Atoi(w.getenv("COLUMNS")); err == nil && columns >= 40 {
		return columns
	}
	return 100
}

func runOpen(w world, args []string, stdout, stderr io.Writer) int {
	address := anyURL.FindString(strings.Join(args, " "))
	if address == "" {
		return say(stderr, "packrat open: specify a Packrat URL, or a pasted line that contains one\n", exitUsage)
	}
	if pullURL.MatchString(address) {
		return runPR(w, []string{"show", address}, stdout, stderr)
	}
	if found := issueURL.FindStringSubmatch(address); found != nil {
		return showIssue(w, found[3], found[1]+"/"+found[2], false, stdout, stderr)
	}
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat open: %v\n", err), exitUsage)
	}
	body, _, err := client.Page(context.Background(), address, client.BaseURL, siteURL(w))
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat open: %v\n", err), exitFailed)
	}
	if _, err := stdout.Write(body); err != nil {
		return say(stderr, fmt.Sprintf("packrat open: %v\n", err), exitFailed)
	}
	return exitOK
}

// fail says why a command that asked Packrat failed. A request that needed an app is said the way
// heroku says it: what is missing and which apps there are, then the command again with --app.
func fail(stderr io.Writer, name, usage string, err error) int {
	var noApp *query.AppRequiredError
	if errors.As(err, &noApp) {
		return say(stderr, fmt.Sprintf("Error: %v\nUSAGE: packrat "+usage+"\n", noApp, "<app-name>"), exitUsage)
	}
	var notWatched *query.NotWatchedError
	if errors.As(err, &notWatched) {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, notWatched), exitNotWatched)
	}
	return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
}

// pullRef reads a pull request's URL or number. The app is --app, else the repository of the URL,
// else the repository of this checkout's origin remote.
func pullRef(w world, ref, app string) (int, query.Where, bool) {
	var repo, digits string
	if found := pullURL.FindStringSubmatch(ref); found != nil {
		repo, digits = found[1], found[2]
	} else if found := pullNum.FindStringSubmatch(ref); found != nil {
		digits, repo = found[1], originRepo(w)
	} else {
		return 0, query.Where{}, false
	}
	number, err := strconv.Atoi(digits)
	if err != nil {
		return 0, query.Where{}, false
	}
	return number, query.Where{App: app, Repo: repo}, true
}

// originRepo is the GitHub owner/name of this checkout's origin remote, or empty.
func originRepo(w world) string {
	if w.origin == nil {
		return ""
	}
	if found := originRe.FindStringSubmatch(strings.TrimSpace(w.origin())); found != nil {
		return found[1]
	}
	return ""
}

func siteURL(w world) string {
	if base := w.getenv("PACKRAT_URL"); base != "" {
		return base
	}
	return query.DefaultSiteURL
}

func siteClient(w world, key string) query.Client {
	return query.Client{BaseURL: siteURL(w), Key: key, HTTP: w.http, Version: version, Agent: query.Agent(w.getenv), Heard: w.heard,
		SetupRun: query.SetupRun(w.getenv)}
}

func gitOrigin() string {
	ctx, cancel := context.WithTimeout(context.Background(), httpLimit)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "remote", "get-url", "origin").Output()
	if err != nil {
		return ""
	}
	return string(out)
}

// browse opens the sign-in page in the person's browser.
func browse(address string) error {
	ctx, cancel := context.WithTimeout(context.Background(), httpLimit)
	defer cancel()
	var command *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		command = exec.CommandContext(ctx, "open", address) // #nosec G204 -- the sign-in page the API named
	case "windows":
		command = exec.CommandContext(ctx, "rundll32", "url.dll,FileProtocolHandler", address) // #nosec G204 -- as above
	default:
		command = exec.CommandContext(ctx, "xdg-open", address) // #nosec G204 -- as above
	}
	if err := command.Run(); err != nil {
		return fmt.Errorf("opening a browser: %w", err)
	}
	return nil
}
