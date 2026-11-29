package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/packratlabs/packrat-cli/internal/auth"
)

const (
	taskSecret = "sk-ant-oat01-canary-DyGf" // #nosec G101 -- a canary the test checks is never printed
	fireURL    = "https://api.anthropic.com/v1/claude_code/routines/trig_01ABC/fire"
	delivered  = `{"id":"dlv_8k2m","pull":598,"test":false,"status":"received","response_code":200,"attempts":1,"sent_at":"2026-10-16T09:00:00Z",` +
		`"session_url":"https://claude.ai/code/session_01Hx"}`
	refused = `{"id":"dlv_3p0d","pull":601,"test":false,"status":"failed","response_code":401,"error":"The secret doesn't match this task.","attempts":1,` +
		`"sent_at":"2026-10-16T09:20:00Z"}`
	tested = `{"id":"dlv_9r4h","test":true,"status":"received","response_code":200,"attempts":1,"sent_at":"2026-10-16T09:30:00Z","session_url":"https://claude.ai/code/session_01Pq"}`
	hook   = `{"format":"claude_code","url":"` + fireURL + `","secret_hint":"DyGf","updated_at":"2026-10-16T08:00:00Z"}`
)

// fakeWebhook answers /queue/webhook the way query.packrat.sh does. The app named picks the answer: "none" has no
// webhook, and "broken" refuses its test with a 401.
func fakeWebhook(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	var asked []string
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
		test := tested
		if app == "broken" {
			test = strings.Replace(strings.Replace(tested, `"status":"received","response_code":200`, `"status":"failed","response_code":401,"error":"invalid bearer token"`, 1), `,"session_url":"https://claude.ai/code/session_01Pq"`, "", 1)
		}
		switch {
		case r.Header.Get("Authorization") != "Bearer "+loginKey:
			answer(401, "")
		case r.URL.Path == "/queue/webhook" && r.Method == http.MethodGet && app == "none":
			answer(200, `{"app":"none/production","webhook":null,"deliveries":[]}`)
		case r.URL.Path == "/queue/webhook" && r.Method == http.MethodGet:
			answer(200, `{"app":"shop/production","webhook":`+hook+`,"deliveries":[`+refused+`,`+delivered+`]}`)
		case r.URL.Path == "/queue/webhook" && r.Method == http.MethodPut && strings.Contains(string(body), `"format":"json"`) && !strings.Contains(string(body), `"secret"`):
			answer(200, `{"app":"shop/production","webhook":{"format":"json","url":"https://ci.example.com/hooks","secret_hint":"c21e"},"test":`+test+`,"secret":"whsec_made_c21e"}`)
		case r.URL.Path == "/queue/webhook" && r.Method == http.MethodPut:
			answer(200, `{"app":"shop/production","webhook":`+hook+`,"test":`+test+`}`)
		case r.URL.Path == "/queue/webhook" && r.Method == http.MethodDelete:
			answer(200, `{"app":"shop/production","webhook":null}`)
		case r.URL.Path == "/queue/webhook/test" && r.Method == http.MethodPost:
			answer(200, `{"app":"shop/production","delivery":`+test+`}`)
		case r.URL.Path == "/queue/webhook/deliveries":
			answer(200, `{"app":"shop/production","deliveries":[`+refused+`,`+delivered+`]}`)
		case r.URL.Path == "/queue/webhook/deliveries/dlv_8k2m" && r.Method == http.MethodGet:
			answer(200, `{"app":"shop/production","delivery":`+strings.TrimSuffix(delivered, "}")+
				`,"request":{"method":"POST","url":"`+fireURL+`","headers":{"Authorization":"Bearer …DyGf","anthropic-version":"2023-06-01"},"body":"{\"text\": \"#598 did not work\"}"},`+
				`"response":{"body":"{\"type\": \"routine_fire\"}"},"tries":[{"at":"2026-10-16T09:00:00Z","response_code":503,"ms":90},{"at":"2026-10-16T09:01:00Z","response_code":200,"ms":412}]}}`)
		case r.URL.Path == "/queue/webhook/deliveries/dlv_8k2m/resend" && r.Method == http.MethodPost:
			answer(200, `{"app":"shop/production","delivery":`+strings.Replace(strings.Replace(delivered, "dlv_8k2m", "dlv_new1", 1), `"attempts":1`, `"attempts":1,"resend_of":"dlv_8k2m"`, 1)+`}`)
		case strings.HasPrefix(r.URL.Path, "/queue/webhook/deliveries/"):
			answer(404, `{"type":"error","message":"Packrat has no delivery dlv_gone for shop/production."}`)
		default:
			answer(404, "")
		}
	}))
	t.Cleanup(server.Close)
	return server, &asked
}

func TestQueueWebhook(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		stdin    string
		terminal bool
		code     int
		stdout   string
		stderr   string
		request  string
		none     bool
		hidden   bool
	}{
		{name: "the webhook and its recent deliveries", args: []string{"queue", "webhook"}, code: 0,
			stdout: "=== shop/production queue webhook\n\nFormat   Claude Code task\nURL      " + fireURL + "\nSecret   ends …DyGf\n\nRecent deliveries\n" +
				"DELIVERY  SENT                  ITEM  RESPONSE          TRIES\n" +
				"dlv_3p0d  2026-10-16 09:20 UTC  #601  401 Unauthorized  1\n" +
				"dlv_8k2m  2026-10-16 09:00 UTC  #598  200 OK            1\n",
			request: "GET /queue/webhook?repo=acme%2Fshop"},
		{name: "no webhook says how to set one", args: []string{"queue", "webhook", "--app", "none"}, code: 0,
			stdout: "No queue webhook is set. Set one with: packrat queue webhook set --format claude-code --url URL\n"},
		{name: "the webhook as JSON", args: []string{"queue", "webhook", "--json"}, code: 0, stdout: `"secret_hint": "DyGf"`},
		{name: "set reads the task's token from stdin and sends a test", args: []string{"queue", "webhook", "set", "--format", "claude-code", "--url", fireURL, "--secret-stdin"},
			stdin: taskSecret + "\n", code: 0,
			stdout:  "Saved the queue webhook of shop/production: Claude Code task, " + fireURL + ".\nSent a test. ✓ 200 OK\n  https://claude.ai/code/session_01Pq\n",
			request: `PUT /queue/webhook?repo=acme%2Fshop {"format":"claude_code","url":"` + fireURL + `","secret":"` + taskSecret + `"}`},
		{name: "set at a terminal asks for the secret without showing it", args: []string{"queue", "webhook", "set", "--format", "claude-code", "--url", fireURL},
			stdin: taskSecret + "\n", terminal: true, code: 0, stderr: "Paste the secret (the task's token, sk-ant-oat01-…), then press Enter: ", hidden: true,
			request: `"secret":"` + taskSecret + `"`},
		{name: "set of a json webhook with no secret shows the one Packrat made", args: []string{"queue", "webhook", "set", "--format", "json", "--url", "https://ci.example.com/hooks"},
			terminal: true, code: 0, stdout: "Secret   whsec_made_c21e\n  Shown once.", request: `PUT /queue/webhook?repo=acme%2Fshop {"format":"json","url":"https://ci.example.com/hooks"}`},
		{name: "set whose test fails is saved and fails", args: []string{"queue", "webhook", "set", "--app", "broken", "--format", "claude-code", "--url", fireURL, "--secret-stdin"},
			stdin: taskSecret, code: 1, stdout: "Sent a test. ✕ 401 Unauthorized: invalid bearer token\n", stderr: "the webhook is saved, but its test failed"},
		{name: "set needs a known format", args: []string{"queue", "webhook", "set", "--format", "slack", "--url", fireURL}, code: 2, stderr: "--format is claude-code or json", none: true},
		{name: "set needs an https address", args: []string{"queue", "webhook", "set", "--format", "json", "--url", "http://ci.example.com"}, code: 2, stderr: "--url is the receiver's https:// address", none: true},
		{name: "set of a Claude Code task needs its token", args: []string{"queue", "webhook", "set", "--format", "claude-code", "--url", fireURL}, code: 2,
			stderr: "a Claude Code task needs its token: pipe it in with --secret-stdin", none: true},
		{name: "test says how the receiver answered", args: []string{"queue", "webhook", "test"}, code: 0, stdout: "Sent a test. ✓ 200 OK\n  https://claude.ai/code/session_01Pq\n",
			request: "POST /queue/webhook/test?repo=acme%2Fshop"},
		{name: "test that fails fails", args: []string{"queue", "webhook", "test", "--app", "broken"}, code: 1, stdout: "Sent a test. ✕ 401 Unauthorized: invalid bearer token\n"},
		{name: "deliveries lists them", args: []string{"queue", "webhook", "deliveries"}, code: 0, stdout: "=== shop/production queue webhook deliveries\n\nDELIVERY ",
			request: "GET /queue/webhook/deliveries?repo=acme%2Fshop"},
		{name: "one delivery shows its request, response and tries", args: []string{"queue", "webhook", "deliveries", "dlv_8k2m"}, code: 0,
			stdout: "Request\n  POST " + fireURL + "\n  Authorization: Bearer …DyGf\n  anthropic-version: 2023-06-01\n\n  {\"text\": \"#598 did not work\"}\n\n" +
				"Response  200 OK\n  {\"type\": \"routine_fire\"}\n\nTries\n  2026-10-16 09:00 UTC  503 Service Unavailable  90 ms\n  2026-10-16 09:01 UTC  200 OK  412 ms\n",
			request: "GET /queue/webhook/deliveries/dlv_8k2m?repo=acme%2Fshop"},
		{name: "a delivery that is not there says so", args: []string{"queue", "webhook", "deliveries", "dlv_gone"}, code: 1, stderr: "Packrat has no delivery dlv_gone for shop/production."},
		{name: "resend sends it again with no question", args: []string{"queue", "webhook", "resend", "dlv_8k2m"}, code: 0,
			stdout: "Sent dlv_new1, a resend of dlv_8k2m. ✓ 200 OK\n  https://claude.ai/code/session_01Hx\n", request: "POST /queue/webhook/deliveries/dlv_8k2m/resend?repo=acme%2Fshop"},
		{name: "resend as JSON", args: []string{"queue", "webhook", "resend", "dlv_8k2m", "--json"}, code: 0, stdout: `"resend_of": "dlv_8k2m"`},
		{name: "remove stops it", args: []string{"queue", "webhook", "remove"}, code: 0, stdout: "Removed the queue webhook of shop/production.",
			request: "DELETE /queue/webhook?repo=acme%2Fshop"},
		{name: "webhook takes no other command", args: []string{"queue", "webhook", "pause"}, code: 2, stderr: "specify a command: set, test, deliveries, resend or remove", none: true},
		{name: "resend needs a delivery", args: []string{"queue", "webhook", "resend"}, code: 2, stderr: "specify a command: set, test, deliveries, resend or remove", none: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server, asked := fakeWebhook(t)
			env := map[string]string{"PACKRAT_QUERY_URL": server.URL, "PACKRAT_URL": server.URL}
			store := auth.Store{Dir: t.TempDir()}
			if err := store.Save(auth.SignIn{Email: "dana@example.com", Key: "key_1", Token: loginKey}); err != nil {
				t.Fatalf("saving the sign-in: %v", err)
			}
			hid, shown := false, false
			w := world{getenv: func(name string) string { return env[name] }, store: store, stdin: strings.NewReader(tc.stdin), http: &http.Client{}, slow: &http.Client{},
				sleep: func(time.Duration) {}, origin: func() string { return "git@github.com:acme/shop.git" }, terminal: tc.terminal,
				hide: func() func() { hid = true; return func() { shown = true } }}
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
			for _, secret := range []string{loginKey, taskSecret} {
				if strings.Contains(stdout.String()+stderr.String(), secret) {
					t.Errorf("a secret was printed:\n%s%s", stdout.String(), stderr.String())
				}
			}
			all := strings.Join(*asked, "\n")
			if tc.request != "" && !strings.Contains(all, tc.request) {
				t.Errorf("no request %q in:\n%s", tc.request, all)
			}
			if tc.none && len(*asked) > 0 {
				t.Errorf("asked Packrat when it must not:\n%s", all)
			}
			if tc.hidden && (!hid || !shown) {
				t.Errorf("the prompt did not hide what was typed and show it again: hid %t, shown %t", hid, shown)
			}
		})
	}
}
