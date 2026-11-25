package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/workbench"
)

// A project's default squadron template lives in its commandem.toml as the
// additive squadron_template key; the launch sheet opens prefilled with it.
func TestSwarmTemplateDefaultWriteReadClear(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("Harbor")

	out, stderr, code := c.run("swarm", "template", "default", "Harbor", "--json")
	if code != 0 {
		t.Fatalf("read exit %d: %s%s", code, out, stderr)
	}
	if got := swarmTemplateE2EEnvelope(t, out, "template_default"); got["template"] != "" || got["project"] != "Harbor" {
		t.Fatalf("unset default: %v", got)
	}

	if out, stderr, code = c.run("swarm", "template", "default", "Harbor", "bug-squad", "--json"); code != 0 {
		t.Fatalf("write exit %d: %s%s", code, out, stderr)
	}
	raw, _ := os.ReadFile(filepath.Join(repo, "commandem.toml"))
	if !strings.Contains(string(raw), `squadron_template = "bug-squad"`) || !strings.Contains(string(raw), `name = "Harbor"`) {
		t.Fatalf("manifest after write:\n%s", raw)
	}
	out, _, _ = c.run("swarm", "template", "default", "Harbor", "--json")
	var env struct {
		D struct{ Project, Template string } `json:"template_default"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil || env.D.Template != "bug-squad" {
		t.Fatalf("read back: %v %s", err, out)
	}

	if _, stderr, code = c.run("swarm", "template", "default", "Harbor", "--clear"); code != 0 {
		t.Fatalf("clear exit %d: %s", code, stderr)
	}
	raw, _ = os.ReadFile(filepath.Join(repo, "commandem.toml"))
	if strings.Contains(string(raw), "squadron_template") {
		t.Fatalf("key survived clear:\n%s", raw)
	}
}

func TestSwarmTemplateDefaultRefusesUnknownTemplate(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("Harbor")
	before, _ := os.ReadFile(filepath.Join(repo, "commandem.toml"))
	out, stderr, code := c.run("swarm", "template", "default", "Harbor", "no-such-template")
	if code == 0 || out != "" || !strings.Contains(stderr, "no-such-template") {
		t.Fatalf("expected refusal, got %d out=%q err=%q", code, out, stderr)
	}
	after, _ := os.ReadFile(filepath.Join(repo, "commandem.toml"))
	if string(before) != string(after) {
		t.Fatalf("manifest changed by a refused write:\n%s", after)
	}
}

func TestSwarmTemplateDefaultRefusesCrossWorktreeWrite(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("Primary")
	if out, stderr, code := c.run("workbench", "new", "claude-x", "Primary"); code != 0 {
		t.Fatalf("workbench new exited %d: %s%s", code, out, stderr)
	}
	wt := workbench.DirFor(repo, "Primary", "claude-x")
	before, _ := os.ReadFile(filepath.Join(repo, "commandem.toml"))
	_, stderr, code := c.runInDir(wt, "swarm", "template", "default", "Primary", "bug-squad")
	if code == 0 || !strings.Contains(stderr, "Primary-claude-x") || !strings.Contains(stderr, "--primary") {
		t.Fatalf("expected cross-worktree refusal, got %d: %s", code, stderr)
	}
	after, _ := os.ReadFile(filepath.Join(repo, "commandem.toml"))
	if string(before) != string(after) {
		t.Fatalf("primary manifest changed despite refusal:\n%s", after)
	}
	if _, stderr, code = c.runInDir(wt, "swarm", "template", "default", "Primary-claude-x", "bug-squad"); code != 0 {
		t.Fatalf("own-workbench write refused: %d %s", code, stderr)
	}
	raw, _ := os.ReadFile(filepath.Join(wt, "commandem.toml"))
	if !strings.Contains(string(raw), `squadron_template = "bug-squad"`) {
		t.Fatalf("workbench manifest:\n%s", raw)
	}
}
