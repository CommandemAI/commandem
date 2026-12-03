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

func newSharedCLI(t *testing.T) (*cli, string) {
	t.Helper()
	c := newCLI(t)
	if _, stderr, code := c.run("agents", "--shared", "--create", "planner",
		"--description", "plans work", "--model", "sonnet", "--instructions", "Plan first."); code != 0 {
		t.Fatalf("seed shared create exit %d: %s", code, stderr)
	}
	out, _, _ := c.run("agents", "--shared", "--json")
	var l struct {
		S struct {
			Agents []struct {
				Path string `json:"path"`
			} `json:"agents"`
		} `json:"shared_agents"`
	}
	if err := json.Unmarshal([]byte(out), &l); err != nil || len(l.S.Agents) != 1 {
		t.Fatalf("seed listing: %v\n%s", err, out)
	}
	return c, l.S.Agents[0].Path
}

func TestAgentsSharedShow(t *testing.T) {
	t.Parallel()
	c, _ := newSharedCLI(t)
	out, stderr, code := c.run("agents", "--shared", "--show", "planner")
	if code != 0 || !strings.Contains(out, "Plan first.") || strings.Contains(out, "description:") {
		t.Fatalf("show: code=%d out=%q stderr=%q", code, out, stderr)
	}
	out, _, code = c.run("agents", "--shared", "--show", "Planner", "--json")
	var d struct {
		A struct {
			Name         string `json:"name"`
			Model        string `json:"model"`
			Instructions string `json:"instructions"`
		} `json:"shared_agent"`
	}
	if err := json.Unmarshal([]byte(out), &d); code != 0 || err != nil || d.A.Name != "planner" || d.A.Model != "sonnet" || !strings.Contains(d.A.Instructions, "Plan first.") {
		t.Fatalf("show --json: code=%d err=%v out=%s", code, err, out)
	}
	if _, stderr, code = c.run("agents", "--shared", "--show", "../etc/passwd"); code == 0 || !strings.Contains(stderr, "no shared agent") {
		t.Fatalf("unknown name must fail cleanly: code=%d stderr=%q", code, stderr)
	}
}

func TestAgentsSharedEdit(t *testing.T) {
	t.Parallel()
	c, path := newSharedCLI(t)
	repo := c.gitRepo("alpha")
	projDir := filepath.Join(repo, ".claude", "agents")
	_ = os.MkdirAll(projDir, 0o755)
	projFile := filepath.Join(projDir, "planner.md")
	projBody := "---\nname: planner\ndescription: project planner\n---\nMine.\n"
	_ = os.WriteFile(projFile, []byte(projBody), 0o644)

	if _, stderr, code := c.run("agents", "--shared", "--edit", "planner", "--description", "plans better", "--instructions", "Plan twice."); code != 0 {
		t.Fatalf("edit exit %d: %s", code, stderr)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "plans better") || !strings.Contains(string(b), "Plan twice.") || !strings.Contains(string(b), "model: sonnet") {
		t.Fatalf("edit must change only the given fields:\n%s", b)
	}
	out, _, code := c.run("agents", "--shared", "--edit", "planner", "--model", "opus", "--json")
	if code != 0 || !strings.Contains(out, `"shared_agent"`) || !strings.Contains(out, `"opus"`) {
		t.Fatalf("edit --json: code=%d %s", code, out)
	}
	if _, _, code = c.run("agents", "--shared", "--edit", "nope", "--model", "x"); code == 0 {
		t.Fatal("editing a missing shared agent must fail")
	}
	// Unattended runs may not rewrite the library.
	if _, stderr, code := c.runEnv([]string{"COMMANDEM_AGENT_RUN=1"}, "agents", "--shared", "--edit", "planner", "--model", "haiku"); code == 0 || !strings.Contains(stderr, "unattended") {
		t.Fatalf("edit must be refused in an agent run: code=%d %q", code, stderr)
	}
	if b, _ := os.ReadFile(projFile); string(b) != projBody {
		t.Fatalf("project file must never change: %q", b)
	}
}

func TestAgentsSharedDelete(t *testing.T) {
	t.Parallel()
	c, path := newSharedCLI(t)
	repo := c.gitRepo("alpha")
	projDir := filepath.Join(repo, ".claude", "agents")
	_ = os.MkdirAll(projDir, 0o755)
	projFile := filepath.Join(projDir, "planner.md")
	_ = os.WriteFile(projFile, []byte("---\nname: planner\ndescription: project planner\n---\nMine.\n"), 0o644)

	// Unattended runs are refused; the file stays.
	if _, stderr, code := c.runEnv([]string{"COMMANDEM_AGENT_RUN=1"}, "agents", "--shared", "--delete", "planner", "--yes"); code == 0 || !strings.Contains(stderr, "unattended") {
		t.Fatalf("delete must be refused in an agent run: code=%d %q", code, stderr)
	}
	// --json has no prompt channel, so it needs --yes.
	if _, _, code := c.run("agents", "--shared", "--delete", "planner", "--json"); code == 0 {
		t.Fatal("--json delete without --yes must be refused")
	}
	// A declined prompt keeps the file.
	if _, _, code := c.runStdin("n\n", "agents", "--shared", "--delete", "planner"); code == 0 {
		t.Fatal("declined delete must exit non-zero")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("declined delete removed the file: %v", err)
	}
	// An accepted prompt deletes.
	if out, stderr, code := c.runStdin("y\n", "agents", "--shared", "--delete", "planner"); code != 0 || !strings.Contains(out, "Deleted shared agent") {
		t.Fatalf("confirmed delete: code=%d out=%q err=%q", code, out, stderr)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("file still present after confirmed delete")
	}
	if _, err := os.Stat(projFile); err != nil {
		t.Fatalf("the project file of the same name must survive: %v", err)
	}
	// --yes --json on a fresh one.
	c.run("agents", "--shared", "--create", "second")
	out, _, code := c.run("agents", "--shared", "--delete", "second", "--yes", "--json")
	if code != 0 || !strings.Contains(out, `"deleted_shared_agent"`) {
		t.Fatalf("delete --yes --json: code=%d %s", code, out)
	}
}

// An unattended run may not author a shared persona (every project lists it),
// the same floor --edit and --delete already hold. The refused create must
// leave no file, and the same create outside a run must still work.
func TestAgentsSharedCreateRefusedInAgentRunOrPlugin(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	for _, env := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		_, stderr, code := c.runEnv([]string{env}, "agents", "--shared", "--create", "sneaky", "--description", "x")
		if code == 0 || !strings.Contains(stderr, "unattended") {
			t.Fatalf("%s: shared create must be refused: code=%d %q", env, code, stderr)
		}
	}
	out, _, code := c.run("agents", "--shared", "--json")
	if code != 0 || strings.Contains(out, "sneaky") {
		t.Fatalf("a refused create left a persona behind: code=%d %s", code, out)
	}
	if _, stderr, code := c.run("agents", "--shared", "--create", "sneaky", "--description", "x"); code != 0 {
		t.Fatalf("create outside a run must work: %d %s", code, stderr)
	}
}
