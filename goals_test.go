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

const (
	goalSearch = `{"goal":"cb-search","id":"gol_x1","name":"Search finds what a member typed","for":"Signed-in members who know what they want",` +
		`"status":"active","reason":null,"decision_rule":"under 30% return by Jan 4: stop widening reach","focus":true,"pull_count":14,"last_pull_at":"2026-12-08T18:54:00Z",` +
		`"measures":[{"id":"gms_x1","kind":"success","what":"Searchers who click a result within 30 minutes","target":"value >= 0.75","add":null,"readable":true,` +
		`"weeks":[{"week":"2026-11-23","value":0.5,"seen":25},{"week":"2026-11-30","value":0.5,"seen":28},{"week":"2026-12-07","value":0.59,"seen":39}],"latest":0.59,"trend":"moving","met":false},` +
		`{"id":"gms_x2","kind":"return","what":"Searchers who search again within a week","target":"value >= 0.3","add":"a span attribute search.member_id on SearchController#index","readable":false,"weeks":[],"latest":null,"trend":"unread","met":false},` +
		`{"id":"gms_x3","kind":"guardrail","what":"Search p95 in ms","target":"value < 800","add":null,"readable":true,"weeks":[{"week":"2026-12-07","value":412,"seen":900}],"latest":412,"trend":"flat","met":true}]}`
	goalTags = `{"goal":"cb-tags","id":"gol_x2","name":"Tags group a member's colors","for":"Members with over 50 colors","status":"met","reason":"Held three weeks.","decision_rule":null,` +
		`"focus":false,"pull_count":1,"last_pull_at":null,"measures":[]}`
	goalShown = `{"goal":"cb-search","id":"gol_x1","name":"Search finds what a member typed","for":"Signed-in members","status":"active","reason":null,"decision_rule":null,"focus":true,"pull_count":1,"last_pull_at":"2026-12-08T18:54:00Z",` +
		`"measures":[{"id":"gms_x1","kind":"success","what":"Searchers who click a result","sql":"SELECT 0.59 AS value, 39 AS seen","target":"value >= 0.75","add":null,"readable":true,"weeks":[{"week":"2026-12-07","value":0.59,"seen":39}],"latest":0.59,"trend":"moving","met":false}],` +
		`"pulls":[{"number":663,"title":"Rank exact names first","live_at":"2026-12-08T18:54:00Z","state":"confirmed","measure":"success","outcome":"Retyped searches fall from 40% to under 30% within two weeks.","outcome_result":"not_moved","outcome_note":"Still 38%.","outcome_with":[646]}]}`
	pullWithGoal = `{"app":"colorbook/production","pull":663,"state":"confirmed","analysed":true,"repository":"acme/colorbook","deploys":[],"checks":[],` +
		`"goal":"cb-search","goal_name":"Search finds what a member typed","goal_measure":"success","outcome":"Retyped searches fall from 40% to under 30% within two weeks.","outcome_result":"moved","outcome_note":"Down to 24%."}`
)

// fakeGoals answers the goals endpoints of query.packrat.sh, and keeps each request.
func fakeGoals(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("reading the request: %v", err)
		}
		asked = append(asked, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("Content-Type")+" "+strings.TrimSpace(string(body)))
		answer := func(code int, text string) {
			w.WriteHeader(code)
			if _, err := w.Write([]byte(text)); err != nil {
				t.Errorf("answering: %v", err)
			}
		}
		if r.Header.Get("Authorization") != "Bearer "+loginKey {
			answer(401, "")
			return
		}
		route := r.Method + " " + r.URL.Path
		switch {
		case route == "GET /goals" && r.URL.Query().Get("app") == "empty/production":
			answer(200, `{"app":"empty/production","goals":[]}`)
		case route == "GET /goals":
			answer(200, `{"app":"colorbook/production","goals":[`+goalSearch+`,`+goalTags+`]}`)
		case route == "GET /goals/cb-search":
			answer(200, goalShown)
		case route == "GET /goals/nope":
			answer(404, `{"type":"error","message":"colorbook/production has no goal nope. Its goals: cb-search, cb-tags."}`)
		case route == "POST /goals" && strings.Contains(string(body), `"cb-search"`):
			answer(409, `{"type":"error","message":"colorbook/production already has a goal cb-search."}`)
		case route == "POST /goals":
			answer(201, goalShown)
		case route == "PATCH /goals/cb-search" && strings.Contains(string(body), `"met"`):
			answer(200, strings.Replace(strings.Replace(goalShown, `"status":"active"`, `"status":"met"`, 1), `"reason":null`, `"reason":"Held three weeks."`, 1))
		case route == "PATCH /goals/cb-search" && strings.Contains(string(body), `"dropped"`):
			answer(200, strings.Replace(goalShown, `"status":"active"`, `"status":"dropped"`, 1))
		case route == "PATCH /goals/cb-search":
			answer(200, goalShown)
		case route == "POST /goals/cb-search/measures":
			answer(200, goalShown)
		case route == "POST /goal_measures/gms_x1/replace":
			answer(200, goalShown)
		case route == "PATCH /pulls/663/goal" && strings.Contains(string(body), `"goal":null`):
			answer(200, `{"app":"colorbook/production","pull":663,"goal":null,"measure":null,"outcome":null}`)
		case route == "PATCH /pulls/663/goal":
			answer(200, `{"app":"colorbook/production","pull":663,"goal":"cb-search","measure":"success","outcome":"Searchers who click a result rise from 59% to 70% within two weeks."}`)
		case route == "GET /pulls/663":
			answer(200, pullWithGoal)
		default:
			answer(404, "")
		}
	}))
	t.Cleanup(server.Close)
	return server, &asked
}

func TestGoals(t *testing.T) {
	dir := t.TempDir()
	goalFile := filepath.Join(dir, "goal.json")
	if err := os.WriteFile(goalFile, []byte(`{"goal":"cb-colors","name":"Colors","measures":[]}`), 0o600); err != nil {
		t.Fatalf("writing the goal: %v", err)
	}
	notJSON := filepath.Join(dir, "goal.txt")
	if err := os.WriteFile(notJSON, []byte(`goal: cb-colors`), 0o600); err != nil {
		t.Fatalf("writing the goal: %v", err)
	}
	tests := []struct {
		name    string
		args    []string
		stdin   string
		code    int
		stdout  []string
		stderr  string
		request string
		none    bool
	}{
		{name: "goals lists each goal and its measures", args: []string{"goals"}, code: 0,
			stdout: []string{"=== Goals of colorbook/production\n",
				"◆ Search finds what a member typed   cb-search · 14 pull requests · last 2026-12-08\n",
				"    success    59%  target value >= 0.75  moving\n",
				"    return     —    target value >= 0.3   unread   add: a span attribute search.member_id on SearchController#index\n",
				"    guardrail  412  target value < 800    flat\n",
				"  Tags group a member's colors   cb-tags · 1 pull request · met\n"},
			request: "GET /goals?repo=acme%2Fcolorbook"},
		{name: "list is the same", args: []string{"goals", "list", "--app", "colorbook/production"}, code: 0, request: "GET /goals?app=colorbook%2Fproduction"},
		{name: "--all asks for dropped goals too", args: []string{"goals", "--all"}, code: 0, request: "GET /goals?all=1&repo=acme%2Fcolorbook"},
		{name: "an app with no goals says how to add one", args: []string{"goals", "--app", "empty/production"}, code: 0,
			stdout: []string{"empty/production has no goals. Add one with packrat goals add --file goal.json.\n"}},
		{name: "goals as JSON keeps every field", args: []string{"goals", "--json"}, code: 0,
			stdout: []string{`"decision_rule": "under 30% return by Jan 4: stop widening reach"`, `"focus": true`, `"pull_count": 14`, `"last_pull_at": "2026-12-08T18:54:00Z"`,
				`"readable": false`, `"latest": null`, `"trend": "unread"`, `"seen": 39`, `"met": true`, `"reason": "Held three weeks."`}},
		{name: "show has the measures with their SQL and the pull requests", args: []string{"goals", "show", "cb-search"}, code: 0,
			stdout: []string{"=== cb-search Search finds what a member typed\n", "success  gms_x1  Searchers who click a result\n", "  latest 59%  target value >= 0.75  moving\n",
				"  weeks  2026-12-07 59% (39)\n", "    SELECT 0.59 AS value, 39 AS seen\n", "#663  2026-12-08  confirmed  success  Rank exact names first\n",
				"  Outcome  Retyped searches fall from 40% to under 30% within two weeks.\n", "  Result   did not move: Still 38%.\n", "  Judged with #646\n"},
			request: "GET /goals/cb-search?repo=acme%2Fcolorbook"},
		{name: "show as JSON keeps the pull requests", args: []string{"goals", "show", "cb-search", "--json"}, code: 0,
			stdout: []string{`"sql": "SELECT 0.59 AS value, 39 AS seen"`, `"outcome_result": "not_moved"`, `"outcome_with": [`}},
		{name: "show of an unknown goal says the API's sentence", args: []string{"goals", "show", "nope"}, code: 1, stderr: "has no goal nope. Its goals: cb-search, cb-tags."},
		{name: "add sends the file", args: []string{"goals", "add", "--file", goalFile}, code: 0, stdout: []string{"Added cb-search.\n\n=== cb-search"},
			request: `POST /goals?repo=acme%2Fcolorbook application/json {"goal":"cb-colors","name":"Colors","measures":[]}`},
		{name: "add reads stdin", args: []string{"goals", "add", "--file", "-"}, stdin: `{"goal":"cb-search"}`, code: 1, stderr: "already has a goal cb-search."},
		{name: "add refuses what is not JSON", args: []string{"goals", "add", "--file", notJSON}, code: 2, stderr: "is not JSON", none: true},
		{name: "add needs --file", args: []string{"goals", "add"}, code: 2, stderr: "packrat goals add --file goal.json", none: true},
		{name: "done marks it met with the reason", args: []string{"goals", "done", "cb-search", "--reason", "Held three weeks."}, code: 0,
			stdout:  []string{"Marked cb-search met.\nReason: Held three weeks.\n"},
			request: `PATCH /goals/cb-search?repo=acme%2Fcolorbook application/json {"reason":"Held three weeks.","status":"met"}`},
		{name: "done needs a reason", args: []string{"goals", "done", "cb-search"}, code: 2, stderr: "give --reason", none: true},
		{name: "drop marks it dropped", args: []string{"goals", "drop", "cb-search", "--reason", "Nobody came back."}, code: 0,
			stdout: []string{"Marked cb-search dropped.\n"}, request: `{"reason":"Nobody came back.","status":"dropped"}`},
		{name: "reopen sends no reason", args: []string{"goals", "reopen", "cb-search"}, code: 0,
			stdout: []string{"cb-search is active again.\n"}, request: `PATCH /goals/cb-search?repo=acme%2Fcolorbook application/json {"status":"active"}`},
		{name: "measure add sends the file", args: []string{"goals", "measure", "add", "cb-search", "--file", goalFile}, code: 0,
			stdout: []string{"Added a measure to cb-search.\n"}, request: "POST /goals/cb-search/measures?repo=acme%2Fcolorbook application/json"},
		{name: "measure add needs a key", args: []string{"goals", "measure", "add", "--file", goalFile}, code: 2, stderr: "specify the goal", none: true},
		{name: "measure replace sends the reason and only the fields given", args: []string{"goals", "measure", "replace", "gms_x1", "--reason", "Too low", "--target", "value >= 0.8"}, code: 0,
			stdout: []string{"Replaced gms_x1.\n"}, request: `POST /goal_measures/gms_x1/replace?repo=acme%2Fcolorbook application/json {"reason":"Too low","target":"value \u003e= 0.8"}`},
		{name: "measure replace reads the SQL from stdin", args: []string{"goals", "measure", "replace", "gms_x1", "--reason", "Count clicks", "--sql", "-"}, stdin: "SELECT 1 AS value, 2 AS seen\n", code: 0,
			request: `{"reason":"Count clicks","sql":"SELECT 1 AS value, 2 AS seen"}`},
		{name: "measure replace needs a reason", args: []string{"goals", "measure", "replace", "gms_x1", "--target", "value > 1"}, code: 2, stderr: "give --reason", none: true},
		{name: "an unknown goals command is a usage error", args: []string{"goals", "rename", "cb-search"}, code: 2, stderr: "Run packrat help goals", none: true},
		{name: "pr goal moves a pull request", args: []string{"pr", "goal", "663", "cb-search", "--measure", "success", "--outcome", "Searchers who click a result rise from 59% to 70% within two weeks."}, code: 0,
			stdout:  []string{"#663 in colorbook/production counts toward cb-search now, on its success measure.\nOutcome: Searchers who click"},
			request: `PATCH /pulls/663/goal?repo=acme%2Fcolorbook application/json {"goal":"cb-search","measure":"success","outcome":"Searchers who click a result rise from 59% to 70% within two weeks."}`},
		{name: "pr goal none sends null", args: []string{"pr", "goal", "663", "none", "--reason", "A dependency bump."}, code: 0,
			stdout:  []string{"#663 in colorbook/production counts toward no goal now.\n"},
			request: `PATCH /pulls/663/goal?repo=acme%2Fcolorbook application/json {"goal":null,"reason":"A dependency bump."}`},
		{name: "pr goal as JSON", args: []string{"pr", "goal", "663", "cb-search", "--json"}, code: 0, stdout: []string{`"goal": "cb-search"`, `"measure": "success"`}},
		{name: "pr goal needs a goal", args: []string{"pr", "goal", "663"}, code: 2, stderr: "specify the pull request and a goal's key, or none", none: true},
		{name: "pr show prints the goal and the outcome", args: []string{"pr", "show", "663"}, code: 0,
			stdout: []string{"=== #663\ncolorbook/production\n\nGoal      cb-search · success · Search finds what a member typed\n" +
				"Outcome   Retyped searches fall from 40% to under 30% within two weeks.\nResult    moved: Down to 24%.\n\n"}},
		{name: "pr show as JSON keeps the goal", args: []string{"pr", "show", "663", "--json"}, code: 0,
			stdout: []string{`"goal": "cb-search"`, `"goal_name": "Search finds what a member typed"`, `"goal_measure": "success"`,
				`"outcome": "Retyped searches fall`, `"outcome_result": "moved"`, `"outcome_note": "Down to 24%."`}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server, asked := fakeGoals(t)
			env := map[string]string{"PACKRAT_QUERY_URL": server.URL, "PACKRAT_URL": server.URL}
			store := auth.Store{Dir: t.TempDir()}
			if err := store.Save(auth.SignIn{Email: "dana@example.com", Key: "key_1", Token: loginKey}); err != nil {
				t.Fatalf("saving the sign-in: %v", err)
			}
			w := world{getenv: func(name string) string { return env[name] }, store: store, stdin: strings.NewReader(tc.stdin), http: &http.Client{}, slow: &http.Client{},
				sleep: func(time.Duration) {}, origin: func() string { return "git@github.com:acme/colorbook.git" }}
			var stdout, stderr bytes.Buffer

			code := runIn(w, tc.args, &stdout, &stderr)

			if code != tc.code {
				t.Errorf("exit %d, want %d (stderr: %s)", code, tc.code, stderr.String())
			}
			for _, want := range tc.stdout {
				if !strings.Contains(stdout.String(), want) {
					t.Errorf("stdout lacks %q:\n%s", want, stdout.String())
				}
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
		})
	}
}
