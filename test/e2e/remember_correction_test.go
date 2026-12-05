package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeProject registers a project by writing its registry toml directly, so
// a workbench lane can carry the agent-worktree tag.
func writeProject(t *testing.T, c *cli, name, extra string) {
	t.Helper()
	wd := filepath.Join(c.home, "projects", name)
	if err := os.MkdirAll(wd, 0o700); err != nil {
		t.Fatal(err)
	}
	toml := supportPath(c.home, "projects", name+".toml")
	if err := os.MkdirAll(filepath.Dir(toml), 0o700); err != nil {
		t.Fatal(err)
	}
	writeF(t, toml,
		"name = \""+name+"\"\nworking_dir = \""+wd+"\"\n"+extra)
}

// announcedTo returns the projects that have a staged announce note.
func announcedTo(t *testing.T, c *cli) map[string]string {
	t.Helper()
	files, _ := filepath.Glob(supportPath(c.home, "announce", "*.json"))
	out := map[string]string{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var r struct{ Project, Message string }
		if err := json.Unmarshal(b, &r); err != nil {
			t.Fatal(err)
		}
		out[r.Project] = r.Message
	}
	return out
}

func correctionFixture(t *testing.T) *cli {
	c := newCLI(t)
	writeProject(t, c, "Commandem", "")
	writeProject(t, c, "Commandem-claude-5", "tags = [\"agent-worktree\"]\n")
	writeProject(t, c, "Pathem", "")
	writeProject(t, c, "Vault", "[memory]\nshare = false\n")
	return c
}

func TestRememberCorrectionStoresBaseProjectAndRoutesToFamily(t *testing.T) {
	c := correctionFixture(t)
	out, stderr, code := c.run("remember", "--correction", "--agent", "claude", "--account", "work", "Commandem-claude-5", "that isn't a rule")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	mem, err := os.ReadFile(supportPath(c.home, "memory.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var e map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(mem))), &e); err != nil {
		t.Fatal(err)
	}
	if e["kind"] != "correction" || e["base_project"] != "Commandem" || e["project"] != "Commandem" ||
		e["agent"] != "claude" || e["account"] != "work" || e["scope"] != "project" {
		t.Fatalf("entry = %v (%s)", e, out)
	}
	got := announcedTo(t, c)
	if _, ok := got["Pathem"]; ok || len(got) != 2 || got["Commandem"] == "" || got["Commandem-claude-5"] == "" {
		t.Fatalf("without --fleet only same-project lanes hear it, got %v", got)
	}
}

func TestRememberCorrectionFleetReachesOtherProjects(t *testing.T) {
	c := correctionFixture(t)
	if _, stderr, code := c.run("remember", "--correction", "--fleet", "Commandem", "Pathem is Codex-only"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	got := announcedTo(t, c)
	if got["Pathem"] == "" || got["Commandem"] == "" || got["Commandem-claude-5"] == "" {
		t.Fatalf("fleet must reach other projects, got %v", got)
	}
	if _, ok := got["Vault"]; ok {
		t.Fatalf("a non-sharing project must not receive a fleet correction: %v", got)
	}
}

func TestRememberCorrectionPrivateProjectNeverLeaves(t *testing.T) {
	c := correctionFixture(t)
	_, stderr, code := c.run("remember", "--correction", "--fleet", "Vault", "secret thing")
	if code == 0 || !strings.Contains(stderr, "does not share memory") {
		t.Fatalf("fleet from a private project must be refused, exit %d: %s", code, stderr)
	}
	if got := announcedTo(t, c); len(got) != 0 {
		t.Fatalf("nothing may be announced, got %v", got)
	}
	if _, err := os.Stat(supportPath(c.home, "memory.jsonl")); err == nil {
		t.Fatal("a refused correction must not be stored")
	}
	if _, stderr, code := c.run("remember", "--correction", "Vault", "keep it home"); code != 0 {
		t.Fatalf("in-project correction exit %d: %s", code, stderr)
	}
	if got := announcedTo(t, c); len(got) != 1 || got["Vault"] == "" {
		t.Fatalf("only Vault hears it, got %v", got)
	}
}
