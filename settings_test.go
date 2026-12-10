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
	settingsOn  = `{"email":"you@example.com","notifications":{"digest":true,"urgent":true,"quick_fix":true,"went_well":true}}`
	settingsOff = `{"email":"you@example.com","notifications":{"digest":true,"urgent":false,"quick_fix":true,"went_well":true}}`
	settingsDen = `{"email":"you@example.com","time_zone":"America/Denver","notifications":{"digest":true,"urgent":true,"quick_fix":true,"went_well":true}}`
	// refusedKey is a person's key whose change the fake API refuses as a bad body.
	refusedKey = "packrat_api_refused"
	orgRefusal = "Settings belong to a person, and this is an org's key. Run packrat login, then try again."
)

// fakeSettings answers /settings the way query.packrat.sh does: the sign-in from packrat login is a person's key,
// statusKey is an org's key, and refusedKey has its change refused.
func fakeSettings(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("reading the request: %v", err)
		}
		asked = append(asked, r.Method+" "+r.URL.Path+" "+r.Header.Get("Content-Type")+" "+strings.TrimSpace(string(body)))
		answer := func(code int, text string) {
			w.WriteHeader(code)
			if _, err := w.Write([]byte(text)); err != nil {
				t.Errorf("answering: %v", err)
			}
		}
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		switch {
		case r.URL.Path != "/settings":
			answer(404, "")
		case key == statusKey:
			answer(403, `{"type":"error","message":"`+orgRefusal+`"}`)
		case key == refusedKey && r.Method == http.MethodPatch:
			answer(422, `{"type":"error","message":"A kind is digest or urgent."}`)
		case key != loginKey && key != refusedKey:
			answer(401, "")
		case r.Method == http.MethodGet:
			answer(200, settingsOn)
		case r.Method == http.MethodPatch && string(body) == `{"notifications":{"urgent":false}}`:
			answer(200, settingsOff)
		case r.Method == http.MethodPatch && string(body) == `{"notifications":{"urgent":true}}`:
			answer(200, settingsOn)
		case r.Method == http.MethodPatch && string(body) == `{"time_zone":"America/Denver"}`:
			answer(200, settingsDen)
		case r.Method == http.MethodPatch && string(body) == `{"time_zone":"Denver"}`:
			answer(422, `{"type":"error","message":"\"Denver\" is not a time zone. Give an IANA name, such as America/Denver."}`)
		default:
			answer(422, `{"type":"error","message":"Packrat can't read that change."}`)
		}
	}))
	t.Cleanup(server.Close)
	return server, &asked
}

func TestSettings(t *testing.T) {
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
		{name: "settings shows the address and each kind of mail", args: []string{"settings"}, code: 0,
			stdout: "Mail goes to     you@example.com\nMorning digest   on     a mail on a morning when something new needs you\n" +
				"Urgent issues    on     a mail the moment an issue cannot wait\n" +
				"Weekly quick fix on     a mail on Monday with one small fix worth making\n" +
				"Went well        on     a mail on a quiet morning about your pull requests that worked\n\n" +
				"Change one with: packrat settings set digest|urgent|quick_fix|went_well on|off, or packrat settings set timezone <zone>\n",
			request: "GET /settings"},
		{name: "settings as JSON", args: []string{"settings", "--json"}, code: 0, stdout: "{\n  \"email\": \"you@example.com\",\n  \"notifications\": {\n    \"digest\": true,\n    \"quick_fix\": true,\n    \"urgent\": true,\n    \"went_well\": true\n  }\n}\n"},
		{name: "set off turns alerts off", args: []string{"settings", "set", "urgent", "off"}, code: 0,
			stdout:  "Urgent issues mail is off.\n",
			request: `PATCH /settings application/json {"notifications":{"urgent":false}}`},
		{name: "set on turns alerts on", args: []string{"settings", "set", "urgent", "on"}, code: 0,
			stdout:  "Urgent issues mail is on. Packrat sends you@example.com a mail the moment an issue cannot wait.\n",
			request: `PATCH /settings application/json {"notifications":{"urgent":true}}`},
		{name: "set timezone sets the person's zone", args: []string{"settings", "set", "timezone", "America/Denver"}, code: 0,
			stdout:  "Your time zone is America/Denver. The morning digest arrives at 07:00 there.\n",
			request: `PATCH /settings application/json {"time_zone":"America/Denver"}`},
		{name: "a name that is no time zone is refused with the API's sentence", args: []string{"settings", "set", "timezone", "Denver"}, code: 1,
			stderr: `"Denver" is not a time zone. Give an IANA name, such as America/Denver.`},
		{name: "set as JSON", args: []string{"settings", "set", "urgent", "off", "--json"}, code: 0, stdout: `"urgent": false`},
		{name: "an org's key is refused with the API's sentence", args: []string{"settings"}, key: statusKey, code: 1, stderr: orgRefusal},
		{name: "an org's key cannot change them either", args: []string{"settings", "set", "urgent", "off"}, key: statusKey, code: 1, stderr: orgRefusal},
		{name: "a change the API refuses says why", args: []string{"settings", "set", "urgent", "off"}, key: refusedKey, code: 1,
			stderr: "answered 422: A kind is digest or urgent."},
		{name: "an unknown setting is a usage error", args: []string{"settings", "set", "daily-mail", "off"}, code: 2,
			stderr: `there is no setting "daily-mail". The settings you can change are digest, urgent, quick_fix, went_well and timezone.`, none: true},
		{name: "a value other than on or off is a usage error", args: []string{"settings", "set", "urgent", "yes"}, code: 2,
			stderr: `urgent is on or off, not "yes"`, none: true},
		{name: "set needs a setting and a value", args: []string{"settings", "set", "urgent"}, code: 2,
			stderr: "the command is packrat settings set digest|urgent|quick_fix|went_well on|off, or packrat settings set timezone <zone>", none: true},
		{name: "settings takes no other command", args: []string{"settings", "show"}, code: 2, stderr: "Run packrat help settings", none: true},
		{name: "an unknown flag is a usage error", args: []string{"settings", "--app", "shop"}, code: 2, stderr: "Run packrat help settings", none: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server, asked := fakeSettings(t)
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
			for _, secret := range []string{loginKey, statusKey, refusedKey} {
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
