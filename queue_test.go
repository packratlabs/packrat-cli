package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/packratlabs/packrat-cli/internal/auth"
)

const queueItem = `{"kind":"pull","number":482,"title":"Cache the cart total","app":"shop/production","repository":"acme/shop","verdict":"partly",` +
	`"deployed_at":"2026-10-14T16:02:00Z","version":"9f2c41e8aa","judged_at":"2026-10-15T16:05:00Z","evidence":"The cart is faster failed: p95 410 ms.","taken_at":null,` +
	`"issues":[{"id":"SHOP-41","link":"opened","status":"unresolved"}],` +
	`"failed_checks":[{"id":"chk_1","title":"The cart is faster","claim":"The p95 of GET /cart is under 300 ms.","expected":"The cart loads in under 300 ms.",` +
	`"instead":"It took 410 ms.","outcome":"seen 900, p95_ms 410","source":"follow_up","sql":"select 1","fail_when":"p95_ms >= 300"}]}`

const issueItem = `{"kind":"issue","id":"SHOP-52","title":"Checkout times out for large carts","app":"shop/production","repository":"acme/shop",` +
	`"issue_kind":"detected","severity":"high","summary":"Shoppers with more than 40 items can't check out.","status":"unresolved","substatus":"regressed",` +
	`"fix":"Needs investigation","fix_how":"Find what the cart query waits on.","first_seen_at":"2026-10-02T09:00:00Z","last_seen_at":"2026-10-16T09:10:00Z",` +
	`"taken_at":null,"state":"queued","check":{"id":"chk_3","title":"Large carts check out","claim":"No checkout of a large cart times out.","latest":"failed"}}`

// fakeQueue answers /queue the way query.packrat.sh does. The app named picks what the queue holds: "later" is empty
// twice before it has a pull request, and "flaky" fails once in between.
func fakeQueue(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	var asked []string
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("reading the request: %v", err)
		}
		asked = append(asked, r.Method+" "+r.URL.RequestURI()+" "+strings.TrimSpace(string(body)))
		answer := func(code int, text string) {
			w.WriteHeader(code)
			if _, err := w.Write([]byte(text)); err != nil {
				t.Errorf("answering: %v", err)
			}
		}
		app := r.URL.Query().Get("app")
		empty := map[string]string{"empty": `{"app":"empty/production","item":null,"waiting":0}`, "later": `{"app":"later/production","item":null,"waiting":0}`,
			"flaky": `{"app":"flaky/production","item":null,"waiting":0}`}[app]
		taken := `{"app":"shop/production","item":` + queueItem + `,"waiting":1}`
		switch {
		case r.Header.Get("Authorization") != "Bearer "+loginKey:
			answer(401, "")
		case r.URL.Path == "/queue" && app == "empty":
			answer(200, `{"app":"empty/production","waiting":[],"taken":[]}`)
		case r.URL.Path == "/queue" && app == "waiting":
			answer(200, `{"app":"waiting/production","waiting":[],"taken":[],"loop":{"kind":"local","state":"waiting","machine":"derek-mbp","seen_at":"2026-10-16T09:29:00Z"}}`)
		case r.URL.Path == "/queue" && app == "working":
			answer(200, `{"app":"working/production","waiting":[],"taken":[],"loop":{"kind":"local","state":"working","machine":"derek-mbp","item":"SHOP-52","seen_at":"2026-10-16T09:10:00Z"}}`)
		case r.URL.Path == "/queue" && app == "stopped":
			answer(200, `{"app":"stopped/production","waiting":[`+issueItem+`],"taken":[],"loop":{"kind":"local","state":"stopped","machine":"derek-mbp","seen_at":"2026-10-16T07:20:00Z"}}`)
		case r.URL.Path == "/queue" && app == "noloop":
			answer(200, `{"app":"noloop/production","waiting":[`+issueItem+`],"taken":[],"loop":{"kind":"none"}}`)
		case r.URL.Path == "/queue" && app == "cloud":
			answer(200, `{"app":"cloud/production","waiting":[],"taken":[],"loop":{"kind":"webhook","sent_at":"2026-10-16T06:30:00Z"}}`)
		case r.URL.Path == "/queue":
			sent := strings.Replace(strings.Replace(queueItem, `"number":482`, `"number":5`, 1), `"taken_at":null`,
				`"taken_at":null,"state":"sent","delivery":{"id":"dlv_1","status":"received","response_code":200,"sent_at":"2026-10-16T09:20:00Z"}`, 1)
			failed := strings.Replace(strings.Replace(queueItem, `"number":482`, `"number":6`, 1), `"taken_at":null`,
				`"taken_at":null,"state":"queued","delivery":{"id":"dlv_2","status":"failed","response_code":401,"sent_at":"2026-10-16T09:25:00Z"}`, 1)
			claimed := strings.Replace(strings.Replace(queueItem, `"number":482`, `"number":9`, 1), `"taken_at":null`,
				`"taken_at":"2026-10-16T09:00:00Z","state":"claimed","claimed_at":"2026-10-16T09:00:00Z","agent":"Claude Code","run_url":"https://claude.ai/code/session_1"`, 1)
			answer(200, `{"app":"shop/production","waiting":[`+queueItem+`,`+sent+`,`+failed+`,`+issueItem+`],"taken":[`+claimed+`]}`)
		case r.URL.Path == "/queue/claim" && r.Method == http.MethodPost && strings.Contains(string(body), `"issue":"SHOP-52"`):
			answer(200, `{"app":"shop/production","item":`+issueItem+`,"waiting":0}`)
		case r.URL.Path == "/queue/claim" && r.Method == http.MethodPost && strings.Contains(string(body), `"pull":9`):
			answer(409, `{"type":"error","message":"#9 was claimed by another agent 14 minutes ago."}`)
		case r.URL.Path == "/queue/claim" && r.Method == http.MethodPost && strings.Contains(string(body), `"pull":7`):
			answer(404, `{"type":"error","message":"#7 is not in the queue for shop/production."}`)
		case r.URL.Path == "/queue/claim" && r.Method == http.MethodPost:
			calls++
			switch {
			case app == "down", app == "flaky" && calls == 2:
				answer(500, `{"message":"the database is restarting"}`)
			case app == "empty", (app == "later" || app == "flaky") && calls < 3:
				answer(200, empty)
			default:
				answer(200, taken)
			}
		case r.URL.Path == "/queue/482" && r.Method == http.MethodPut && strings.Contains(string(body), `"ending":"fix"`):
			answer(200, `{"app":"shop/production","pull":482,"ending":"fix","note":"The job ran a query for each table. It now reads the rows once.","fix":"#490","state":"partly"}`)
		case r.URL.Path == "/queue/482" && strings.Contains(string(body), `"ending":"excuse"`):
			answer(200, `{"app":"shop/production","pull":482,"ending":"excuse","note":"The target assumed a warm cache.","state":"confirmed","excused":"chk_1"}`)
		case r.URL.Path == "/queue/482" && strings.Contains(string(body), `"ending":"replace"`):
			answer(200, `{"app":"shop/production","pull":482,"ending":"replace","note":"A timing limit did not test it.","state":"pending","excused":"chk_1","added":"chk_2","warning":"it already passes on the 1d before now"}`)
		case r.URL.Path == "/queue/SHOP-52" && strings.Contains(string(body), `"ending":"fixed_already"`):
			answer(200, `{"app":"shop/production","issue":"SHOP-52","ending":"fixed_already","note":"The timeout was raised.","fix":"#640","status":"resolved"}`)
		case r.URL.Path == "/queue/482":
			answer(422, `{"type":"error","message":"#482 already ended as fix."}`)
		default:
			answer(404, "")
		}
	}))
	t.Cleanup(server.Close)
	return server, &asked
}

func TestQueue(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		stdin   string
		logged  string // what the log holds before the command
		code    int
		stdout  string
		stderr  string
		request string
		log     string // what the log holds after, in full
		slept   int
		none    bool
		env     map[string]string
	}{
		{name: "list shows each pull request's state", args: []string{"queue", "list"}, code: 0,
			stdout: "=== shop/production queue\n\nITEM     WHY             STATE                                       TITLE\n" +
				"#482     worked in part  queued                                      Cache the cart total\n" +
				"#5       worked in part  sent 2026-10-16 09:20 UTC                   Cache the cart total\n" +
				"#6       worked in part  queued · webhook failed (401)               Cache the cart total\n" +
				"SHOP-52  high priority   queued                                      Checkout times out for large carts\n" +
				"#9       worked in part  claimed 2026-10-16 09:00 UTC · Claude Code  Cache the cart total\n",
			request: "GET /queue?repo=acme%2Fshop"},
		{name: "list of an empty queue", args: []string{"queue", "list", "--app", "empty"}, code: 0, stdout: "Nothing waits for an agent.\n", request: "GET /queue?app=empty"},
		{name: "list says a local loop is waiting", args: []string{"queue", "list", "--app", "waiting"}, code: 0,
			stdout: "Nothing waits for an agent.\n\n↻ A loop on derek-mbp is waiting.\n"},
		{name: "list says what a local loop is working on", args: []string{"queue", "list", "--app", "working"}, code: 0,
			stdout: "↻ A loop on derek-mbp is working on SHOP-52.\n"},
		{name: "list says when a local loop stopped, and how to start it again", args: []string{"queue", "list", "--app", "stopped"}, code: 0,
			stdout: "\nThe loop on derek-mbp stopped 2 hours ago. To start it again, run this in a terminal tab of its own, in the repository:\n\n  claude --worktree packloop \"/packrat:loop\"\n"},
		{name: "list says how to start a loop when something waits and none runs", args: []string{"queue", "list", "--app", "noloop"}, code: 0,
			stdout: "\nNo loop is running. To start one, run this in a terminal tab of its own, in the repository:\n\n  claude --worktree packloop \"/packrat:loop\"\n"},
		{name: "list says the webhook starts a cloud session", args: []string{"queue", "list", "--app", "cloud"}, code: 0,
			stdout: "↻ A cloud session starts for each item. Last sent 3 hours ago.\n"},
		{name: "list as JSON", args: []string{"queue", "list", "--json"}, code: 0, stdout: `"expected": "The cart loads in under 300 ms."`},
		{name: "claim prints the pull request and logs it", args: []string{"queue", "claim"}, code: 0,
			stdout:  "Claimed #482 Cache the cart total · worked in part\n\n=== #482 Cache the cart total\nshop/production\n\nDeploy    9f2c41e8, live 2026-10-14 16:02 UTC\nVerdict   worked in part\n\nFailed    chk_1  The cart is faster\n\nClaim\n  The p95 of GET /cart is under 300 ms.\n\nExpected\n  The cart loads in under 300 ms.\n\nInstead\n  It took 410 ms.\n\nOutcome\n  seen 900, p95_ms 410\n\nIssues\n  SHOP-41  opened, unresolved\n\nReport how it ends with packrat queue done 482.",
			request: "POST /queue/claim?repo=acme%2Fshop {}", log: "2026-10-16 09:30  claimed #482  Cache the cart total\n"},
		{name: "claim names the pull request it was started for", args: []string{"queue", "claim", "482"}, code: 0, stdout: "Claimed #482",
			request: `POST /queue/claim?repo=acme%2Fshop {"pull":482}`, log: "2026-10-16 09:30  claimed #482  Cache the cart total\n"},
		{name: "claim in a Claude Code cloud session says so", args: []string{"queue", "claim", "https://github.com/acme/shop/pull/482"}, env: map[string]string{"CLAUDE_CODE_REMOTE": "true"},
			code: 0, stdout: "Claimed #482", request: `POST /queue/claim?repo=acme%2Fshop {"pull":482,"remote":true}`, log: "2026-10-16 09:30  claimed #482  Cache the cart total\n"},
		{name: "claim of an issue by its short id prints it and logs it", args: []string{"queue", "claim", "shop-52"}, code: 0,
			stdout: "Claimed SHOP-52 Checkout times out for large carts · high priority\n\n=== SHOP-52 Checkout times out for large carts\nshop/production\n\n" +
				"Priority  high\nStatus    unresolved, regressed\nSeen      2026-10-16 09:10 UTC, first 2026-10-02 09:00 UTC\nFix       Needs investigation\n\n" +
				"Summary\n  Shoppers with more than 40 items can't check out.\n\nLikely fix\n  Find what the cart query waits on.\n\n" +
				"Check     chk_3  Large carts check out, failed on its last run\n\nClaim\n  No checkout of a large cart times out.\n\n" +
				"Read more with packrat issues show SHOP-52. Report how it ends with packrat queue done SHOP-52.",
			request: `POST /queue/claim?repo=acme%2Fshop {"issue":"SHOP-52"}`, log: "2026-10-16 09:30  claimed SHOP-52  Checkout times out for large carts\n"},
		{name: "claim of one another agent has fails with Packrat's sentence", args: []string{"queue", "claim", "9"}, code: 1,
			stderr: "packrat queue claim: #9 was claimed by another agent 14 minutes ago.\n"},
		{name: "claim of one not in the queue fails with Packrat's sentence", args: []string{"queue", "claim", "7"}, code: 1,
			stderr: "packrat queue claim: #7 is not in the queue for shop/production.\n"},
		{name: "claim needs a pull request", args: []string{"queue", "claim", "main"}, code: 2, stderr: "is not a pull request number or URL, or an issue's short id", none: true},
		{name: "claim as JSON is the API's answer", args: []string{"queue", "claim", "--json"}, code: 0, stdout: `"waiting": 1`, log: "2026-10-16 09:30  claimed #482  Cache the cart total\n"},
		{name: "claim with nothing waiting says so", args: []string{"queue", "claim", "--app", "empty"}, code: 0, stdout: "Nothing waits in empty/production.\n"},
		{name: "claim with nothing waiting, as JSON", args: []string{"queue", "claim", "--app", "empty", "--json"}, code: 0, stdout: `"item": null`},
		{name: "claim --wait asks each minute until one waits", args: []string{"queue", "claim", "--wait", "--app", "later"}, code: 0, stdout: "=== #482 Cache the cart total",
			stderr: "Nothing waits in later/production. Asking again each minute until something does.\n", slept: 2, log: "2026-10-16 09:30  claimed #482  Cache the cart total\n"},
		{name: "claim --wait asks again after a failure", args: []string{"queue", "claim", "--wait", "--app", "flaky"}, code: 0, stdout: "=== #482",
			stderr: "the database is restarting. Asking again in a minute.\n", slept: 2, log: "2026-10-16 09:30  claimed #482  Cache the cart total\n"},
		{name: "claim --wait gives up when the first answer fails", args: []string{"queue", "claim", "--wait", "--app", "down"}, code: 1, stderr: "packrat queue claim: ", slept: 0},
		{name: "done with a fix names it and logs the note", args: []string{"queue", "done", "482", "--ending", "fix", "--fix", "#490", "--note", "The job ran a query for each table.\nIt now reads the rows once."},
			logged: "2026-10-16 09:00  claimed #482  Cache the cart total\n", code: 0, stdout: "Ended #482 in shop/production: fix.\n#490.\n",
			request: `PUT /queue/482?repo=acme%2Fshop {"ending":"fix","note":"The job ran a query for each table.\nIt now reads the rows once.","fix":"#490"}`,
			log:     "2026-10-16 09:00  claimed #482  Cache the cart total\n2026-10-16 09:30  ended   #482  fix · #490\n                          The job ran a query for each table. It now reads the rows once.\n"},
		{name: "done with an issue sends its short id and says what changed", args: []string{"queue", "done", "SHOP-52", "--ending", "fixed-already", "--fix", "#640", "--note", "The timeout was raised."},
			code: 0, stdout: "Ended SHOP-52 in shop/production: fixed already.\n#640 · now resolved.\n",
			request: `PUT /queue/SHOP-52?repo=acme%2Fshop {"ending":"fixed_already","note":"The timeout was raised.","fix":"#640"}`,
			log:     "2026-10-16 09:30  ended   SHOP-52  fixed already · #640 · now resolved\n                          The timeout was raised.\n"},
		{name: "done with an issue takes archive and not excuse", args: []string{"queue", "done", "SHOP-52", "--ending", "excuse", "--note", "x"}, code: 2,
			stderr: "--ending is one of fix, fixed-already, archive, replace, needs-human", none: true},
		{name: "done with a pull request does not take archive", args: []string{"queue", "done", "482", "--ending", "archive", "--note", "x"}, code: 2,
			stderr: "--ending is one of fix, fixed-already, excuse, replace, needs-human", none: true},
		{name: "done excusing the check says what changed", args: []string{"queue", "done", "https://github.com/acme/shop/pull/482", "--ending", "excuse", "--check", "chk_1", "--note", "The target assumed a warm cache."},
			code: 0, stdout: "Ended #482 in shop/production: excuse the check.\nExcused chk_1 · now worked.\n",
			request: `PUT /queue/482?repo=acme%2Fshop {"ending":"excuse","note":"The target assumed a warm cache.","check":"chk_1"}`,
			log:     "2026-10-16 09:30  ended   #482  excuse the check · excused chk_1 · now worked\n                          The target assumed a warm cache.\n"},
		{name: "done replacing the check sends the new one", args: []string{"queue", "done", "482", "--app", "shop", "--ending", "replace", "--file", "-", "--note", "A timing limit did not test it."},
			stdin: `{"title":"The sync finishes"}`, code: 0, stdout: "Excused chk_1 · added chk_2 · now pending.\n", stderr: "warning: it already passes on the 1d before now",
			request: `PUT /queue/482?app=shop&repo=acme%2Fshop {"ending":"replace","note":"A timing limit did not test it.","new_check":{"title":"The sync finishes"}}`,
			log:     "2026-10-16 09:30  ended   #482  replace the check · excused chk_1 · added chk_2 · now pending\n                          A timing limit did not test it.\n"},
		{name: "done as JSON is the API's answer", args: []string{"queue", "done", "482", "--ending", "excuse", "--note", "The target assumed a warm cache.", "--json"}, code: 0, stdout: `"excused": "chk_1"`,
			log: "2026-10-16 09:30  ended   #482  excuse the check · excused chk_1 · now worked\n                          The target assumed a warm cache.\n"},
		{name: "done with fixed-already sends the ending with an underscore", args: []string{"queue", "done", "482", "--ending", "fixed-already", "--fix", "e50e12be", "--note", "x"}, code: 1,
			stderr: "#482 already ended as fix.", request: `{"ending":"fixed_already","note":"x","fix":"e50e12be"}`},
		{name: "done that Packrat refuses changes no log", args: []string{"queue", "done", "482", "--ending", "needs-human", "--note", "A product decision."}, code: 1,
			stderr: "answered 422: #482 already ended as fix.", request: `{"ending":"needs_human","note":"A product decision."}`},
		{name: "done needs a known ending", args: []string{"queue", "done", "482", "--ending", "merged", "--note", "x"}, code: 2, stderr: "--ending is one of fix, fixed-already, excuse, replace, needs-human", none: true},
		{name: "done needs a note", args: []string{"queue", "done", "482", "--ending", "fix", "--fix", "#490"}, code: 2, stderr: "--note says the cause", none: true},
		{name: "done needs one check as JSON", args: []string{"queue", "done", "482", "--ending", "replace", "--file", "-", "--note", "x"}, stdin: "[]", code: 2, stderr: "holds one check as JSON", none: true},
		{name: "done needs a pull request", args: []string{"queue", "done", "main", "--ending", "fix", "--note", "x"}, code: 2, stderr: "is not a pull request number or URL", none: true},
		{name: "log prints the end of the file", args: []string{"queue", "log", "-n", "2"}, logged: "one\ntwo\nthree\n", code: 0, stdout: "two\nthree\n", none: true, log: "one\ntwo\nthree\n"},
		{name: "log with nothing logged says where it is kept", args: []string{"queue", "log"}, code: 0, stdout: "Nothing is logged in this repository yet. The log is ", none: true},
		{name: "queue needs a command", args: []string{"queue"}, code: 2, stderr: "specify a command: list, claim, done, log or webhook", none: true},
		{name: "queue takes no other command", args: []string{"queue", "next"}, code: 2, stderr: "specify a command: list, claim, done, log or webhook", none: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server, asked := fakeQueue(t)
			env := map[string]string{"PACKRAT_QUERY_URL": server.URL, "PACKRAT_URL": server.URL}
			for name, value := range tc.env {
				env[name] = value
			}
			store := auth.Store{Dir: t.TempDir()}
			if err := store.Save(auth.SignIn{Email: "dana@example.com", Key: "key_1", Token: loginKey}); err != nil {
				t.Fatalf("saving the sign-in: %v", err)
			}
			common := t.TempDir()
			logPath := filepath.Join(common, "packrat", "loop.log")
			if tc.logged != "" {
				if err := os.MkdirAll(filepath.Dir(logPath), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(logPath, []byte(tc.logged), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			slept := 0
			w := world{getenv: func(name string) string { return env[name] }, store: store, stdin: strings.NewReader(tc.stdin), http: &http.Client{}, slow: &http.Client{},
				sleep: func(d time.Duration) {
					if d != time.Minute {
						t.Errorf("slept %s, want a minute", d)
					}
					slept++
				},
				hostname: func() (string, error) { return "laptop", nil }, origin: func() string { return "git@github.com:acme/shop.git" },
				now:     func() time.Time { return time.Date(2026, 10, 16, 9, 30, 0, 0, time.UTC) },
				program: func(string, ...string) (string, error) { return common + "\n", nil }}
			var stdout, stderr bytes.Buffer

			code := runIn(w, tc.args, &stdout, &stderr)

			if code != tc.code {
				t.Errorf("exit %d, want %d (stderr: %s)", code, tc.code, stderr.String())
			}
			if !strings.Contains(stdout.String(), tc.stdout) {
				t.Errorf("stdout lacks %q:\n%s", tc.stdout, stdout.String())
			}
			if !strings.Contains(stderr.String(), tc.stderr) {
				t.Errorf("stderr lacks %q:\n%s", tc.stderr, stderr.String())
			}
			if strings.Contains(stdout.String()+stderr.String(), loginKey) {
				t.Errorf("a key was printed:\n%s%s", stdout.String(), stderr.String())
			}
			all := strings.Join(*asked, "\n")
			if tc.request != "" && !strings.Contains(all, tc.request) {
				t.Errorf("no request %q in:\n%s", tc.request, all)
			}
			if tc.none && len(*asked) > 0 {
				t.Errorf("asked Packrat when it must not:\n%s", all)
			}
			if slept != tc.slept {
				t.Errorf("slept %d times, want %d", slept, tc.slept)
			}
			logged, err := os.ReadFile(logPath) // #nosec G304 -- the test's own file
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			want := tc.log
			if want == "" {
				want = tc.logged
			}
			if string(logged) != want {
				t.Errorf("the log holds:\n%s\nwant:\n%s", logged, want)
			}
		})
	}
}

// Outside a git checkout there is nowhere to keep the log: the ending still reaches Packrat, and the command says the
// log was not written.
func TestQueueOutsideAGitCheckout(t *testing.T) {
	server, asked := fakeQueue(t)
	env := map[string]string{"PACKRAT_QUERY_URL": server.URL, "PACKRAT_URL": server.URL}
	store := auth.Store{Dir: t.TempDir()}
	if err := store.Save(auth.SignIn{Email: "dana@example.com", Key: "key_1", Token: loginKey}); err != nil {
		t.Fatalf("saving the sign-in: %v", err)
	}
	w := world{getenv: func(name string) string { return env[name] }, store: store, stdin: strings.NewReader(""), http: &http.Client{}, slow: &http.Client{},
		sleep: func(time.Duration) {}, origin: func() string { return "" }}
	var stdout, stderr bytes.Buffer

	code := runIn(w, []string{"queue", "done", "482", "--app", "shop", "--ending", "excuse", "--note", "The target assumed a warm cache."}, &stdout, &stderr)

	if code != exitOK || !strings.Contains(stdout.String(), "Excused chk_1") {
		t.Errorf("exit %d, stdout %q", code, stdout.String())
	}
	if !strings.Contains(stderr.String(), "could not write the loop's log: run it in a git checkout") {
		t.Errorf("stderr lacks the note about the log:\n%s", stderr.String())
	}
	if len(*asked) != 1 {
		t.Errorf("asked %d times, want 1", len(*asked))
	}
}
