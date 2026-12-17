package report

import (
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/packratlabs/packrat-cli/internal/query"
)

// outcomeResults are how an outcome a pull request named turned out, in words.
var outcomeResults = map[string]string{"moved": "moved", "not_moved": "did not move", "cannot_tell": "can't tell"}

// Goals writes one block per goal: its line, then a line for each measure.
func Goals(w io.Writer, g query.Goals) error {
	if len(g.Goals) == 0 {
		return put(w, fmt.Sprintf("%s has no goals. Add one with packrat goals add --file goal.json.\n", orApp(g.App)))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "=== Goals of %s\n", orApp(g.App))
	for _, goal := range g.Goals {
		b.WriteString("\n" + goalLine(goal) + "\n")
		b.WriteString(measureRows(goal.Measures))
	}
	b.WriteString("\n◆ a pull request toward the goal went live in the last 14 days. Run packrat goals show KEY for one.\n")
	return put(w, b.String())
}

func goalLine(goal query.Goal) string {
	mark := "  "
	if goal.Focus {
		mark = "◆ "
	}
	parts := []string{goal.Goal, count(goal.PullCount, "pull request")}
	if goal.LastPullAt != nil {
		parts = append(parts, "last "+goal.LastPullAt.UTC().Format("2006-01-02"))
	}
	if goal.Status != "" && goal.Status != "active" {
		parts = append(parts, goal.Status)
	}
	return mark + goal.Name + "   " + strings.Join(parts, " · ")
}

// measureRows lines up each measure's kind, latest value, target and trend under its goal.
func measureRows(measures []query.Measure) string {
	if len(measures) == 0 {
		return "    no measures yet: packrat goals measure add KEY --file measure.json\n"
	}
	rows := make([][4]string, len(measures))
	widths := [3]int{}
	for i, m := range measures {
		rows[i] = [4]string{m.Kind, Value(m.Latest), "target " + targetOf(m.Target), m.Trend}
		for j := range widths {
			widths[j] = max(widths[j], len([]rune(rows[i][j])))
		}
	}
	var b strings.Builder
	for i, row := range rows {
		line := fmt.Sprintf("    %-*s  %-*s  %-*s  %s", widths[0], row[0], widths[1], row[1], widths[2], row[2], row[3])
		if !measures[i].Readable && measures[i].Add != nil && *measures[i].Add != "" {
			line += "   add: " + oneLine(*measures[i].Add)
		}
		b.WriteString(strings.TrimRight(line, " ") + "\n")
	}
	return b.String()
}

// GoalShow writes a goal, its measures with their SQL, and its pull requests with what each said it would move.
func GoalShow(w io.Writer, goal query.Goal, width int) error {
	var b strings.Builder
	fmt.Fprintf(&b, "=== %s %s\n", goal.Goal, goal.Name)
	state := goal.Status
	if goal.Focus {
		state += " · in focus"
	}
	b.WriteString(state + " · " + count(goal.PullCount, "pull request") + "\n\n")
	for _, part := range [][2]string{{"For", goal.For}, {"Decision", deref(goal.DecisionRule)}, {"Reason", deref(goal.Reason)}} {
		if part[1] != "" {
			fmt.Fprintf(&b, "%-10s%s\n", part[0], oneLine(part[1]))
		}
	}
	b.WriteString("\n=== Measures\n")
	if len(goal.Measures) == 0 {
		b.WriteString("None yet. Add one with packrat goals measure add " + goal.Goal + " --file measure.json.\n")
	}
	for _, m := range goal.Measures {
		fmt.Fprintf(&b, "\n%s  %s  %s\n", m.Kind, m.ID, oneLine(m.What))
		fmt.Fprintf(&b, "  latest %s  target %s  %s\n", Value(m.Latest), targetOf(m.Target), m.Trend)
		if len(m.Weeks) > 0 {
			weeks := make([]string, len(m.Weeks))
			for i, week := range m.Weeks {
				weeks[i] = fmt.Sprintf("%s %s (%d)", week.Week, Value(week.Value), week.Seen)
			}
			b.WriteString(labelled("  ", "weeks  ", strings.Join(weeks, " · "), width))
		}
		if m.Add != nil && *m.Add != "" {
			b.WriteString(labelled("  ", "add: ", *m.Add, width))
		}
		if m.SQL != "" {
			for _, line := range strings.Split(strings.TrimSpace(m.SQL), "\n") {
				b.WriteString(strings.TrimRight("    "+line, " ") + "\n")
			}
		}
	}
	b.WriteString("\n=== Pull requests\n")
	if len(goal.Pulls) == 0 {
		b.WriteString("None yet. Name the goal in a pull request's checks draft, or move one here with packrat pr goal.\n")
	}
	for _, pull := range goal.Pulls {
		live := "not live"
		if pull.LiveAt != nil {
			live = pull.LiveAt.UTC().Format("2006-01-02")
		}
		line := fmt.Sprintf("#%d  %s  %s", pull.Number, live, orDash(pull.State))
		if pull.Measure != nil {
			line += "  " + *pull.Measure
		}
		b.WriteString(cut(line+"  "+oneLine(pull.Title), max(width, 20)) + "\n")
		if pull.Outcome != nil && *pull.Outcome != "" {
			b.WriteString(labelled("  ", "Outcome  ", *pull.Outcome, width))
		}
		if result := outcomeResult(pull.OutcomeResult, pull.OutcomeNote); result != "" {
			b.WriteString(labelled("  ", "Result   ", result, width))
		}
		if len(pull.OutcomeWith) > 0 {
			with := make([]string, len(pull.OutcomeWith))
			for i, number := range pull.OutcomeWith {
				with[i] = "#" + strconv.Itoa(number)
			}
			b.WriteString("  Judged with " + strings.Join(with, ", ") + "\n")
		}
	}
	return put(w, b.String())
}

// GoalSaid writes what a change did, then the goal as it is now.
func GoalSaid(w io.Writer, said string, goal query.Goal, width int) error {
	if err := put(w, said+"\n\n"); err != nil {
		return err
	}
	return GoalShow(w, goal, width)
}

// GoalStatus says where a goal stands after it was marked met, dropped or active.
func GoalStatus(w io.Writer, goal query.Goal) error {
	line := fmt.Sprintf("Marked %s %s.", goal.Goal, goal.Status)
	if goal.Status == "active" {
		line = fmt.Sprintf("%s is active again.", goal.Goal)
	}
	if goal.Reason != nil && *goal.Reason != "" && goal.Status != "active" {
		line += "\nReason: " + *goal.Reason
	}
	return put(w, line+"\n")
}

// PullGoal says which goal a pull request counts toward now.
func PullGoal(w io.Writer, moved query.PullGoal) error {
	if moved.Goal == nil {
		return put(w, fmt.Sprintf("#%d in %s counts toward no goal now.\n", moved.Pull, moved.App))
	}
	line := fmt.Sprintf("#%d in %s counts toward %s now", moved.Pull, moved.App, *moved.Goal)
	if moved.Measure != nil && *moved.Measure != "" {
		line += ", on its " + *moved.Measure + " measure"
	}
	line += "."
	if moved.Outcome != nil && *moved.Outcome != "" {
		line += "\nOutcome: " + *moved.Outcome
	}
	return put(w, line+"\n")
}

// pullGoal is the goal lines of packrat pr show, empty for a pull request that counts toward none.
func pullGoal(p query.Pull, width int) string {
	if p.Goal == nil {
		return ""
	}
	var b strings.Builder
	goal := *p.Goal
	if p.GoalMeasure != nil && *p.GoalMeasure != "" {
		goal += " · " + *p.GoalMeasure
	}
	if p.GoalName != nil && *p.GoalName != "" {
		goal += " · " + *p.GoalName
	}
	b.WriteString(cut("Goal      "+goal, max(width, 20)) + "\n")
	if p.Outcome != nil && *p.Outcome != "" {
		b.WriteString(labelled("", "Outcome   ", *p.Outcome, width))
	}
	if result := outcomeResult(p.OutcomeResult, p.OutcomeNote); result != "" {
		b.WriteString(labelled("", "Result    ", result, width))
	}
	return b.String() + "\n"
}

// labelled folds text to width under a label, each later line indented to where the text starts.
func labelled(indent, label, text string, width int) string {
	pad := indent + strings.Repeat(" ", len([]rune(label)))
	return indent + label + strings.TrimPrefix(fold(text, max(width-len([]rune(pad)), 20), pad), pad)
}

func outcomeResult(result, note *string) string {
	if result == nil || *result == "" {
		return ""
	}
	said, ok := outcomeResults[*result]
	if !ok {
		said = *result
	}
	if note != nil && *note != "" {
		said += ": " + *note
	}
	return said
}

// Value is a measure's value: a share as a percent, anything else as the number, and — for none.
func Value(v *float64) string {
	switch {
	case v == nil:
		return "—"
	case *v >= 0 && *v <= 1:
		percent := *v * 100
		if math.Abs(percent-math.Round(percent)) < 0.05 {
			return fmt.Sprintf("%.0f%%", percent)
		}
		return fmt.Sprintf("%.1f%%", percent)
	case *v == math.Trunc(*v):
		return strconv.FormatFloat(*v, 'f', 0, 64)
	default:
		return strconv.FormatFloat(*v, 'f', 2, 64)
	}
}

func targetOf(text *string) string {
	if text == nil || *text == "" {
		return "none"
	}
	return *text
}

func deref(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

func orApp(app string) string {
	if app == "" {
		return "The app"
	}
	return app
}

// GoalsJSON writes the API's answer as it was read.
func GoalsJSON(w io.Writer, g query.Goals) error { return putJSON(w, g) }

// GoalJSON writes the API's answer as it was read.
func GoalJSON(w io.Writer, goal query.Goal) error { return putJSON(w, goal) }

// PullGoalJSON writes the API's answer as it was read.
func PullGoalJSON(w io.Writer, moved query.PullGoal) error { return putJSON(w, moved) }
