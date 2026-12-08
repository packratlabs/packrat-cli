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
// it (.txt) and what packrat settings set prints (-set.txt), for a kind of mail or for timezone. UPDATE=1 rewrites them.
func TestSettings(t *testing.T) {
	tests := []struct {
		name string
		set  string
		file string
	}{
		{name: "urgent-on", file: "urgent-on.txt"},
		{name: "urgent-off", file: "urgent-off.txt"},
		{name: "urgent-on", set: "urgent", file: "urgent-on-set.txt"},
		{name: "urgent-off", set: "urgent", file: "urgent-off-set.txt"},
		{name: "time-zone", file: "time-zone.txt"},
		{name: "time-zone", set: "timezone", file: "time-zone-set.txt"},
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
			switch tc.set {
			case "":
				err = report.Settings(&out, settings)
			case "timezone":
				err = report.TimeZoneSaved(&out, settings)
			default:
				err = report.SettingsSaved(&out, settings, tc.set)
			}
			if err != nil {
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
