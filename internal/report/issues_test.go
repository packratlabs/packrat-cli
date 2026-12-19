package report

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/packratlabs/packrat-cli/internal/query"
)

func TestIssueShowProgress(t *testing.T) {
	t.Parallel()
	taken := time.Date(2026, 12, 19, 13, 5, 30, 0, time.UTC)
	ended := taken.Add(6 * time.Minute)
	live := time.Date(2026, 12, 19, 14, 19, 0, 0, time.UTC)
	const session = "https://claude.ai/code/session_01A"
	for _, test := range []struct {
		name     string
		progress *query.Progress
		want     string
		queue    string
	}{
		{name: "an issue nobody took has no row"},
		{name: "an agent holds it", progress: &query.Progress{State: "working", Agent: "Claude Code", RunURL: session, TakenAt: &taken},
			want: "Fix         in progress: Claude Code claimed it 2026-12-19 13:05 UTC\n            " + session + "\n"},
		{name: "a local loop has no session", progress: &query.Progress{State: "working", Agent: "Claude Code", TakenAt: &taken},
			want: "Fix         in progress: Claude Code claimed it 2026-12-19 13:05 UTC\n"},
		{name: "a fix is ready", progress: &query.Progress{State: "ready", Fix: 537, TakenAt: &taken, EndedAt: &ended, Ending: "fix", Note: "The batch is kept."},
			want: "Fix         ready to review: PR #537\n", queue: "\n=== Queue\nAn agent ended it 2026-12-19 13:11 UTC: fix #537. The batch is kept.\n"},
		{name: "its fix is live", progress: &query.Progress{State: "resolved", Fix: 537, FixLiveAt: &live}, want: "Fix         PR #537, live 2026-12-19 14:19 UTC\n"},
		{name: "a person resolved it", progress: &query.Progress{State: "resolved"}},
		{name: "an agent handed it to a person", progress: &query.Progress{TakenAt: &taken, EndedAt: &ended, Ending: "needs_human", Note: "Raise the limit?"},
			queue: "\n=== Queue\nAn agent ended it 2026-12-19 13:11 UTC: human needed. Raise the limit?\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			issue := query.IssueDetail{Issue: query.Issue{ID: "SHOP-3", Title: "Uploads fail", Status: "unresolved", Severity: "high"}, Progress: test.progress}
			var out bytes.Buffer
			if err := IssueShow(&out, issue, 100); err != nil {
				t.Fatal(err)
			}
			if want := "Severity    high\n" + test.want + "Events"; !strings.Contains(out.String(), want) {
				t.Errorf("got\n%s\nwant it to hold\n%s", out.String(), want)
			}
			if got := strings.Contains(out.String(), "=== Queue"); got != (test.queue != "") || !strings.Contains(out.String(), test.queue) {
				t.Errorf("got\n%s\nwant the queue section\n%s", out.String(), test.queue)
			}
		})
	}
}
