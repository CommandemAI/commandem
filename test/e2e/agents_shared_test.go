package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The shared persona library: a support-dir folder of agent files that every
// project can see. Project .claude/agents files win by name and are never
// moved; the default `agents --json` shape is frozen, so shared rows appear
// only behind --with-shared.
func TestAgentsSharedLibraryAndProjectOverride(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("alpha")
	agentsDir := filepath.Join(repo, ".claude", "agents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	projFile := filepath.Join(agentsDir, "reviewer.md")
	projBody := "---\nname: reviewer\ndescription: project reviewer\n---\nProject copy.\n"
	if err := os.WriteFile(projFile, []byte(projBody), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, n := range []string{"reviewer", "planner"} {
		if _, stderr, code := c.run("agents", "--shared", "--create", n, "--description", "shared "+n); code != 0 {
			t.Fatalf("shared create %s exit %d: %s", n, code, stderr)
		}
	}
	if _, stderr, code := c.run("agents", "--shared", "--create", "planner", "--description", "again"); code == 0 || !strings.Contains(stderr, "already exists") {
		t.Fatalf("duplicate shared create must be refused: code=%d stderr=%q", code, stderr)
	}

	out, stderr, code := c.run("agents", "--shared", "--json")
	if code != 0 {
		t.Fatalf("shared list exit %d: %s", code, stderr)
	}
	var shared struct {
		Shared struct {
			Dir    string `json:"dir"`
			Agents []struct {
				Name        string `json:"name"`
				Description string `json:"description"`
			} `json:"agents"`
		} `json:"shared_agents"`
	}
	if err := json.Unmarshal([]byte(out), &shared); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	if len(shared.Shared.Agents) != 2 || !strings.HasPrefix(shared.Shared.Dir, c.home) {
		t.Fatalf("shared listing: %+v", shared.Shared)
	}

	// Frozen default shape: a top-level array of projects, project files only.
	out, stderr, code = c.run("agents", "alpha", "--json")
	if code != 0 {
		t.Fatalf("default list exit %d: %s", code, stderr)
	}
	var plain []struct {
		Agents []struct{ Name string } `json:"agents"`
	}
	if err := json.Unmarshal([]byte(out), &plain); err != nil || len(plain) != 1 || len(plain[0].Agents) != 1 {
		t.Fatalf("default listing must stay project-only: %v\n%s", err, out)
	}

	// Effective listing: the project reviewer wins by name; planner comes from the library.
	out, stderr, code = c.run("agents", "alpha", "--with-shared", "--json")
	if code != 0 {
		t.Fatalf("with-shared exit %d: %s", code, stderr)
	}
	var eff []struct {
		Agents []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Source      string `json:"source"`
			ReadOnly    bool   `json:"read_only"`
		} `json:"agents"`
	}
	if err := json.Unmarshal([]byte(out), &eff); err != nil || len(eff) != 1 {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	got := map[string]string{}
	for _, a := range eff[0].Agents {
		got[a.Name] = a.Description + "|" + a.Source
		if a.Name == "planner" && !a.ReadOnly {
			t.Fatalf("a shared row must be read-only through a project: %+v", a)
		}
	}
	if len(eff[0].Agents) != 2 || got["reviewer"] != "project reviewer|" || got["planner"] != "shared planner|shared" {
		t.Fatalf("project must win by name: %v", got)
	}
	if b, _ := os.ReadFile(projFile); string(b) != projBody {
		t.Fatalf("the project file must never change: %q", b)
	}
}
