package query

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Where names the app a request is about: by its name, or by the GitHub repository it is connected
// to. Both empty lets the API pick the org's only app.
type Where struct {
	App  string
	Repo string
}

func (w Where) values() url.Values {
	values := url.Values{}
	switch {
	case w.App != "":
		values.Set("app", w.App)
	case w.Repo != "":
		values.Set("repo", w.Repo)
	}
	return values
}

// Deploy is one version the app started running, and the analyst's verdict on it.
type Deploy struct {
	ID         string     `json:"id"`
	Version    string     `json:"version"`
	DeployedAt time.Time  `json:"deployed_at"`
	Pull       int        `json:"pull"`
	Title      string     `json:"title"`
	Verdict    string     `json:"verdict"`
	JudgedAt   *time.Time `json:"judged_at"`
	Intent     string     `json:"intent"`
	Evidence   string     `json:"evidence"`
	NextStep   string     `json:"next_step"`
	FollowUp   string     `json:"follow_up"`
	Report     string     `json:"report"`
	Look       string     `json:"look"`
}

// Check is a thing the analyst is due to verify.
type Check struct {
	ID       string     `json:"id"`
	What     string     `json:"what"`
	DueAt    time.Time  `json:"due_at"`
	RunsAt   *time.Time `json:"runs_at,omitempty"`
	Pull     int        `json:"pull,omitempty"`
	Asked    bool       `json:"asked"`
	OpenedAt time.Time  `json:"opened_at"`
	ClosedAt *time.Time `json:"closed_at"`
	Outcome  string     `json:"outcome"`
	Title    string     `json:"title"`
	Source   string     `json:"source"`
	Result   string     `json:"result"`
	Accepted string     `json:"accepted"`
	Runs     []Run      `json:"runs"`
	// A rule check runs every five minutes until its window ends (DueAt); Seen is from its latest run.
	Kind         string     `json:"kind,omitempty"`
	SQL          string     `json:"sql,omitempty"`
	PassWhen     string     `json:"pass_when,omitempty"`
	FailWhen     string     `json:"fail_when,omitempty"`
	MinSeen      int64      `json:"min_seen,omitempty"`
	AtEnd        string     `json:"at_end,omitempty"`
	WindowEndsAt *time.Time `json:"window_ends_at,omitempty"`
	Seen         *int64     `json:"seen,omitempty"`
	Review       string     `json:"review,omitempty"`
	// State is where the issue a check belongs to stands by it: Failing, Passing or No data.
	State string `json:"state,omitempty"`
	// Warning is set by check add when the check already passes before now, so passing would prove nothing.
	Warning string `json:"warning,omitempty"`
	// New is whether its result arrived since the person whose key asks last opened its pull request.
	New *bool `json:"new,omitempty"`
	// An AI-detected issue's check is never edited: Replaces and ReplacedBy link it to the checks before and after it.
	Issue      string `json:"issue,omitempty"`
	Replaces   string `json:"replaces,omitempty"`
	ReplacedBy string `json:"replaced_by,omitempty"`
	// Verdict is the pull request's after check excuse.
	Verdict string `json:"verdict,omitempty"`
}

// Run is one time the analyst verified a check.
type Run struct {
	At       time.Time `json:"at"`
	Result   string    `json:"result"`
	Evidence string    `json:"evidence"`
}

// Pull is the answer of GET /pulls/:number.
type Pull struct {
	App   string `json:"app"`
	Org   string `json:"org"`
	Pull  int    `json:"pull"`
	State string `json:"state"`
	// ArchiveReason is why a member archived its verification, if they said.
	ArchiveReason string `json:"archive_reason,omitempty"`
	// None is why the pull request declared no checks, when it said so.
	None       string     `json:"none,omitempty"`
	Analysed   bool       `json:"analysed"`
	Repository string     `json:"repository"`
	Deploys    []Deploy   `json:"deploys"`
	Checks     []Check    `json:"checks"`
	Declared   []Declared `json:"declared"`
	// Dropped are checks the coding agent could not make run, sent so they are seen; they never run.
	Dropped []Declared `json:"dropped"`
	// Settled is a pull request that did not work with nothing it opened still open.
	Settled bool        `json:"settled"`
	Issues  []IssueLink `json:"issues"`
	// Unread is whether it changed since the person whose key asks last opened it; absent for an org's key.
	Unread *bool `json:"unread,omitempty"`
	// Queue is what an agent did with it once it failed; absent until one claims it.
	Queue *Taken `json:"queue,omitempty"`
	// Goal is the key of the goal it counts toward, GoalMeasure the measure it moves, and Outcome what it said it would do.
	Goal          *string `json:"goal"`
	GoalName      *string `json:"goal_name"`
	GoalMeasure   *string `json:"goal_measure"`
	Outcome       *string `json:"outcome"`
	OutcomeResult *string `json:"outcome_result"`
	OutcomeNote   *string `json:"outcome_note"`
}

// Taken is a failed pull request an agent claimed from the queue, and how the agent ended it.
type Taken struct {
	TakenAt time.Time  `json:"taken_at"`
	EndedAt *time.Time `json:"ended_at"`
	Ending  string     `json:"ending"`
	Note    string     `json:"note"`
	Fix     string     `json:"fix"`
}

// IssueLink is an issue a pull request opened, found already open, or fixes (Link). FixedBy is the
// pull request that fixed one it opened or found, Check the check that opened it, and From the
// pull request that opened one it fixes.
type IssueLink struct {
	ID      string `json:"id"`
	Link    string `json:"link"`
	Status  string `json:"status"`
	FixedBy int    `json:"fixed_by,omitempty"`
	Check   string `json:"check,omitempty"`
	From    int    `json:"from,omitempty"`
}

// Declared is a check a pull request declared, waiting for the deploy that ships it. Window is how
// long after that deploy it stays open, such as "1h". Dropped is why the coding agent gave up on it.
type Declared struct {
	Title   string `json:"title"`
	Claim   string `json:"claim"`
	Window  string `json:"window"`
	Dropped string `json:"dropped,omitempty"`
	Check   string `json:"check,omitempty"`
}

// Declaration is the answer of PUT /pulls/:number/checks. Pull is 0 on a dry run, and None is why a
// pull request declared no checks.
type Declaration struct {
	App    string     `json:"app"`
	Pull   int        `json:"pull"`
	DryRun bool       `json:"dry_run"`
	None   string     `json:"none,omitempty"`
	Checks []Declared `json:"checks"`
	// Warnings name checks that already pass before the deploy, so passing would prove nothing.
	Warnings []string `json:"warnings,omitempty"`
	// Goal is the goal the draft named, and whether its measure can be read.
	Goal *DeclaredGoal `json:"goal,omitempty"`
}

// DeclaredGoal is the goal a checks draft names. Add says what to instrument when its measure can't be read.
type DeclaredGoal struct {
	Goal     string  `json:"goal"`
	Name     string  `json:"name"`
	Measure  *string `json:"measure"`
	Outcome  *string `json:"outcome"`
	Readable bool    `json:"readable"`
	Add      *string `json:"add"`
}

// Declare sends the checks a pull request ships with, which replace the ones it declared before. A dry
// run with number 0 validates a draft before the pull request has a number, and keeps nothing.
func (c Client) Declare(ctx context.Context, number int, where Where, draft []byte, dryRun bool) (Declaration, error) {
	path := "/pulls/checks"
	if number > 0 {
		path = "/pulls/" + strconv.Itoa(number) + "/checks"
	}
	values := where.values()
	if dryRun {
		values.Set("dry_run", "1")
	}
	var declared Declaration
	body, err := c.send(ctx, "PUT", path+query(values), "text/plain", "application/json", strings.NewReader(string(draft)))
	if err != nil {
		return Declaration{}, err
	}
	if err := decode(c.BaseURL, body, &declared); err != nil {
		return Declaration{}, err
	}
	if declared.Checks == nil {
		declared.Checks = []Declared{}
	}
	return declared, nil
}

// Checks is the answer of GET /checks.
type Checks struct {
	App    string  `json:"app"`
	Checks []Check `json:"checks"`
}

// Pull is how pull request number went in production.
func (c Client) Pull(ctx context.Context, number int, where Where) (Pull, error) {
	var pull Pull
	if err := c.get(ctx, "/pulls/"+strconv.Itoa(number)+query(where.values()), &pull); err != nil {
		return Pull{}, err
	}
	if pull.Deploys == nil {
		pull.Deploys = []Deploy{}
	}
	if pull.Checks == nil {
		pull.Checks = []Check{}
	}
	if pull.Declared == nil {
		pull.Declared = []Declared{}
	}
	return pull, nil
}

// ArchivePull archives a pending verification and cancels its open checks; with archived false it moves the
// verification back and opens them again.
func (c Client) ArchivePull(ctx context.Context, number int, where Where, archived bool, reason string) (Pull, error) {
	method := http.MethodPatch
	if !archived {
		method = http.MethodDelete
	}
	body, err := c.act(ctx, method, "/pulls/"+strconv.Itoa(number)+"/archive"+query(where.values()), reason)
	if err != nil {
		return Pull{}, err
	}
	var pull Pull
	return pull, decode(c.BaseURL, body, &pull)
}

// SeenPull marks a pull request's verification seen by the person whose key asks.
func (c Client) SeenPull(ctx context.Context, number int, where Where) (Pull, error) {
	body, err := c.act(ctx, http.MethodPut, "/pulls/"+strconv.Itoa(number)+"/seen"+query(where.values()), "")
	if err != nil {
		return Pull{}, err
	}
	var pull Pull
	return pull, decode(c.BaseURL, body, &pull)
}

// Seen is the answer of PUT /pulls/seen and PUT /issues/seen: how many rows of App were marked.
type Seen struct {
	App  string `json:"app"`
	Seen int    `json:"seen"`
}

// SeenAll marks every pull request ("pulls") or every changed issue ("issues") of the app seen.
func (c Client) SeenAll(ctx context.Context, kind string, where Where) (Seen, error) {
	if kind != "pulls" && kind != "issues" {
		return Seen{}, fmt.Errorf("%q is not pulls or issues", kind)
	}
	body, err := c.act(ctx, http.MethodPut, "/"+kind+"/seen"+query(where.values()), "")
	if err != nil {
		return Seen{}, err
	}
	var seen Seen
	return seen, decode(c.BaseURL, body, &seen)
}

// Checks lists the app's open checks, and the asked ones closed this week. A pull above 0 keeps the
// ones asked for that pull request.
func (c Client) Checks(ctx context.Context, where Where, pull int) (Checks, error) {
	values := where.values()
	if pull > 0 {
		values.Set("pull", strconv.Itoa(pull))
	}
	var checks Checks
	if err := c.get(ctx, "/checks"+query(values), &checks); err != nil {
		return Checks{}, err
	}
	if checks.Checks == nil {
		checks.Checks = []Check{}
	}
	return checks, nil
}

// Ask is a check to ask for: what must be true and the SQL that shows it, from when, and the pull
// request or the analyst's mail it belongs to, if any.
type Ask struct {
	JSON   string
	Pull   int
	Report string
}

// Check asks the analyst to verify something at a later time.
func (c Client) Check(ctx context.Context, where Where, ask Ask) (Check, error) {
	values := where.values()
	if ask.Pull > 0 {
		values.Set("pull", strconv.Itoa(ask.Pull))
	}
	if ask.Report != "" {
		values.Set("report", ask.Report)
	}
	var check Check
	body, err := c.send(ctx, "POST", "/checks"+query(values), "text/plain", "application/json", strings.NewReader(ask.JSON))
	if err != nil {
		return Check{}, err
	}
	return check, decode(c.BaseURL, body, &check)
}

// ReadCheck reads one check, open or closed.
func (c Client) ReadCheck(ctx context.Context, id string) (Check, error) {
	var check Check
	return check, c.get(ctx, "/checks/"+url.PathEscape(id), &check)
}

// CloseCheck closes a check before it is verified.
func (c Client) CloseCheck(ctx context.Context, id string) (Check, error) {
	var check Check
	body, err := c.send(ctx, "DELETE", "/checks/"+url.PathEscape(id), "", "application/json", nil)
	if err != nil {
		return Check{}, err
	}
	return check, decode(c.BaseURL, body, &check)
}

// ReplaceCheck closes an AI-detected issue's check and opens another in its place. fields is JSON holding a reason
// and the fields that change.
func (c Client) ReplaceCheck(ctx context.Context, id, fields string) (Check, error) {
	var check Check
	body, err := c.send(ctx, "POST", "/checks/"+url.PathEscape(id)+"/replace", "text/plain", "application/json", strings.NewReader(fields))
	if err != nil {
		return Check{}, err
	}
	return check, decode(c.BaseURL, body, &check)
}

// ExcuseCheck excuses a pull request's failed check whose target was wrong, for the reason given.
func (c Client) ExcuseCheck(ctx context.Context, id, reason string) (Check, error) {
	fields, err := json.Marshal(map[string]string{"reason": reason})
	if err != nil {
		return Check{}, fmt.Errorf("encoding the reason: %w", err)
	}
	var check Check
	body, err := c.send(ctx, "POST", "/checks/"+url.PathEscape(id)+"/excuse", "text/plain", "application/json", strings.NewReader(string(fields)))
	if err != nil {
		return Check{}, err
	}
	return check, decode(c.BaseURL, body, &check)
}

// SQL runs a script against app and copies the NDJSON answer to out, and answers with its last line.
func (c Client) SQL(ctx context.Context, app, sql string, out io.Writer) (string, error) {
	values := url.Values{}
	if app != "" {
		values.Set("app", app)
	}
	body, err := c.send(ctx, "POST", "/sql"+query(values), "application/sql", "application/x-ndjson", strings.NewReader(sql))
	if err != nil {
		return "", err
	}
	if _, err := out.Write(body); err != nil {
		return "", fmt.Errorf("writing the rows: %w", err)
	}
	lines := strings.Split(strings.TrimSpace(string(body)), "\n")
	return lines[len(lines)-1], nil
}

func query(values url.Values) string {
	if len(values) == 0 {
		return ""
	}
	return "?" + values.Encode()
}
