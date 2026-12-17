package query

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Goals is the answer of GET /goals: the goals of one production app, the ones in focus first.
type Goals struct {
	App   string `json:"app"`
	Goals []Goal `json:"goals"`
}

// Goal is what a group of pull requests is for, named by its key, with the measures that say whether it is working.
// Pulls is only in the answer of GET /goals/:key.
type Goal struct {
	Goal         string     `json:"goal"`
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	For          string     `json:"for"`
	Status       string     `json:"status"`
	Reason       *string    `json:"reason"`
	DecisionRule *string    `json:"decision_rule"`
	Focus        bool       `json:"focus"`
	PullCount    int        `json:"pull_count"`
	LastPullAt   *time.Time `json:"last_pull_at"`
	Measures     []Measure  `json:"measures"`
	Pulls        []GoalPull `json:"pulls,omitempty"`
}

// Measure is one of a goal's reach, success, return and guardrail numbers. With no SQL yet, Add says what to instrument.
type Measure struct {
	ID         string   `json:"id"`
	Kind       string   `json:"kind"`
	What       string   `json:"what"`
	SQL        string   `json:"sql,omitempty"`
	Target     *string  `json:"target"`
	Add        *string  `json:"add"`
	Readable   bool     `json:"readable"`
	Weeks      []Week   `json:"weeks"`
	Latest     *float64 `json:"latest"`
	Trend      string   `json:"trend"`
	Met        bool     `json:"met"`
	ReplacedBy string   `json:"replaced_by,omitempty"`
}

// Week is a measure's value over one complete week, from Monday UTC. Seen 0 is a week with nothing to judge.
type Week struct {
	Week  string   `json:"week"`
	Value *float64 `json:"value"`
	Seen  int64    `json:"seen"`
	Met   *bool    `json:"met"`
}

// GoalPull is a pull request that counts toward a goal, and what it said it would move.
type GoalPull struct {
	Number        int        `json:"number"`
	Title         string     `json:"title"`
	LiveAt        *time.Time `json:"live_at"`
	State         string     `json:"state"`
	Measure       *string    `json:"measure"`
	Outcome       *string    `json:"outcome"`
	OutcomeResult *string    `json:"outcome_result"`
	OutcomeNote   *string    `json:"outcome_note"`
	OutcomeWith   []int      `json:"outcome_with"`
}

// PullGoal is the answer of PATCH /pulls/:number/goal. Goal is nil once the pull request counts toward none.
type PullGoal struct {
	App     string  `json:"app"`
	Pull    int     `json:"pull"`
	Goal    *string `json:"goal"`
	Measure *string `json:"measure"`
	Outcome *string `json:"outcome"`
}

// Goals lists the app's active and met goals, and with all its dropped ones too.
func (c Client) Goals(ctx context.Context, where Where, all bool) (Goals, error) {
	values := where.values()
	if all {
		values.Set("all", "1")
	}
	var goals Goals
	if err := c.get(ctx, "/goals"+query(values), &goals); err != nil {
		return Goals{}, err
	}
	if goals.Goals == nil {
		goals.Goals = []Goal{}
	}
	return goals, nil
}

// Goal reads one goal with its measures' SQL and its pull requests.
func (c Client) Goal(ctx context.Context, key string, where Where) (Goal, error) {
	var goal Goal
	if err := c.get(ctx, "/goals/"+url.PathEscape(key)+query(where.values()), &goal); err != nil {
		return Goal{}, err
	}
	return goal, nil
}

// AddGoal sends a goal as JSON, which Packrat keeps once each measure's SQL has run.
func (c Client) AddGoal(ctx context.Context, where Where, goal []byte) (Goal, error) {
	return c.goalAnswer(ctx, http.MethodPost, "/goals"+query(where.values()), goal)
}

// SetGoalStatus marks a goal met or dropped, with the reason, or active again.
func (c Client) SetGoalStatus(ctx context.Context, key string, where Where, status, reason string) (Goal, error) {
	change := map[string]string{"status": status}
	if reason != "" {
		change["reason"] = reason
	}
	payload, err := json.Marshal(change)
	if err != nil {
		return Goal{}, fmt.Errorf("writing the change: %w", err)
	}
	return c.goalAnswer(ctx, http.MethodPatch, "/goals/"+url.PathEscape(key)+query(where.values()), payload)
}

// AddMeasure adds one measure, as JSON, to a goal.
func (c Client) AddMeasure(ctx context.Context, key string, where Where, measure []byte) (Goal, error) {
	return c.goalAnswer(ctx, http.MethodPost, "/goals/"+url.PathEscape(key)+"/measures"+query(where.values()), measure)
}

// ReplaceMeasure closes a measure and opens another of its kind. fields is JSON holding a reason and the fields that change.
func (c Client) ReplaceMeasure(ctx context.Context, id string, where Where, fields []byte) (Goal, error) {
	return c.goalAnswer(ctx, http.MethodPost, "/goal_measures/"+url.PathEscape(id)+"/replace"+query(where.values()), fields)
}

// SetPullGoal moves a pull request to another goal, or to none. change is the JSON body.
func (c Client) SetPullGoal(ctx context.Context, number int, where Where, change []byte) (PullGoal, error) {
	body, err := c.send(ctx, http.MethodPatch, "/pulls/"+strconv.Itoa(number)+"/goal"+query(where.values()), "application/json", "application/json", bytes.NewReader(change))
	if err != nil {
		return PullGoal{}, err
	}
	var moved PullGoal
	return moved, decode(c.BaseURL, body, &moved)
}

func (c Client) goalAnswer(ctx context.Context, method, path string, payload []byte) (Goal, error) {
	body, err := c.send(ctx, method, path, "application/json", "application/json", bytes.NewReader(payload))
	if err != nil {
		return Goal{}, err
	}
	var goal Goal
	return goal, decode(c.BaseURL, body, &goal)
}
