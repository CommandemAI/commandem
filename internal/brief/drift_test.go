package brief

import (
	"os"
	"path/filepath"
	"testing"
)

func driftFixture(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if content != "" {
		if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestClassifyDriftStates(t *testing.T) {
	old, now := "## Rule\n\nold text\n", "## Rule\n\nnew text\n"
	cases := []struct {
		name    string
		content string
		want    DriftState
	}{
		{"current", "# prose\n\n" + RenderBlock(now) + "\n", DriftCurrent},
		{"stale block", "# prose\n\n" + RenderBlock(old) + "\n", DriftStale},
		{"no file", "", DriftMissing},
		{"file without a managed block", "# prose only\n", DriftMissing},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := ClassifyDrift(driftFixture(t, tc.content), now, now)
			if d.State != tc.want {
				t.Fatalf("state = %q (reason %q), want %q", d.State, d.Reason, tc.want)
			}
			if tc.want != DriftCurrent && len(d.Files) == 0 {
				t.Errorf("a drifted project must name its files: %+v", d)
			}
		})
	}
}

func TestClassifyDriftMalformedMarkersDefer(t *testing.T) {
	content := StartMarker + "\nhalf a block, no end marker\n"
	d := ClassifyDrift(driftFixture(t, content), "## Rule\n\nnew\n", "## Rule\n\nnew\n")
	if d.State != DriftDeferred || d.Reason != "marker_conflict" {
		t.Fatalf("malformed markers must defer with marker_conflict, got %+v", d)
	}
}
