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
	orgOn  = `{"org":"org_abc123def456","name":"shop","pull_comments":true}`
	orgOff = `{"org":"org_abc123def456","name":"shop","pull_comments":false}`
)

// fakeOrg answers /org the way query.packrat.sh does: the sign-in from packrat login and an org's key both open the org.
func fakeOrg(t *testing.T) (*httptest.Server, *[]string) {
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
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		switch {
		case r.URL.Path != "/org":
			answer(404, "")
		case key != loginKey && key != statusKey:
			answer(401, "")
		case r.Method == http.MethodGet:
			answer(200, orgOn)
		case r.Method == http.MethodPatch && string(body) == `{"pull_comments":false}`:
			answer(200, orgOff)
		case r.Method == http.MethodPatch && string(body) == `{"pull_comments":true}`:
			answer(200, orgOn)
		default:
			answer(422, `{"type":"error","message":"The body is JSON: {\"pull_comments\": true|false}."}`)
		}
	}))
	t.Cleanup(server.Close)
	return server, &asked
}

func TestOrg(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		key     string
		code    int
		stdout  string
		stderr  string
		request string
		none    bool
	}{
		{name: "org shows the org and pull request comments", args: []string{"org"}, code: 0,
			stdout: "Org             shop (org_abc123def456)\nPull comments   on     a comment on a pull request when its verification changes\n\n" +
				"Turn them off with: packrat org set pull-comments off\n",
			request: "GET /org"},
		{name: "org names the org asked for", args: []string{"org", "--org", "org_abc123def456"}, code: 0, request: "GET /org?org=org_abc123def456"},
		{name: "org as JSON", args: []string{"org", "--json"}, code: 0, stdout: "\"pull_comments\": true"},
		{name: "an org's key reads it too", args: []string{"org"}, key: statusKey, code: 0, stdout: "Pull comments   on"},
		{name: "set off turns comments off", args: []string{"org", "set", "pull-comments", "off"}, code: 0,
			stdout:  "Pull request comments are off. Packrat won't comment on the pull requests of any app in shop.\n",
			request: `PATCH /org application/json {"pull_comments":false}`},
		{name: "set on turns comments on", args: []string{"org", "set", "pull-comments", "on"}, code: 0,
			stdout:  "Pull request comments are on. Packrat comments on the pull requests of every app in shop.\n",
			request: `PATCH /org application/json {"pull_comments":true}`},
		{name: "set as JSON", args: []string{"org", "set", "pull-comments", "off", "--json"}, code: 0, stdout: `"pull_comments": false`},
		{name: "an unknown setting is a usage error", args: []string{"org", "set", "issue-alerts", "off"}, code: 2,
			stderr: `there is no setting "issue-alerts". The setting you can change is pull-comments.`, none: true},
		{name: "a value other than on or off is a usage error", args: []string{"org", "set", "pull-comments", "yes"}, code: 2,
			stderr: `pull-comments is on or off, not "yes"`, none: true},
		{name: "set needs a setting and a value", args: []string{"org", "set", "pull-comments"}, code: 2,
			stderr: "the command is packrat org set pull-comments on|off", none: true},
		{name: "org takes no other command", args: []string{"org", "show"}, code: 2, stderr: "Run packrat help org", none: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server, asked := fakeOrg(t)
			env := map[string]string{"PACKRAT_QUERY_URL": server.URL, "PACKRAT_URL": server.URL, "PACKRAT_API_KEY": tc.key}
			store := auth.Store{Dir: t.TempDir()}
			if err := store.Save(auth.SignIn{Email: "dana@example.com", Key: "key_1", Token: loginKey}); err != nil {
				t.Fatalf("saving the sign-in: %v", err)
			}
			w := world{getenv: func(name string) string { return env[name] }, store: store, stdin: strings.NewReader(""), http: &http.Client{}, slow: &http.Client{},
				sleep: func(time.Duration) {}, origin: func() string { return "" }}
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
			for _, secret := range []string{loginKey, statusKey} {
				if strings.Contains(stdout.String()+stderr.String(), secret) {
					t.Errorf("a key was printed:\n%s%s", stdout.String(), stderr.String())
				}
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
