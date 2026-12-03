package report_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/packratlabs/packrat-cli/internal/query"
	"github.com/packratlabs/packrat-cli/internal/report"
)

// Each case is an answer of GET or PATCH /org in testdata/org, with what packrat org prints beside
// it (.txt) and what packrat org set prints (-set.txt). UPDATE=1 rewrites them.
func TestOrgSettings(t *testing.T) {
	tests := []struct {
		name string
		set  bool
		file string
	}{
		{name: "pull-comments-on", file: "pull-comments-on.txt"},
		{name: "pull-comments-off", file: "pull-comments-off.txt"},
		{name: "pull-comments-on", set: true, file: "pull-comments-on-set.txt"},
		{name: "pull-comments-off", set: true, file: "pull-comments-off-set.txt"},
	}
	for _, tc := range tests {
		t.Run(tc.file, func(t *testing.T) {
			body, err := os.ReadFile(filepath.Join("testdata", "org", tc.name+".json")) // #nosec G304 -- a fixture of this test
			if err != nil {
				t.Fatalf("reading the fixture: %v", err)
			}
			var settings query.OrgSettings
			if err := json.Unmarshal(body, &settings); err != nil {
				t.Fatalf("the fixture is not JSON: %v", err)
			}
			var out bytes.Buffer
			write := report.OrgSettings
			if tc.set {
				write = report.OrgSettingsSaved
			}
			if err := write(&out, settings); err != nil {
				t.Fatalf("writing: %v", err)
			}
			golden := filepath.Join("testdata", "org", tc.file)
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
				t.Errorf("output differs from %s:\n%s", golden, out.String())
			}
		})
	}
}
