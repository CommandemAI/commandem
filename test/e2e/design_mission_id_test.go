package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// TestNumberedDesignDocsCarryStableMissionID keeps display-number filenames
// from becoming identity again. Every numbered design carries either one
// mission_id or (for an umbrella document) a mission_ids list. Roadmap-linked
// designs must name the exact Mission that links them.
func TestNumberedDesignDocsCarryStableMissionID(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "commandem.toml")); os.IsNotExist(err) {
		t.Skip("requires the owner's private roadmap manifest, withheld from the public export")
	}
	manifest, err := registry.LoadManifest(root)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.RoadmapErr != nil {
		t.Fatal(manifest.RoadmapErr)
	}
	numbered := regexp.MustCompile(`^design-[0-9]+-.*\.md$`)
	knownIDs := make(map[string]bool, len(manifest.Missions))
	linked := make(map[string]string)
	for _, mission := range manifest.Missions {
		knownIDs[mission.Id] = true
		if strings.HasPrefix(mission.Design, "docs/") {
			linked[filepath.Clean(mission.Design)] = mission.Id
		}
	}
	checked := 0
	entries, err := os.ReadDir(filepath.Join(root, "docs"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !numbered.MatchString(entry.Name()) {
			continue
		}
		rel := filepath.Join("docs", entry.Name())
		raw, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Errorf("%s: %v", rel, err)
			continue
		}
		lines := strings.Split(string(raw), "\n")
		if len(lines) < 3 || lines[0] != "---" {
			t.Errorf("%s: missing YAML front matter", rel)
			continue
		}
		var ids []string
		inList := false
		for _, line := range lines[1:] {
			if line == "---" {
				break
			}
			if strings.HasPrefix(line, "mission_id: ") {
				ids = append(ids, strings.TrimSpace(strings.TrimPrefix(line, "mission_id:")))
				inList = false
				continue
			}
			if line == "mission_ids:" {
				inList = true
				continue
			}
			if inList && strings.HasPrefix(line, "  - ") {
				ids = append(ids, strings.TrimSpace(strings.TrimPrefix(line, "  - ")))
				continue
			}
			if strings.TrimSpace(line) != "" {
				inList = false
			}
		}
		if len(ids) == 0 {
			t.Errorf("%s: front matter has no mission_id or mission_ids", rel)
			continue
		}
		for _, id := range ids {
			if !knownIDs[id] {
				t.Errorf("%s: unknown Mission id %q", rel, id)
			}
		}
		if want := linked[rel]; want != "" && !containsString(ids, want) {
			t.Errorf("%s: linked Mission id %q absent from %v", rel, want, ids)
		}
		checked++
	}
	if checked == 0 {
		t.Skip("the numbered design documents are withheld from the public export")
	}
	if checked < 40 {
		t.Fatalf("checked only %d numbered design documents; expected at least 40", checked)
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
