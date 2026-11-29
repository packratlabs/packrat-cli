package query

import (
	"context"
	"encoding/json"
	"fmt"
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

// Item is a pull request that failed in production and waits for an agent. State is queued, sent or claimed;
// RunURL and Agent say where and what claimed it, and Delivery is its latest webhook delivery.
type Item struct {
	Kind         string        `json:"kind"`
	Number       int           `json:"number"`
	Title        string        `json:"title"`
	App          string        `json:"app"`
	Repository   string        `json:"repository"`
	Verdict      string        `json:"verdict"`
	DeployedAt   time.Time     `json:"deployed_at"`
	Version      string        `json:"version"`
	JudgedAt     *time.Time    `json:"judged_at"`
	Evidence     string        `json:"evidence"`
	TakenAt      *time.Time    `json:"taken_at"`
	State        string        `json:"state,omitempty"`
	ClaimedAt    *time.Time    `json:"claimed_at,omitempty"`
	RunURL       string        `json:"run_url,omitempty"`
	Agent        string        `json:"agent,omitempty"`
	Delivery     *Delivery     `json:"delivery,omitempty"`
	Issues       []IssueLink   `json:"issues"`
	FailedChecks []FailedCheck `json:"failed_checks"`
}

// Queue is the answer of GET /queue: the pull requests that wait, and the ones an agent holds.
type Queue struct {
	App     string `json:"app"`
	Waiting []Item `json:"waiting"`
	Taken   []Item `json:"taken"`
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

// Ended is the answer of PUT /queue/:number: the ending kept, and what it changed.
type Ended struct {
	App     string `json:"app"`
	Pull    int    `json:"pull"`
	Ending  string `json:"ending"`
	Note    string `json:"note"`
	Fix     string `json:"fix,omitempty"`
	State   string `json:"state"`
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

// Claim claims a failed pull request, which no other agent is then handed: the one numbered, or the oldest when
// number is 0. Remote says a Claude Code cloud session claims it, so Packrat links the session its webhook started.
func (c Client) Claim(ctx context.Context, where Where, number int, remote bool) (Claimed, error) {
	payload, err := json.Marshal(struct {
		Pull   int  `json:"pull,omitempty"`
		Remote bool `json:"remote,omitempty"`
	}{number, remote})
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

// End reports how an agent ended a pull request, which makes the change the ending names.
func (c Client) End(ctx context.Context, number int, where Where, ending Ending) (Ended, error) {
	payload, err := json.Marshal(ending)
	if err != nil {
		return Ended{}, fmt.Errorf("writing the ending: %w", err)
	}
	body, err := c.send(ctx, "PUT", "/queue/"+strconv.Itoa(number)+query(where.values()), "text/plain", "application/json", strings.NewReader(string(payload)))
	if err != nil {
		return Ended{}, err
	}
	var ended Ended
	return ended, decode(c.BaseURL, body, &ended)
}
