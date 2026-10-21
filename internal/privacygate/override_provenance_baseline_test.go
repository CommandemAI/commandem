package privacygate

import (
	"encoding/json"
	"testing"

	"github.com/CommandemAI/commandem/internal/privacy"
)

func scanOrigin(t *testing.T, scan privacy.ScanResult) float64 {
	t.Helper()
	data, err := json.Marshal(scan)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	value, _ := wire["restricted_sources"].(float64)
	return value
}

func TestOverrideOpaqueProvenance(t *testing.T) {
	for _, tc := range []struct {
		name, manifest string
		want           float64
	}{
		{"classification", "[privacy]\nclassification = \"restricted\"\n", 4},
		{"declared_paths", "[privacy]\nrestricted_paths = [\"private/**\"]\n", 2},
		{"both", "[privacy]\nclassification = \"restricted\"\nrestricted_paths = [\"private/**\"]\n", 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeManifest(t, tc.manifest)
			got, err := Decide(Request{WorkingDir: dir, Provider: "local", OpaqueWorkspace: true})
			if err != nil || !got.Scan.RestrictedContext || got.Decision.Decision != privacy.DecisionAllow {
				t.Fatalf("CONTROL_INVALID legacy opaque result=%+v err=%v", got, err)
			}
			if origin := scanOrigin(t, got.Scan); origin != tc.want {
				t.Errorf("RESTRICTED_ORIGIN_EXPECTATION got=%v want=%v", origin, tc.want)
			}
		})
	}
}

func TestOverrideLegacyUnknownSurvivesMerge(t *testing.T) {
	legacy := privacy.ScanResult{RestrictedContext: true}
	var classOnly privacy.ScanResult
	if err := json.Unmarshal([]byte(`{"restricted_context":true,"restricted_sources":4}`), &classOnly); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		left  privacy.ScanResult
		right privacy.ScanResult
		want  float64
	}{
		{"healthy_empty", privacy.ScanResult{}, privacy.ScanResult{}, 0},
		{"legacy_only", privacy.ScanResult{}, legacy, 8},
		{"legacy_then_class", legacy, classOnly, 12},
		{"class_then_legacy", classOnly, legacy, 12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := mergeScans(tc.left, tc.right)
			if got.RestrictedContext != (tc.left.RestrictedContext || tc.right.RestrictedContext) {
				t.Fatal("CONTROL_INVALID legacy restriction disappeared")
			}
			if origin := scanOrigin(t, got); origin != tc.want {
				t.Errorf("MERGED_ORIGIN_EXPECTATION got=%v want=%v", origin, tc.want)
			}
		})
	}
}
