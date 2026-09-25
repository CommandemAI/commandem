package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

// TestNumberedDesignDocsCarryStableMissionID keeps display-number filenames
// from becoming identity again. One owner-edited document is explicitly held
// out until that live edit lands; every other numbered design linked from the
// roadmap must carry the durable Mission id in YAML front matter.
func TestNumberedDesignDocsCarryStableMissionID(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Missions []struct {
			ID     string `toml:"id"`
			Design string `toml:"design"`
		} `toml:"mission"`
	}
	if _, err := toml.DecodeFile(filepath.Join(root, "commandem.toml"), &manifest); err != nil {
		t.Fatal(err)
	}
	numbered := regexp.MustCompile(`^docs/design-[0-9]+-`)
	heldOut := map[string]bool{
		"docs/design-519-apple-organization-enrollment.md": true,
	}
	checked := 0
	for _, mission := range manifest.Missions {
		if !numbered.MatchString(mission.Design) || heldOut[mission.Design] {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(root, mission.Design))
		if err != nil {
			t.Errorf("%s (%s): %v", mission.Design, mission.ID, err)
			continue
		}
		lines := strings.Split(string(raw), "\n")
		if len(lines) < 3 || lines[0] != "---" {
			t.Errorf("%s: missing YAML front matter", mission.Design)
			continue
		}
		want := "mission_id: " + mission.ID
		found := false
		for _, line := range lines[1:] {
			if line == "---" {
				break
			}
			if line == want {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: front matter missing %q", mission.Design, want)
		}
		checked++
	}
	if checked < 30 {
		t.Fatalf("checked only %d numbered design documents; expected at least 30", checked)
	}
}
