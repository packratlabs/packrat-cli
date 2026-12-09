package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/packratlabs/packrat-cli/internal/query"
	"github.com/packratlabs/packrat-cli/internal/report"
)

const (
	queueUsage     = "packrat queue: specify a command: list, claim, done, log or webhook. Run packrat help queue for details.\n"
	queuePollEvery = time.Minute
	queueLogLines  = 40
)

func runQueue(w world, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("queue", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	app := fs.String("app", w.getenv("PACKRAT_APP"), "")
	asJSON := fs.Bool("json", false, "")
	wait := fs.Bool("wait", false, "")
	ending := fs.String("ending", "", "")
	note := fs.String("note", "", "")
	fix := fs.String("fix", "", "")
	check := fs.String("check", "", "")
	file := fs.String("file", "", "")
	lines := fs.Int("n", queueLogLines, "")
	format := fs.String("format", "", "")
	address := fs.String("url", "", "")
	secretStdin := fs.Bool("secret-stdin", false, "")
	words, err := parseInterleaved(fs, args)
	if err != nil || len(words) == 0 {
		return say(stderr, queueUsage, exitUsage)
	}
	where := query.Where{App: *app, Repo: originRepo(w)}
	switch {
	case words[0] == "list" && len(words) == 1:
		return queueList(w, where, *asJSON, stdout, stderr)
	case words[0] == "claim" && len(words) <= 2:
		ref := ""
		if len(words) == 2 {
			ref = words[1]
		}
		return queueClaim(w, where, ref, *app, *wait, *asJSON, stdout, stderr)
	case words[0] == "webhook":
		return queueWebhook(w, where, words[1:], webhookFlags{format: *format, url: *address, secretStdin: *secretStdin, asJSON: *asJSON}, stdout, stderr)
	case words[0] == "done" && len(words) == 2:
		return queueDone(w, words[1], *app, query.Ending{Ending: *ending, Note: *note, Fix: *fix, Check: *check}, *file, *asJSON, stdout, stderr)
	case words[0] == "log" && len(words) == 1:
		return queueLog(w, *lines, stdout, stderr)
	default:
		return say(stderr, queueUsage, exitUsage)
	}
}

func queueList(w world, where query.Where, asJSON bool, stdout, stderr io.Writer) int {
	const name = "queue list"
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	queue, err := client.Queue(context.Background(), where)
	if err != nil {
		return fail(stderr, name, name+" --app %s", err)
	}
	if asJSON {
		err = report.QueueJSON(stdout, queue)
	} else {
		err = report.Queue(stdout, queue, w.clock())
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	return exitOK
}

// issueShortID is an issue's short id, SHOP-52, in any case.
var issueShortID = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]*-\d+$`)

// queueRef reads what names an item in the queue: a pull request's number or URL, or an issue's short id or page.
func queueRef(w world, ref, app string) (number int, issue string, where query.Where, ok bool) {
	if issueShortID.MatchString(ref) {
		return 0, strings.ToUpper(ref), query.Where{App: app, Repo: originRepo(w)}, true
	}
	if found := issueURL.FindStringSubmatch(ref); found != nil {
		return 0, strings.ToUpper(found[3]), query.Where{App: found[1] + "/" + found[2]}, true
	}
	number, where, ok = pullRef(w, ref, app)
	return number, "", where, ok
}

const queueRefUsage = "packrat %s: %q is not a pull request number or URL, or an issue's short id\n"

// queueClaim claims an item: the one ref names, or the first waiting, failed pull requests before issues. With wait
// and no ref it asks again each minute until there is one: the first answer must be good, so a wrong app or key is
// said at once, and a later failure is asked again. In a Claude Code cloud session it says so, and Packrat links the
// session its webhook started.
func queueClaim(w world, where query.Where, ref, app string, wait, asJSON bool, stdout, stderr io.Writer) int {
	const name = "queue claim"
	number, issue := 0, ""
	if ref != "" {
		var ok bool
		if number, issue, where, ok = queueRef(w, ref, app); !ok {
			return say(stderr, fmt.Sprintf(queueRefUsage, name, ref), exitUsage)
		}
		wait = false
	}
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	remote := w.getenv("CLAUDE_CODE_REMOTE") == "true"
	for first := true; ; first = false {
		claimed, err := client.Claim(context.Background(), where, number, issue, remote)
		switch {
		case err != nil && (first || !wait):
			return fail(stderr, name, name+" --app %s", err)
		case err != nil:
			fmt.Fprintf(stderr, "packrat %s: %v. Asking again in a minute.\n", name, err) //nolint:errcheck // a note on the way
		case claimed.Item != nil:
			logLoop(w, stderr, fmt.Sprintf("claimed %s  %s", claimed.Item.Name(), claimed.Item.Title))
			if asJSON {
				err = report.ClaimedJSON(stdout, claimed)
			} else {
				err = report.Claimed(stdout, *claimed.Item, width(w))
			}
			if err != nil {
				return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
			}
			return exitOK
		case !wait && asJSON:
			if err := report.ClaimedJSON(stdout, claimed); err != nil {
				return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
			}
			return exitOK
		case !wait:
			return say(stdout, "Nothing waits in "+claimed.App+".\n", exitOK)
		case first:
			fmt.Fprintf(stderr, "Nothing waits in %s. Asking again each minute until something does.\n", claimed.App) //nolint:errcheck // a note on the way
		}
		w.sleep(queuePollEvery)
	}
}

// queueDone reports how an agent ended an item, which is what excuses a check, replaces one or moves an issue, and
// logs it.
func queueDone(w world, ref, app string, ending query.Ending, file string, asJSON bool, stdout, stderr io.Writer) int {
	const name = "queue done"
	number, issue, where, ok := queueRef(w, ref, app)
	if !ok {
		return say(stderr, fmt.Sprintf(queueRefUsage, name, ref), exitUsage)
	}
	ending.Ending = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(ending.Ending)), "-", "_")
	endings, allowed := report.PullEndings, "fix, fixed-already, excuse, replace, needs-human"
	if issue != "" {
		endings, allowed = report.IssueEndings, "fix, fixed-already, archive, replace, needs-human"
	}
	if !slices.Contains(endings, ending.Ending) {
		return say(stderr, "packrat "+name+": --ending is one of "+allowed+"\n", exitUsage)
	}
	if strings.TrimSpace(ending.Note) == "" {
		return say(stderr, "packrat "+name+": --note says the cause and what you did, in two plain sentences\n", exitUsage)
	}
	if file != "" {
		var check []byte
		var err error
		if file == "-" {
			check, err = io.ReadAll(w.stdin)
		} else {
			check, err = os.ReadFile(file) // #nosec G304 -- the file the user named
		}
		if err != nil {
			return say(stderr, fmt.Sprintf("packrat %s: reading %s: %v\n", name, file, err), exitUsage)
		}
		if !json.Valid(check) || !bytes.HasPrefix(bytes.TrimSpace(check), []byte("{")) {
			shape := `{"title", "claim", "sql", "pass_when", "fail_when", "min_seen", "window", "at_end"}`
			if issue != "" {
				shape = `{"title", "claim", "sql", "fail_when", "min_seen", "lookback"}, the fields to change`
			}
			return say(stderr, fmt.Sprintf("packrat %s: %s holds one check as JSON: %s\n", name, file, shape), exitUsage)
		}
		ending.NewCheck = json.RawMessage(check)
	}
	client, err := waiting(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	id := issue
	if id == "" {
		id = strconv.Itoa(number)
	}
	ended, err := client.End(context.Background(), id, where, ending)
	if err != nil {
		return fail(stderr, name, name+" "+ref+" --app %s", err)
	}
	line := fmt.Sprintf("ended   %s  %s", report.EndedName(ended), report.Endings[ended.Ending])
	if changed := report.Changed(ended); changed != "" {
		line += " · " + changed
	}
	logLoop(w, stderr, line, ended.Note)
	if asJSON {
		err = report.EndedJSON(stdout, ended)
	} else {
		err = report.Ended(stdout, ended)
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	if ended.Warning != "" {
		return say(stderr, fmt.Sprintf("packrat %s: warning: %s\n", name, ended.Warning), exitOK)
	}
	return exitOK
}

func queueLog(w world, lines int, stdout, stderr io.Writer) int {
	const name = "queue log"
	path, err := loopLogPath(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	text, err := os.ReadFile(path) // #nosec G304 -- the log this command writes
	if errors.Is(err, os.ErrNotExist) {
		return say(stdout, "Nothing is logged in this repository yet. The log is "+path+"\n", exitOK)
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	kept := strings.Split(strings.TrimRight(string(text), "\n"), "\n")
	if lines > 0 && len(kept) > lines {
		kept = kept[len(kept)-lines:]
	}
	return say(stdout, strings.Join(kept, "\n")+"\n", exitOK)
}

// loopLogPath is the log of what agents claimed and how each ended: a file inside .git, beside the checks drafts, so
// it is never committed and the main checkout and the loop's worktree share it.
func loopLogPath(w world) (string, error) {
	if w.program == nil {
		return "", errors.New("run it in a git checkout: the log is kept inside .git")
	}
	common, err := w.program("git", "rev-parse", "--path-format=absolute", "--git-common-dir")
	common = strings.TrimSpace(common)
	if err != nil || common == "" {
		return "", errors.New("run it in a git checkout: the log is kept inside .git")
	}
	return filepath.Join(common, "packrat", "loop.log"), nil
}

// logLoop appends one entry: the time and what happened, then each further line under it. A log that cannot be
// written is said, and does not fail the command: Packrat has already made the change.
func logLoop(w world, stderr io.Writer, what string, more ...string) {
	entry := w.clock().Format("2006-01-02 15:04") + "  " + what + "\n"
	for _, line := range more {
		if line = strings.Join(strings.Fields(line), " "); line != "" {
			entry += strings.Repeat(" ", 26) + line + "\n"
		}
	}
	path, err := loopLogPath(w)
	if err == nil {
		err = appendTo(path, entry)
	}
	if err != nil {
		fmt.Fprintf(stderr, "packrat queue: could not write the loop's log: %v\n", err) //nolint:errcheck // a note on the way
	}
}

func appendTo(path, text string) (err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fmt.Errorf("making %s: %w", filepath.Dir(path), err)
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) // #nosec G304 -- the log inside .git
	if err != nil {
		return fmt.Errorf("opening %s: %w", path, err)
	}
	defer func() {
		if closeErr := file.Close(); err == nil && closeErr != nil {
			err = fmt.Errorf("closing %s: %w", path, closeErr)
		}
	}()
	if _, err := file.WriteString(text); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

// clock is the time now, or the test's.
func (w world) clock() time.Time {
	if w.now != nil {
		return w.now()
	}
	return time.Now()
}
