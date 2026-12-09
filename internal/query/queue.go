package query

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// FailedCheck is a check of a pull request in the queue that failed and nobody excused.
type FailedCheck struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Claim    string `json:"claim"`
	Expected string `json:"expected"`
	Instead  string `json:"instead"`
	Outcome  string `json:"outcome"`
	Source   string `json:"source"`
	SQL      string `json:"sql,omitempty"`
	PassWhen string `json:"pass_when,omitempty"`
	FailWhen string `json:"fail_when,omitempty"`
}

// IssueCheck is the check that judges an AI-detected issue in the queue.
type IssueCheck struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Claim    string `json:"claim"`
	SQL      string `json:"sql,omitempty"`
	FailWhen string `json:"fail_when,omitempty"`
	Latest   string `json:"latest,omitempty"`
}

// Item waits for an agent: a pull request that failed in production (Kind "pull", by Number) or an urgent issue
// (Kind "issue", by ID). State is queued, sent or claimed; RunURL and Agent say where and what claimed it, and
// Delivery is its latest webhook delivery.
type Item struct {
	Kind         string        `json:"kind"`
	Number       int           `json:"number,omitempty"`
	ID           string        `json:"id,omitempty"`
	Title        string        `json:"title"`
	App          string        `json:"app"`
	Repository   string        `json:"repository"`
	Verdict      string        `json:"verdict"`
	DeployedAt   time.Time     `json:"deployed_at,omitzero"`
	Version      string        `json:"version,omitempty"`
	JudgedAt     *time.Time    `json:"judged_at"`
	Evidence     string        `json:"evidence"`
	TakenAt      *time.Time    `json:"taken_at"`
	State        string        `json:"state,omitempty"`
	ClaimedAt    *time.Time    `json:"claimed_at,omitempty"`
	RunURL       string        `json:"run_url,omitempty"`
	Agent        string        `json:"agent,omitempty"`
	Delivery     *Delivery     `json:"delivery,omitempty"`
	Issues       []IssueLink   `json:"issues,omitempty"`
	FailedChecks []FailedCheck `json:"failed_checks,omitempty"`
	IssueKind    string        `json:"issue_kind,omitempty"`
	Severity     string        `json:"severity,omitempty"`
	SeverityWhy  string        `json:"severity_why,omitempty"`
	Summary      string        `json:"summary,omitempty"`
	Status       string        `json:"status,omitempty"`
	Substatus    string        `json:"substatus,omitempty"`
	Fix          string        `json:"fix,omitempty"`
	FixHow       string        `json:"fix_how,omitempty"`
	FirstSeenAt  *time.Time    `json:"first_seen_at,omitempty"`
	LastSeenAt   *time.Time    `json:"last_seen_at,omitempty"`
	Check        *IssueCheck   `json:"check,omitempty"`
}

// IsIssue says the item is an issue rather than a pull request.
func (i Item) IsIssue() bool { return i.Kind == "issue" }

// Name is how a person names the item: "#482" or "SHOP-52".
func (i Item) Name() string {
	if i.IsIssue() {
		return i.ID
	}
	return "#" + strconv.Itoa(i.Number)
}

// Queue is the answer of GET /queue: the pull requests that wait, the ones an agent holds, and what works the queue.
// Loop is nil from an API older than it.
type Queue struct {
	App     string `json:"app"`
	Waiting []Item `json:"waiting"`
	Taken   []Item `json:"taken"`
	Loop    *Loop  `json:"loop,omitempty"`
}

// Loop is what works an app's queue. Kind is webhook, local (a /packrat:loop session on a computer) or none. A local
// loop's State is waiting, working on Item, or stopped; Machine names the computer it signed in from.
type Loop struct {
	Kind    string     `json:"kind"`
	State   string     `json:"state,omitempty"`
	Machine string     `json:"machine,omitempty"`
	Item    string     `json:"item,omitempty"`
	SeenAt  *time.Time `json:"seen_at,omitempty"`
	SentAt  *time.Time `json:"sent_at,omitempty"`
}

// Claimed is the answer of POST /queue/claim: the pull request claimed, or none, and how many still wait.
type Claimed struct {
	App     string `json:"app"`
	Item    *Item  `json:"item"`
	Waiting int    `json:"waiting"`
}

// Ending is how an agent ended a pull request. NewCheck is the check that replaces the failed one.
type Ending struct {
	Ending   string          `json:"ending"`
	Note     string          `json:"note"`
	Check    string          `json:"check,omitempty"`
	Fix      string          `json:"fix,omitempty"`
	NewCheck json.RawMessage `json:"new_check,omitempty"`
}

// Ended is the answer of PUT /queue/:id: the ending kept, and what it changed. Issue and Status are an issue's.
type Ended struct {
	App     string `json:"app"`
	Pull    int    `json:"pull,omitempty"`
	Issue   string `json:"issue,omitempty"`
	Status  string `json:"status,omitempty"`
	Ending  string `json:"ending"`
	Note    string `json:"note"`
	Fix     string `json:"fix,omitempty"`
	State   string `json:"state,omitempty"`
	Excused string `json:"excused,omitempty"`
	Added   string `json:"added,omitempty"`
	Warning string `json:"warning,omitempty"`
}

// Queue lists the failed pull requests of the app that wait for an agent.
func (c Client) Queue(ctx context.Context, where Where) (Queue, error) {
	var queue Queue
	if err := c.get(ctx, "/queue"+query(where.values()), &queue); err != nil {
		return Queue{}, err
	}
	if queue.Waiting == nil {
		queue.Waiting = []Item{}
	}
	if queue.Taken == nil {
		queue.Taken = []Item{}
	}
	return queue, nil
}

// Claim claims an item, which no other agent is then handed: the pull request numbered, the issue named by its short
// id, or the first waiting when both are empty. Remote says a Claude Code cloud session claims it, so Packrat links
// the session its webhook started.
func (c Client) Claim(ctx context.Context, where Where, number int, issue string, remote bool) (Claimed, error) {
	payload, err := json.Marshal(struct {
		Pull   int    `json:"pull,omitempty"`
		Issue  string `json:"issue,omitempty"`
		Remote bool   `json:"remote,omitempty"`
	}{number, issue, remote})
	if err != nil {
		return Claimed{}, fmt.Errorf("writing the claim: %w", err)
	}
	body, err := c.send(ctx, "POST", "/queue/claim"+query(where.values()), "text/plain", "application/json", strings.NewReader(string(payload)))
	if err != nil {
		return Claimed{}, err
	}
	var claimed Claimed
	return claimed, decode(c.BaseURL, body, &claimed)
}

// End reports how an agent ended an item, a pull request's number or an issue's short id, which makes the change the
// ending names.
func (c Client) End(ctx context.Context, id string, where Where, ending Ending) (Ended, error) {
	payload, err := json.Marshal(ending)
	if err != nil {
		return Ended{}, fmt.Errorf("writing the ending: %w", err)
	}
	body, err := c.send(ctx, "PUT", "/queue/"+url.PathEscape(id)+query(where.values()), "text/plain", "application/json", strings.NewReader(string(payload)))
	if err != nil {
		return Ended{}, err
	}
	var ended Ended
	return ended, decode(c.BaseURL, body, &ended)
}
