package report

import (
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/packratlabs/packrat-cli/internal/query"
)

// Endings are the words a developer reads for each ending an agent reports.
var Endings = map[string]string{
	"fix": "fix", "fixed_already": "fixed already", "excuse": "excuse the check", "replace": "replace the check", "needs_human": "human needed",
	"archive": "archive",
}

// PullEndings and IssueEndings are the endings Packrat takes for each kind of item.
var (
	PullEndings  = []string{"fix", "fixed_already", "excuse", "replace", "needs_human"}
	IssueEndings = []string{"fix", "fixed_already", "archive", "replace", "needs_human"}
)

// StartLoop is the command that starts a loop, run in a terminal tab of its own, in the repository.
const StartLoop = `claude --worktree packloop "/packrat:loop"`

// Queue writes what waits for an agent, then what an agent has claimed, then what works the queue, as of now.
func Queue(w io.Writer, q query.Queue, now time.Time) error {
	var b strings.Builder
	b.WriteString("=== " + q.App + " queue\n\n")
	if len(q.Waiting) == 0 && len(q.Taken) == 0 {
		b.WriteString("Nothing waits for an agent.\n")
		b.WriteString(loopLine(q.Loop, false, now))
		return put(w, b.String())
	}
	rows := [][]string{{"ITEM", "WHY", "STATE", "TITLE"}}
	for _, item := range q.Waiting {
		rows = append(rows, []string{item.Name(), why(item), itemState(item, "queued"), item.Title})
	}
	for _, item := range q.Taken {
		rows = append(rows, []string{item.Name(), why(item), itemState(item, "claimed"), item.Title})
	}
	widths := make([]int, 3)
	for _, row := range rows {
		for i := range widths {
			widths[i] = max(widths[i], utf8.RuneCountInString(row[i]))
		}
	}
	for _, row := range rows {
		for i := range widths {
			b.WriteString(row[i] + strings.Repeat(" ", widths[i]-utf8.RuneCountInString(row[i])+2))
		}
		b.WriteString(row[3] + "\n")
	}
	b.WriteString(loopLine(q.Loop, len(q.Waiting) > 0, now))
	return put(w, b.String())
}

// loopLine says what works the queue, after a blank line, or nothing. With no loop it says how to start one, and only
// when something waits for it.
func loopLine(l *query.Loop, waiting bool, now time.Time) string {
	if l == nil {
		return ""
	}
	on := ""
	if l.Machine != "" {
		on = " on " + l.Machine
	}
	start := ", run this in a terminal tab of its own, in the repository:\n\n  " + StartLoop + "\n"
	switch {
	case l.Kind == "webhook" && l.SentAt != nil:
		return "\n↻ A cloud session starts for each item. Last sent " + Ago(now.Sub(*l.SentAt)) + ".\n"
	case l.Kind == "webhook":
		return "\n↻ A cloud session starts for each item.\n"
	case l.Kind == "local" && l.State == "working" && l.Item != "":
		return "\n↻ A loop" + on + " is working on " + l.Item + ".\n"
	case l.Kind == "local" && l.State == "waiting":
		return "\n↻ A loop" + on + " is waiting.\n"
	case l.Kind == "local" && l.SeenAt != nil:
		return "\nThe loop" + on + " stopped " + Ago(now.Sub(*l.SeenAt)) + ". To start it again" + start
	case waiting:
		return "\nNo loop is running. To start one" + start
	}
	return ""
}

// why is an item's WHY cell: a pull request's verdict, or an issue's priority.
func why(item query.Item) string {
	if item.IsIssue() {
		return item.Severity + " priority"
	}
	return verdicts[item.Verdict]
}

// EndedName names what an ending ended: "#482" or "SHOP-52".
func EndedName(e query.Ended) string {
	if e.Issue != "" {
		return e.Issue
	}
	return fmt.Sprintf("#%d", e.Pull)
}

// itemState is an item's STATE cell: queued, sent or claimed, with when, and who claimed it or why its webhook failed.
// An API older than the state field is read from the list the item is in.
func itemState(item query.Item, list string) string {
	state := item.State
	if state == "" {
		state = list
	}
	switch state {
	case "claimed":
		text := "claimed"
		if at := item.ClaimedAt; at != nil {
			text += " " + stamp(*at)
		} else if item.TakenAt != nil {
			text += " " + stamp(*item.TakenAt)
		}
		if by := item.Agent; by != "" {
			text += " · " + by
		} else if item.RunURL != "" {
			text += " · " + item.RunURL
		}
		return text
	case "sent":
		if d := item.Delivery; d != nil && d.SentAt != nil {
			return "sent " + stamp(*d.SentAt)
		}
		return "sent"
	default:
		if d := item.Delivery; d != nil && d.Status == "failed" {
			return "queued · webhook failed" + codeIn(d.ResponseCode)
		}
		return "queued"
	}
}

func codeIn(code int) string {
	if code == 0 {
		return ""
	}
	return fmt.Sprintf(" (%d)", code)
}

// QueueJSON writes the answer of the API as it was read.
func QueueJSON(w io.Writer, q query.Queue) error { return putJSON(w, q) }

// Item writes the item an agent claimed. For a pull request, what failed, said as its page says it, and the issues it
// left open.
func Item(w io.Writer, item query.Item, width int) error {
	if item.IsIssue() {
		return issueItem(w, item, width)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "=== #%d %s\n%s\n\nDeploy    %s, live %s\nVerdict   %s\n", item.Number, item.Title, item.App, short(item.Version), stamp(item.DeployedAt), verdicts[item.Verdict])
	for _, check := range item.FailedChecks {
		fmt.Fprintf(&b, "\nFailed    %s  %s\n", check.ID, check.Title)
		for _, part := range [][2]string{{"Claim", check.Claim}, {"Expected", check.Expected}, {"Instead", check.Instead}, {"Outcome", check.Outcome}} {
			if part[1] != "" {
				b.WriteString("\n" + part[0] + "\n" + fold(part[1], width-2, "  "))
			}
		}
	}
	if len(item.Issues) > 0 {
		b.WriteString("\nIssues\n")
		for _, issue := range item.Issues {
			fmt.Fprintf(&b, "  %s  %s, %s\n", issue.ID, issue.Link, issue.Status)
		}
	}
	fmt.Fprintf(&b, "\nReport how it ends with packrat queue done %d. Run packrat help queue done for the endings.\n", item.Number)
	return put(w, b.String())
}

// issueItem writes an issue an agent claimed: what is wrong, what its fix will take, and the check that judges it.
func issueItem(w io.Writer, item query.Item, width int) error {
	var b strings.Builder
	fmt.Fprintf(&b, "=== %s %s\n%s\n\nPriority  %s\nStatus    %s, %s\n", item.ID, item.Title, item.App, item.Severity, item.Status, item.Substatus)
	if item.LastSeenAt != nil {
		fmt.Fprintf(&b, "Seen      %s", stamp(*item.LastSeenAt))
		if item.FirstSeenAt != nil {
			fmt.Fprintf(&b, ", first %s", stamp(*item.FirstSeenAt))
		}
		b.WriteString("\n")
	}
	if item.Fix != "" {
		fmt.Fprintf(&b, "Fix       %s\n", item.Fix)
	}
	for _, part := range [][2]string{{"Summary", item.Summary}, {"Why it matters", item.SeverityWhy}, {"Likely fix", item.FixHow}} {
		if part[1] != "" {
			b.WriteString("\n" + part[0] + "\n" + fold(part[1], width-2, "  "))
		}
	}
	if c := item.Check; c != nil {
		fmt.Fprintf(&b, "\nCheck     %s  %s", c.ID, c.Title)
		if c.Latest != "" {
			b.WriteString(", " + c.Latest + " on its last run")
		}
		b.WriteString("\n")
		if c.Claim != "" {
			b.WriteString("\nClaim\n" + fold(c.Claim, width-2, "  "))
		}
	}
	fmt.Fprintf(&b, "\nRead more with packrat issues show %s. Report how it ends with packrat queue done %s. Run packrat help queue done for the endings.\n", item.ID, item.ID)
	return put(w, b.String())
}

// Claimed says which item was claimed, then what it holds, as Item does.
func Claimed(w io.Writer, item query.Item, width int) error {
	if err := put(w, fmt.Sprintf("Claimed %s %s · %s\n\n", item.Name(), item.Title, why(item))); err != nil {
		return err
	}
	return Item(w, item, width)
}

// ClaimedJSON writes the answer of the API as it was read.
func ClaimedJSON(w io.Writer, claimed query.Claimed) error { return putJSON(w, claimed) }

// Changed is what an ending changed, as the log and the answer say it: "excused chk_1 · added chk_2".
func Changed(e query.Ended) string {
	var parts []string
	if e.Fix != "" {
		parts = append(parts, e.Fix)
	}
	if e.Excused != "" {
		parts = append(parts, "excused "+e.Excused)
	}
	if e.Added != "" {
		parts = append(parts, "added "+e.Added)
	}
	if e.Excused != "" {
		parts = append(parts, "now "+state(e.State))
	}
	if e.Issue != "" && e.Status != "" && e.Status != "unresolved" {
		parts = append(parts, "now "+e.Status)
	}
	return strings.Join(parts, " · ")
}

// Ended says how an item ended and what that changed.
func Ended(w io.Writer, e query.Ended) error {
	line := fmt.Sprintf("Ended %s in %s: %s.", EndedName(e), e.App, Endings[e.Ending])
	if changed := Changed(e); changed != "" {
		line += "\n" + strings.ToUpper(changed[:1]) + changed[1:] + "."
	}
	return put(w, line+"\n")
}

// EndedJSON writes the answer of the API as it was read.
func EndedJSON(w io.Writer, e query.Ended) error { return putJSON(w, e) }

func state(name string) string {
	if name == "pending" || name == "archived" {
		return name
	}
	return verdicts[name]
}
