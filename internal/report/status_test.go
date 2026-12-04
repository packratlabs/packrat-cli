package report_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/packratlabs/packrat-cli/internal/query"
	"github.com/packratlabs/packrat-cli/internal/report"
)

// Each case is an answer of GET /status in testdata/status, and the table it must give beside it.
// UPDATE=1 rewrites the tables.
func TestStatus(t *testing.T) {
	tests := []struct {
		name    string
		sending bool
	}{
		{name: "one-source", sending: true},
		{name: "many-sources", sending: true},
		{name: "kept-source-quiet", sending: false},
		{name: "nothing-yet", sending: false},
		{name: "stopped", sending: false},
		{name: "claimed-not-seen", sending: true},
		{name: "packrat-rails", sending: true},
		{name: "browser-events", sending: true},
		{name: "hosts-and-boot", sending: true},
		{name: "hosts-without-boot", sending: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			status := readStatus(t, tc.name)
			var out bytes.Buffer
			if err := report.Status(&out, status); err != nil {
				t.Fatalf("writing: %v", err)
			}
			golden := filepath.Join("testdata", "status", tc.name+".txt")
			if os.Getenv("UPDATE") != "" {
				if err := os.WriteFile(golden, out.Bytes(), 0o600); err != nil {
					t.Fatalf("updating %s: %v", golden, err)
				}
			}
			want, err := os.ReadFile(golden) // #nosec G304 -- a fixture of this test
			if err != nil {
				t.Fatalf("reading %s: %v", golden, err)
			}
			if out.String() != string(want) {
				t.Errorf("table differs from %s:\n%s", golden, out.String())
			}
			if got := report.Sending(status); got != tc.sending {
				t.Errorf("Sending is %v, want %v", got, tc.sending)
			}
		})
	}
}

func TestApps(t *testing.T) {
	now := time.Date(2026, 10, 13, 15, 0, 0, 0, time.UTC)
	recent, old := now.Add(-14*time.Second), now.Add(-3*time.Hour)
	tests := []struct {
		name string
		apps []query.App
		want string
	}{
		{name: "none", apps: []query.App{}, want: report.NoApps + "\n"},
		{name: "aligned, and one with no data", apps: []query.App{
			{App: "shop/production", Repository: "acme/shop", LastDataAt: &recent},
			{App: "shop/dev", Repository: "acme/shop", LastDataAt: &old},
			{App: "rails/production", Repository: "acme/rails"},
		}, want: "APP               LAST DATA    REPOSITORY\nshop/production   now          acme/shop\nshop/dev          3 hours ago  acme/shop\nrails/production  none         acme/rails\n"},
		{name: "two orgs that share a name are told apart by id", apps: []query.App{
			{App: "shop/production", Org: "org_aaaa1111bbbb", OrgName: "acme", Repository: "acme/shop", LastDataAt: &recent},
			{App: "blog/production", Org: "org_cccc2222dddd", OrgName: "acme", Repository: "acme/blog", LastDataAt: &old},
		}, want: "APP              ORG   ORG ID            LAST DATA    REPOSITORY\nshop/production  acme  org_aaaa1111bbbb  now          acme/shop\nblog/production  acme  org_cccc2222dddd  3 hours ago  acme/blog\n"},
		{name: "a production app with no repository is marked, with its command", apps: []query.App{
			{App: "hiragana/production", Service: "hiragana", Env: "production", LastDataAt: &recent},
			{App: "hiragana/staging", Service: "hiragana", Env: "staging", LastDataAt: &old},
			{App: "shop/production", Service: "shop", Env: "production", Repository: "acme/shop", LastDataAt: &recent},
		}, want: "APP                  LAST DATA    REPOSITORY\nhiragana/production  now          none*\nhiragana/staging     3 hours ago  none\nshop/production      now          acme/shop\n\n" +
			"* Packrat can't verify pull requests for hiragana/production.\n  Set up its GitHub integration by running packrat setup --app hiragana in its repository.\n"},
		{name: "several production apps with no repository", apps: []query.App{
			{App: "hiragana/production", Service: "hiragana", Env: "production", LastDataAt: &recent},
			{App: "shop/production", Service: "shop", Env: "production", LastDataAt: &recent},
		}, want: "APP                  LAST DATA  REPOSITORY\nhiragana/production  now        none*\nshop/production      now        none*\n\n" +
			"* Packrat can't verify pull requests for hiragana/production, shop/production.\n  Set up their GitHub integration by running packrat setup --app <service> in each app's repository.\n"},
		{name: "no mark for another environment, a service connected elsewhere, or Claude Code's telemetry", apps: []query.App{
			{App: "claude-code/production", Service: "claude-code", Env: "production", LastDataAt: &recent},
			{App: "hiragana/staging", Service: "hiragana", Env: "staging", LastDataAt: &recent},
			{App: "shop/production", Service: "shop", Env: "production", Repository: "acme/shop", LastDataAt: &recent},
			{App: "shop/unset", Service: "shop", Env: "unset", LastDataAt: &old},
		}, want: "APP                     LAST DATA    REPOSITORY\nclaude-code/production  now          none\nhiragana/staging        now          none\nshop/production         now          acme/shop\nshop/unset              3 hours ago  none\n"},
		{name: "the library and hosts that sent each app, a long host shortened", apps: []query.App{
			{App: "enable/production", Service: "enable", Env: "production", Repository: "aluminumio/enable", LastDataAt: &recent,
				SentBy: "packrat-rails 0.4.3", Hosts: &query.HostCount{Count: 2, Latest: "enable-production-web-659fdf7bc8-mbkr7"}},
			{App: "enableio/production", Service: "enableio", Env: "production", LastDataAt: &old,
				SentBy: "packrat-rails 0.4.3", Hosts: &query.HostCount{Count: 1, Latest: "2026-JAS-MBP-M5-Max.local"}},
			{App: "shop/unset", Service: "shop", Env: "unset"},
		}, want: "APP                  LAST DATA    REPOSITORY         SENT BY              HOSTS\n" +
			"enable/production    now          aluminumio/enable  packrat-rails 0.4.3  2  enable-production-web-659fd…\n" +
			"enableio/production  3 hours ago  none*              packrat-rails 0.4.3  1  2026-JAS-MBP-M5-Max.local\n" +
			"shop/unset           none         none               -                    -\n\n" +
			"* Packrat can't verify pull requests for enableio/production.\n  Set up its GitHub integration by running packrat setup --app enableio in its repository.\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := report.Apps(&out, query.Apps{Now: now, Apps: tc.apps}); err != nil {
				t.Fatalf("writing: %v", err)
			}
			if out.String() != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", out.String(), tc.want)
			}
		})
	}
}

func readStatus(t *testing.T, name string) query.Status {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "status", name+".json")) // #nosec G304 -- a fixture of this test
	if err != nil {
		t.Fatalf("reading the fixture: %v", err)
	}
	var status query.Status
	if err := json.Unmarshal(body, &status); err != nil {
		t.Fatalf("the fixture is not JSON: %v", err)
	}
	return status
}
