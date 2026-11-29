package report

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/packratlabs/packrat-cli/internal/query"
)

// Endings are the words a developer reads for each ending an agent reports.
var Endings = map[string]string{
	"fix": "fix", "fixed_already": "fixed already", "excuse": "excuse the check", "replace": "replace the check", "needs_human": "human needed",
}

// Queue writes the pull requests that wait for an agent, then the ones an agent has claimed.
func Queue(w io.Writer, q query.Queue) error {
	var b strings.Builder
	b.WriteString("=== " + q.App + " queue\n\n")
	if len(q.Waiting) == 0 && len(q.Taken) == 0 {
		b.WriteString("No failed pull request waits for an agent.\n")
		return put(w, b.String())
	}
	rows := [][]string{{"PR", "VERDICT", "STATE", "TITLE"}}
	for _, item := range q.Waiting {
		rows = append(rows, []string{fmt.Sprintf("#%d", item.Number), verdicts[item.Verdict], itemState(item, "queued"), item.Title})
	}
	for _, item := range q.Taken {
		rows = append(rows, []string{fmt.Sprintf("#%d", item.Number), verdicts[item.Verdict], itemState(item, "claimed"), item.Title})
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
	return put(w, b.String())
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

// Item writes the pull request an agent claimed: what failed, said as its page says it, and the issues it left open.
func Item(w io.Writer, item query.Item, width int) error {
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

// Claimed says which pull request was claimed, then what failed in it, as Item does.
func Claimed(w io.Writer, item query.Item, width int) error {
	if err := put(w, fmt.Sprintf("Claimed #%d %s · %s\n\n", item.Number, item.Title, verdicts[item.Verdict])); err != nil {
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
	return strings.Join(parts, " · ")
}

// Ended says how a pull request ended and what that changed.
func Ended(w io.Writer, e query.Ended) error {
	line := fmt.Sprintf("Ended #%d in %s: %s.", e.Pull, e.App, Endings[e.Ending])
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
