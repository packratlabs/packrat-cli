package report

import (
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/packratlabs/packrat-cli/internal/query"
)

// IssueList writes the app's issues one to a line, in the order the API gave them.
func IssueList(w io.Writer, list query.Issues, status string, width int) error {
	if status == "" {
		status = "unresolved"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "=== %s issues · %s, events over %s\n\n", list.App, status, list.Period)
	if len(list.Issues) == 0 {
		b.WriteString("No issue.\n")
		return put(w, b.String())
	}
	idWidth := len("ID")
	for _, issue := range list.Issues {
		idWidth = max(idWidth, len(issue.ID))
	}
	const severityWidth, countWidth = len("SEVERITY"), len("EVENTS")
	titleWidth := max(width-(idWidth+severityWidth+countWidth+len("USERS")+4*2), 20)
	row := func(id, severity, events, users, title string) {
		fmt.Fprintf(&b, "%-*s  %-*s  %*s  %*s  %s\n", idWidth, id, severityWidth, severity, countWidth, events, len("USERS"), users, title)
	}
	row("ID", "SEVERITY", "EVENTS", "USERS", "TITLE")
	for _, issue := range list.Issues {
		severity := issue.Severity
		if severity == "" {
			severity = "—"
		}
		title := oneLine(issue.Title)
		if issue.Kind == "detected" {
			title = "AI: " + title
		}
		row(issue.ID, severity, strconv.Itoa(issue.Events), strconv.Itoa(issue.Users), cut(title, titleWidth))
	}
	return put(w, b.String())
}

// framesShown is how many frames of an exception IssueShow prints, innermost first.
const framesShown = 8

// IssueShow writes one issue: what it is, where it stands, how often it happened, and its latest event.
func IssueShow(w io.Writer, issue query.IssueDetail, width int) error {
	var b strings.Builder
	title := oneLine(issue.Title)
	if issue.Kind == "detected" {
		title = "AI: " + title
	}
	b.WriteString(cut("=== "+issue.ID+" "+title, max(width, 20)) + "\n")
	status := issue.Status
	if issue.Substatus != "" && issue.Substatus != issue.Status {
		status += ", " + issue.Substatus
	}
	if issue.Status == "archived" && issue.ArchivedUntil != "" {
		status += " until " + map[string]string{"escalating": "it escalates", "forever": "forever"}[issue.ArchivedUntil]
	}
	severity := issue.Severity
	if severity == "" {
		severity = "unrated"
	}
	rows := [][2]string{
		{"Status", status},
		{"Severity", severity},
		{"First seen", seenAt(issue.FirstSeen, issue.FirstRelease)},
		{"Last seen", seenAt(issue.LastSeen, issue.LastRelease)},
	}
	if issue.Kind != "detected" {
		rows = append(rows[:2], append([][2]string{{"Events", fmt.Sprintf("%d from %d %s", issue.Events, issue.Users, plural(issue.Users, "user"))}}, rows[2:]...)...)
	}
	if issue.Culprit != "" {
		rows = append(rows, [2]string{"Where", issue.Culprit})
	}
	if issue.PartOf != "" {
		rows = append(rows, [2]string{"Part of", issue.PartOf})
	}
	if len(issue.Errors) > 0 {
		rows = append(rows, [2]string{"Errors", strings.Join(issue.Errors, ", ")})
	}
	if issue.Pull != 0 {
		rows = append(rows, [2]string{"Pull", fmt.Sprintf("#%d (packrat pr show %d)", issue.Pull, issue.Pull)})
	}
	rows = slices.Insert(rows, 2, fixRows(issue.Progress)...)
	for _, row := range rows {
		fmt.Fprintf(&b, "%-11s %s\n", row[0], row[1])
	}
	reason := issue.Reason
	if len(issue.Timeline) > 0 {
		reason = ""
	}
	for _, part := range [][2]string{{"Summary", issue.Summary}, {"Normal", issue.Normal}, {"Reason", reason}} {
		if part[1] != "" {
			b.WriteString("\n" + part[0] + "\n" + fold(part[1], width-2, "  "))
		}
	}
	if p := issue.Progress; p != nil && p.EndedAt != nil {
		fix := ""
		if p.Fix != 0 {
			fix = fmt.Sprintf("#%d", p.Fix)
		}
		b.WriteString("\n=== Queue\n" + fold(agentEnded(*p.EndedAt, p.Ending, fix, p.Note), width, ""))
	}
	if issue.QuickFix != nil {
		b.WriteString("\n" + quickFix(*issue.QuickFix, width))
	}
	if issue.Check != nil {
		b.WriteString("\n" + issueCheck(*issue.Check, issue.Status, width))
	}
	if len(issue.Timeline) > 0 {
		b.WriteString("\n" + timeline(issue.ID, issue.Timeline, width))
	}
	if issue.Event != nil {
		b.WriteString("\n" + eventText(*issue.Event, width))
	}
	if len(issue.Tags) > 0 {
		b.WriteString("\n=== Tags (commonest value)\n")
		keys := make([]string, 0, len(issue.Tags))
		for key := range issue.Tags {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			b.WriteString(cut(fmt.Sprintf("%-20s %s (%d)", key, issue.Tags[key].Top, issue.Tags[key].Count), max(width, 20)) + "\n")
		}
	}
	return put(w, b.String())
}

// fixRows says where the issue's fix stands, so nobody starts one that exists, or nothing.
func fixRows(p *query.Progress) [][2]string {
	if p == nil {
		return nil
	}
	switch {
	case p.State == "working" && p.TakenAt != nil:
		rows := [][2]string{{"Fix", "in progress: " + p.Agent + " claimed it " + stamp(*p.TakenAt)}}
		if p.RunURL != "" {
			rows = append(rows, [2]string{"", p.RunURL})
		}
		return rows
	case p.State == "ready":
		return [][2]string{{"Fix", fmt.Sprintf("ready to review: PR #%d", p.Fix)}}
	case p.State == "resolved" && p.Fix != 0 && p.FixLiveAt != nil:
		return [][2]string{{"Fix", fmt.Sprintf("PR #%d, live %s", p.Fix, stamp(*p.FixLiveAt))}}
	case p.State == "resolved" && p.Fix != 0:
		return [][2]string{{"Fix", fmt.Sprintf("PR #%d", p.Fix)}}
	}
	return nil
}

// quickFix writes what Packrat knows of the app's quick fix of the week that the code does not show, and the issues
// one fix covers. It names no fix: that is the agent's to choose.
func quickFix(pick query.QuickFix, width int) string {
	var b strings.Builder
	b.WriteString("This week's quick fix\n" + fold(pick.Title, width-2, "  "))
	if len(pick.InProduction) > 0 {
		b.WriteString("\nIn production\n")
		for _, fact := range pick.InProduction {
			b.WriteString("  - " + strings.TrimPrefix(fold(fact, width-4, "    "), "    "))
		}
	}
	if len(pick.SameCause) > 0 {
		b.WriteString("\nSame cause\n")
		for _, other := range pick.SameCause {
			b.WriteString(cut(fmt.Sprintf("  %s  %s", other.ID, oneLine(other.Title)), max(width, 20)) + "\n")
		}
		b.WriteString(fold("One fix covers these too. Name each in the pull request with \"Fixes <id>\", so its deploy resolves them.", width-2, "  "))
	}
	return b.String()
}

// updatesInFull is how many of the newest updates the timeline prints in full; older ones are their titles.
const updatesInFull = 3

var quietResults = map[string]string{"failed": "failed", "passed": "passed", "inconclusive": "no data"}

// issueCheck writes the check that moves an AI-detected issue: where the issue stands by it, and when it runs next.
func issueCheck(check query.Check, status string, width int) string {
	var b strings.Builder
	b.WriteString(cut("=== Check: "+oneLine(check.Title), max(width, 20)) + "\n")
	rows := [][2]string{{"State", check.State}}
	if status != "resolved" && !check.DueAt.IsZero() {
		rows = append(rows, [2]string{"Next run", stamp(check.DueAt)})
	}
	rows = append(rows, [2]string{"Details", "packrat check show " + check.ID})
	for _, row := range rows {
		if row[1] != "" {
			fmt.Fprintf(&b, "%-11s %s\n", row[0], row[1])
		}
	}
	if check.What != "" {
		b.WriteString("\n" + fold(check.What, width-2, "  "))
	}
	return b.String()
}

// timeline writes an issue's history newest first: the updates Packrat wrote about it, the check runs that changed
// something, its moves with who made them and why, and the pull requests that name it.
func timeline(id string, entries []query.TimelineEntry, width int) string {
	var b strings.Builder
	b.WriteString("=== Timeline, newest first\n")
	full, older := 0, 0
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
		at := fmt.Sprintf("%-14s", day(entry.At))
		line := ""
		switch entry.Kind {
		case "update":
			line = strings.ToUpper(entry.Tag) + "  " + oneLine(entry.Title)
			if full < updatesInFull {
				full++
				b.WriteString(cut(at+line, max(width, 20)) + "\n")
				for _, part := range [][2]string{{"What changed", entry.WhatChanged}, {"Why it matters", entry.Matters}, {"Evidence", entry.Evidence}, {"Next", entry.Next}} {
					if part[1] != "" {
						b.WriteString(strings.Repeat(" ", 14) + part[0] + "\n" + fold(part[1], width-16, strings.Repeat(" ", 16)))
					}
				}
				continue
			}
			older++
		case "quiet":
			runs, parts := 0, []string{}
			for _, result := range []string{"failed", "passed", "inconclusive"} {
				if n := entry.Results[result]; n > 0 {
					runs += n
					parts = append(parts, fmt.Sprintf("%d %s", n, quietResults[result]))
				}
			}
			line = fmt.Sprintf("%d check %s that changed nothing: %s", runs, plural(runs, "run"), strings.Join(parts, ", "))
		case "pull":
			line = fmt.Sprintf("Mentioned in #%d", entry.Pull)
			if entry.Fixes {
				line = fmt.Sprintf("Opened to fix this: #%d", entry.Pull)
			} else if entry.Inferred {
				line = fmt.Sprintf("Looks like this fixed it: #%d", entry.Pull)
			}
			if entry.Title != "" {
				line += " · " + oneLine(entry.Title)
			}
			if entry.LiveAt == nil {
				line += " · not live yet"
			}
		case "moves":
			line = oneLine(entry.What)
			if len(entry.Moves) > 0 {
				line += " · from " + day(entry.Moves[0].At)
			}
		default:
			line = oneLine(entry.What)
			if entry.By != "" {
				line += " " + oneLine(entry.By)
			}
			if entry.Detail != "" {
				line += " · " + oneLine(entry.Detail)
			}
		}
		b.WriteString(cut(at+line, max(width, 20)) + "\n")
		if entry.Reason != "" {
			b.WriteString(fold(entry.Reason, width-16, strings.Repeat(" ", 14)))
		}
		if entry.ReplacedBy != "" {
			b.WriteString(strings.Repeat(" ", 14) + "Details packrat check show " + entry.Check + "\n")
		}
	}
	if older > 0 {
		fmt.Fprintf(&b, "\nThe %d older %s are their titles alone. packrat issues show %s --json has every one in full.\n", older, plural(older, "update"), id)
	}
	return b.String()
}

func eventText(event query.IssueEvent, width int) string {
	var b strings.Builder
	b.WriteString("=== Latest event " + event.EventID + "\n")
	fmt.Fprintf(&b, "%s", stamp(event.OccurredAt))
	for _, part := range []string{short(event.Release), event.Transaction} {
		if part != "" {
			b.WriteString(" · " + part)
		}
	}
	b.WriteString("\n")
	if event.TraceID != "" {
		b.WriteString("Trace " + event.TraceID + "\n")
	}
	for i := len(event.Exceptions) - 1; i >= 0; i-- {
		exception := event.Exceptions[i]
		b.WriteString("\n" + fold(strings.TrimSpace(exception.Type+": "+exception.Value), width, ""))
		frames := exception.Frames
		shown := 0
		for j := len(frames) - 1; j >= 0 && shown < framesShown; j-- {
			frame := frames[j]
			if frame.InApp != nil && !*frame.InApp {
				continue
			}
			line := "  " + frame.Filename
			if frame.Lineno > 0 {
				line += ":" + strconv.Itoa(frame.Lineno)
			}
			if frame.Function != "" {
				line += " in " + frame.Function
			}
			b.WriteString(cut(line, max(width, 20)) + "\n")
			shown++
		}
	}
	return b.String()
}

func seenAt(at time.Time, release string) string {
	if at.IsZero() {
		return "—"
	}
	if release == "" {
		return stamp(at)
	}
	return stamp(at) + " in " + short(release)
}

func plural(n int, noun string) string {
	if n == 1 {
		return noun
	}
	return noun + "s"
}

// IssueJSON writes one issue as the API answered it.
func IssueJSON(w io.Writer, issue query.Issue) error { return putJSON(w, issue) }

// IssueDetailJSON writes one issue and its latest event as the API answered them.
func IssueDetailJSON(w io.Writer, issue query.IssueDetail) error { return putJSON(w, issue) }

// SeenJSON writes the answer of a PUT …/seen as it was read.
func SeenJSON(w io.Writer, answer any) error { return putJSON(w, answer) }

// IssueListJSON writes the answer of the API as it was read.
func IssueListJSON(w io.Writer, list query.Issues) error { return putJSON(w, list) }

// IssuePrioritised says what a person's own priority made of an issue.
func IssuePrioritised(w io.Writer, issue query.Issue, to string) error {
	line := "Marked " + issue.ID + " " + to + " priority. Packrat rates it so until it reopens."
	if to == "low" {
		line += "\nIt leaves the morning mail and the Inbox."
	}
	if _, err := fmt.Fprintln(w, line); err != nil {
		return fmt.Errorf("writing the answer: %w", err)
	}
	return nil
}

// IssueActed says what became of an issue a member resolved, archived or reopened.
func IssueActed(w io.Writer, issue query.Issue) error {
	var line string
	switch {
	case issue.Status == "resolved":
		line = "Resolved " + issue.ID + "."
	case issue.Status == "archived" && issue.ArchivedUntil == "forever":
		line = "Archived " + issue.ID + " for good."
	case issue.Status == "archived":
		line = "Archived " + issue.ID + " until it escalates."
	default:
		line = "Reopened " + issue.ID + "."
	}
	if issue.Reason != "" {
		line += "\nReason: " + issue.Reason
	}
	if issue.Warning != "" {
		line += "\nWarning: " + issue.Warning
	}
	if _, err := fmt.Fprintln(w, line); err != nil {
		return fmt.Errorf("writing the answer: %w", err)
	}
	return nil
}
