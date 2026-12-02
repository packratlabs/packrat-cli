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

// Each case is an answer of GET or PATCH /settings in testdata/settings, with what packrat settings prints beside
// it (.txt) and what packrat settings set prints (-set.txt). UPDATE=1 rewrites them.
func TestSettings(t *testing.T) {
	tests := []struct {
		name string
		set  bool
		file string
	}{
		{name: "issue-alerts-on", file: "issue-alerts-on.txt"},
		{name: "issue-alerts-off", file: "issue-alerts-off.txt"},
		{name: "issue-alerts-on", set: true, file: "issue-alerts-on-set.txt"},
		{name: "issue-alerts-off", set: true, file: "issue-alerts-off-set.txt"},
	}
	for _, tc := range tests {
		t.Run(tc.file, func(t *testing.T) {
			body, err := os.ReadFile(filepath.Join("testdata", "settings", tc.name+".json")) // #nosec G304 -- a fixture of this test
			if err != nil {
				t.Fatalf("reading the fixture: %v", err)
			}
			var settings query.Settings
			if err := json.Unmarshal(body, &settings); err != nil {
				t.Fatalf("the fixture is not JSON: %v", err)
			}
			var out bytes.Buffer
			write := report.Settings
			if tc.set {
				write = report.SettingsSaved
			}
			if err := write(&out, settings); err != nil {
				t.Fatalf("writing: %v", err)
			}
			golden := filepath.Join("testdata", "settings", tc.file)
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
