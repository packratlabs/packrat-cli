package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/packratlabs/packrat-cli/internal/query"
	"github.com/packratlabs/packrat-cli/internal/report"
)

const goalsUsage = "packrat goals: specify a command: list, show, add, done, drop, reopen, measure add or measure replace. Run packrat help goals for details.\n"

// goalFlags are the flags every packrat goals command takes; each command reads the ones it needs.
type goalFlags struct {
	app, file, reason string
	all, asJSON       bool
	change            measureChange
}

// measureChange is what packrat goals measure replace sends: a reason, and only the fields given.
type measureChange struct {
	Reason string `json:"reason"`
	What   string `json:"what,omitempty"`
	SQL    string `json:"sql,omitempty"`
	Target string `json:"target,omitempty"`
	Add    string `json:"add,omitempty"`
}

// runGoals lists, reads and changes the goals of the app: what its pull requests are for, and the measures that say whether it works.
func runGoals(w world, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("goals", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var f goalFlags
	fs.StringVar(&f.app, "app", w.getenv("PACKRAT_APP"), "")
	fs.StringVar(&f.file, "file", "", "")
	fs.StringVar(&f.reason, "reason", "", "")
	fs.BoolVar(&f.all, "all", false, "")
	fs.BoolVar(&f.asJSON, "json", false, "")
	fs.StringVar(&f.change.What, "what", "", "")
	fs.StringVar(&f.change.SQL, "sql", "", "")
	fs.StringVar(&f.change.Target, "target", "", "")
	fs.StringVar(&f.change.Add, "add", "", "")
	words, err := parseInterleaved(fs, args)
	if err != nil {
		return say(stderr, goalsUsage, exitUsage)
	}
	switch {
	case len(words) == 0 || (len(words) == 1 && words[0] == "list"):
		return listGoals(w, f, stdout, stderr)
	case len(words) == 2 && words[0] == "show":
		return showGoal(w, words[1], f, stdout, stderr)
	case words[0] == "add":
		return addGoal(w, words[1:], f, stdout, stderr)
	case len(words) == 2 && (words[0] == "done" || words[0] == "drop" || words[0] == "reopen"):
		return setGoalStatus(w, words[0], words[1], f, stdout, stderr)
	case len(words) >= 2 && words[0] == "measure" && words[1] == "add":
		return addMeasure(w, words[2:], f, stdout, stderr)
	case len(words) >= 2 && words[0] == "measure" && words[1] == "replace":
		return replaceMeasure(w, words[2:], f, stdout, stderr)
	default:
		return say(stderr, goalsUsage, exitUsage)
	}
}

func (f goalFlags) where(w world) query.Where { return query.Where{App: f.app, Repo: originRepo(w)} }

func listGoals(w world, f goalFlags, stdout, stderr io.Writer) int {
	const name = "goals"
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	goals, err := client.Goals(context.Background(), f.where(w), f.all)
	if err != nil {
		return fail(stderr, name, "goals --app %s", err)
	}
	write := report.Goals
	if f.asJSON {
		write = report.GoalsJSON
	}
	if err := write(stdout, goals); err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	return exitOK
}

func showGoal(w world, key string, f goalFlags, stdout, stderr io.Writer) int {
	const name = "goals show"
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	goal, err := client.Goal(context.Background(), key, f.where(w))
	if err != nil {
		return fail(stderr, name, name+" "+key+" --app %s", err)
	}
	return writeGoal(w, name, "", goal, f.asJSON, stdout, stderr)
}

func addGoal(w world, words []string, f goalFlags, stdout, stderr io.Writer) int {
	const name = "goals add"
	if len(words) > 0 || f.file == "" {
		return say(stderr, "packrat "+name+": specify the goal as JSON with --file: packrat goals add --file goal.json (- reads stdin)\n", exitUsage)
	}
	body, code := readJSON(w, name, f.file, stderr)
	if code != exitOK {
		return code
	}
	client, err := waiting(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	goal, err := client.AddGoal(context.Background(), f.where(w), body)
	if err != nil {
		return fail(stderr, name, name+" --file "+f.file+" --app %s", err)
	}
	return writeGoal(w, name, "Added "+goal.Goal+".", goal, f.asJSON, stdout, stderr)
}

func setGoalStatus(w world, verb, key string, f goalFlags, stdout, stderr io.Writer) int {
	name := "goals " + verb
	status := map[string]string{"done": "met", "drop": "dropped", "reopen": "active"}[verb]
	if verb != "reopen" && strings.TrimSpace(f.reason) == "" {
		return say(stderr, fmt.Sprintf("packrat %s: give --reason: why the goal is %s, which Packrat keeps on the goal\n", name, status), exitUsage)
	}
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	reason := f.reason
	if verb == "reopen" {
		reason = ""
	}
	goal, err := client.SetGoalStatus(context.Background(), key, f.where(w), status, reason)
	if err != nil {
		return fail(stderr, name, name+" "+key+" --app %s", err)
	}
	if f.asJSON {
		err = report.GoalJSON(stdout, goal)
	} else {
		err = report.GoalStatus(stdout, goal)
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	return exitOK
}

func addMeasure(w world, words []string, f goalFlags, stdout, stderr io.Writer) int {
	const name = "goals measure add"
	if len(words) != 1 || f.file == "" {
		return say(stderr, "packrat "+name+": specify the goal and the measure as JSON: packrat goals measure add KEY --file measure.json (- reads stdin)\n", exitUsage)
	}
	body, code := readJSON(w, name, f.file, stderr)
	if code != exitOK {
		return code
	}
	client, err := waiting(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	goal, err := client.AddMeasure(context.Background(), words[0], f.where(w), body)
	if err != nil {
		return fail(stderr, name, name+" "+words[0]+" --file "+f.file+" --app %s", err)
	}
	return writeGoal(w, name, "Added a measure to "+goal.Goal+".", goal, f.asJSON, stdout, stderr)
}

func replaceMeasure(w world, words []string, f goalFlags, stdout, stderr io.Writer) int {
	const name = "goals measure replace"
	if len(words) != 1 {
		return say(stderr, "packrat "+name+": specify the measure's ID: packrat goals measure replace gms_… --reason TEXT [--sql SQL] [--target EXPR] [--what TEXT] [--add TEXT]\n", exitUsage)
	}
	change := f.change
	change.Reason = f.reason
	if strings.TrimSpace(change.Reason) == "" {
		return say(stderr, "packrat "+name+": give --reason: why the measure is wrong, which Packrat keeps beside it\n", exitUsage)
	}
	if change.SQL == "-" {
		sql, err := io.ReadAll(w.stdin)
		if err != nil {
			return say(stderr, fmt.Sprintf("packrat %s: reading the SQL: %v\n", name, err), exitFailed)
		}
		change.SQL = strings.TrimSpace(string(sql))
	}
	fields, err := json.Marshal(change)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	client, err := waiting(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	goal, err := client.ReplaceMeasure(context.Background(), words[0], f.where(w), fields)
	if err != nil {
		return fail(stderr, name, name+" "+words[0]+" --app %s", err)
	}
	return writeGoal(w, name, "Replaced "+words[0]+".", goal, f.asJSON, stdout, stderr)
}

// readJSON reads the JSON a command sends from file, or stdin for -, and refuses what is not JSON before it asks Packrat.
func readJSON(w world, name, file string, stderr io.Writer) ([]byte, int) {
	var body []byte
	var err error
	if file == "-" {
		body, err = io.ReadAll(w.stdin)
	} else {
		body, err = os.ReadFile(file) // #nosec G304 -- the file the user named
	}
	if err != nil {
		return nil, say(stderr, fmt.Sprintf("packrat %s: reading %s: %v\n", name, file, err), exitUsage)
	}
	if !json.Valid(body) {
		return nil, say(stderr, fmt.Sprintf("packrat %s: %s is not JSON\n", name, file), exitUsage)
	}
	return body, exitOK
}

func writeGoal(w world, name, said string, goal query.Goal, asJSON bool, stdout, stderr io.Writer) int {
	var err error
	switch {
	case asJSON:
		err = report.GoalJSON(stdout, goal)
	case said == "":
		err = report.GoalShow(stdout, goal, width(w))
	default:
		err = report.GoalSaid(stdout, said, goal, width(w))
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	return exitOK
}

// pullGoalChange is what packrat pr goal sends. Goal is null for none, so the pull request counts toward no goal.
type pullGoalChange struct {
	Goal    *string `json:"goal"`
	Measure string  `json:"measure,omitempty"`
	Outcome string  `json:"outcome,omitempty"`
	Reason  string  `json:"reason,omitempty"`
}

// moveToGoal moves a pull request to another goal, or to none.
func moveToGoal(w world, ref, key, app string, change pullGoalChange, asJSON bool, stdout, stderr io.Writer) int {
	const name = "pr goal"
	number, where, ok := pullRef(w, ref, app)
	if !ok {
		return say(stderr, fmt.Sprintf("packrat %s: %q is not a pull request number or URL\n", name, ref), exitUsage)
	}
	if key != "none" {
		change.Goal = &key
	}
	body, err := json.Marshal(change)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	moved, err := client.SetPullGoal(context.Background(), number, where, body)
	if err != nil {
		return fail(stderr, name, name+" "+ref+" "+key+" --app %s", err)
	}
	if asJSON {
		err = report.PullGoalJSON(stdout, moved)
	} else {
		err = report.PullGoal(stdout, moved)
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	return exitOK
}
