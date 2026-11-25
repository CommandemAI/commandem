package e2e

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/CommandemAI/commandem/internal/swarm"
	"github.com/CommandemAI/commandem/internal/swarmtemplate"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type swarmTemplateE2ENode struct {
	Mode     fs.FileMode
	Modified time.Time
	Bytes    string
}

func swarmTemplateE2ETree(t *testing.T, root string) map[string]swarmTemplateE2ENode {
	t.Helper()
	nodes := map[string]swarmTemplateE2ENode{}
	if err := filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		n := swarmTemplateE2ENode{Mode: info.Mode(), Modified: info.ModTime()}
		if info.Mode().IsRegular() {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			n.Bytes = string(b)
		}
		nodes[rel] = n
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return nodes
}
func swarmTemplateE2EWrite(t *testing.T, path, raw string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
}
func swarmTemplateE2EFixture(t *testing.T) (*cli, []string, string, string) {
	t.Helper()
	c := newCLI(t)
	support := filepath.Join(c.home, "support", "commandem")
	project := filepath.Join(c.home, "project")
	marker := filepath.Join(c.home, "unexpected-call")
	if err := os.MkdirAll(project, 0700); err != nil {
		t.Fatal(err)
	}
	swarmTemplateE2EWrite(t, filepath.Join(support, "projects", "fixture.toml"), fmt.Sprintf("name='Fixture'\nworking_dir=%q\ncheck_command=%q\n", project, "echo called >> "+marker))
	fake := filepath.Join(c.home, "fake-provider")
	swarmTemplateE2EWrite(t, fake, "#!/bin/sh\necho called >> '"+marker+"'\nexit 93\n")
	if err := os.Chmod(fake, 0700); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_HOME=" + support, "COMMANDEM_CLAUDE_BIN=" + fake, "COMMANDEM_CODEX_BIN=" + fake, "COMMANDEM_GEMINI_BIN=" + fake, "COMMANDEM_NO_DOTENV=1", "COMMANDEM_NO_ROADMAP_AUTOSYNC=1"}
	return c, env, support, marker
}
func swarmTemplateE2EEnvelope(t *testing.T, raw, key string) map[string]any {
	t.Helper()
	var env map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &env); err != nil || len(env) != 1 {
		t.Fatalf("named envelope: %v %s", err, raw)
	}
	var v map[string]any
	if err := json.Unmarshal(env[key], &v); err != nil {
		t.Fatalf("%s object: %v %s", key, err, raw)
	}
	return v
}

func TestSwarmTemplateBinaryManagementAndPreview(t *testing.T) {
	t.Parallel()
	c, env, support, marker := swarmTemplateE2EFixture(t)
	// The file the app exports on every Loadout save.
	swarmTemplateE2EWrite(t, filepath.Join(support, "loadouts.json"), `{"schema_version":1,"loadouts":[{"id":"lo-1","name":"review-context","agent":"codex","model":"default","effort":"high","permission_mode":"plan"}]}`)
	raw := "# exact file comment\nname='binary-preview'\n[params]\nx={default='default'}\n[targets]\nprojects=['fixture']\n[task]\ntext='Inspect {{project}} at {{cwd}}: {{x}}'\n[routing]\nagent='codex'\naccount='declared-only'\nloadout='review-context'\n"
	path := filepath.Join(c.home, "template.toml")
	swarmTemplateE2EWrite(t, path, raw)
	ok := func(args ...string) string {
		t.Helper()
		out, se, code := c.runEnv(env, append([]string{"swarm"}, args...)...)
		if code != 0 || se != "" {
			t.Fatalf("%v code=%d stdout=%s stderr=%s", args, code, out, se)
		}
		return out
	}
	saved := swarmTemplateE2EEnvelope(t, ok("template", "save", "binary-preview", "--file", path, "--json"), "template_saved")
	wantHash := fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
	if saved["revision"] != wantHash || saved["version"] != float64(1) {
		t.Fatal(saved)
	}
	stored := filepath.Join(support, "swarm_templates", "binary-preview", "v1.toml")
	b, err := os.ReadFile(stored)
	if err != nil || string(b) != raw {
		t.Fatal("source preservation", err)
	}
	before := swarmTemplateE2ETree(t, c.home)
	for _, jsonOutput := range []bool{false, true} {
		args := []string{"run", "binary-preview", "--param", "x=tail=with-equals", "--version", "1"}
		if jsonOutput {
			args = append(args, "--json")
		}
		out := ok(args...)
		if jsonOutput {
			p := swarmTemplateE2EEnvelope(t, out, "swarm_plan")
			if p["execution_available"] != true || p["source"].(map[string]any)["revision"] != wantHash {
				t.Fatal(out)
			}
			w := p["workers"].([]any)[0].(map[string]any)
			want := "Inspect Fixture at " + filepath.Join(c.home, "project") + ": tail=with-equals"
			if w["task"] != want || w["routing_status"] != "unvalidated" {
				t.Fatal("actual binary task delivery", out)
			}
			// The Loadout is shown as applied: effort comes from it, agent and
			// account stay the template's explicit values, plan mode is read-only.
			la, _ := w["loadout_applied"].(map[string]any)
			if la == nil || la["name"] != "review-context" || la["read_only"] != true || w["routing"].(map[string]any)["effort"] != "high" || w["routing"].(map[string]any)["account"] != "declared-only" {
				t.Fatal("Loadout resolution not shown in preview", out)
			}
		} else if !strings.Contains(out, "tail=with-equals") || !strings.Contains(out, "unvalidated") {
			t.Fatal(out)
		}
	}
	ok("template", "ls", "--json")
	ok("template", "show", "binary-preview", "--json")
	ok("template", "history", "binary-preview", "--json")
	if !reflect.DeepEqual(before, swarmTemplateE2ETree(t, c.home)) {
		t.Fatal("inspection/preview changed synthetic tree")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("provider/check launched", err)
	}
	// A second explicit save may add one version but cannot rewrite the first.
	swarmTemplateE2EWrite(t, path, strings.Replace(raw, "Inspect ", "Second ", 1))
	v2 := swarmTemplateE2EEnvelope(t, ok("template", "save", "binary-preview", "--file", path, "--json"), "template_saved")
	if v2["version"] != float64(2) {
		t.Fatal(v2)
	}
	b, err = os.ReadFile(stored)
	if err != nil || string(b) != raw {
		t.Fatal("first source changed", err)
	}
	ok("template", "rm", "binary-preview", "--yes", "--json")
	if _, err := os.Stat(filepath.Dir(stored)); !os.IsNotExist(err) {
		t.Fatal("explicit removal failed", err)
	}
}

func TestSwarmTemplateBinaryRefusalsWriteNothing(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		args, extra []string
		fixture     string
	}{{"execute", []string{"run", "missing", "--execute", "--json"}, nil, ""}, {"detach-false", []string{"run", "missing", "--detach=false", "--json"}, nil, ""}, {"from", []string{"template", "save", "saved", "--from", "unselected", "--json"}, nil, ""}, {"agent-save", []string{"template", "save", "saved", "--file", "FILE", "--json"}, []string{"COMMANDEM_AGENT_RUN=1"}, "valid"}, {"plugin-remove", []string{"template", "rm", "saved", "--yes", "--json"}, []string{"COMMANDEM_PLUGIN=1"}, "valid"}, {"malformed-latest", []string{"run", "saved", "--json"}, nil, "malformed"}, {"future-latest", []string{"run", "saved", "--json"}, nil, "future"}, {"unknown-project", []string{"run", "saved", "--json"}, nil, "unknown"}, {"negative-version", []string{"template", "show", "saved", "--version", "-1", "--json"}, nil, "valid"}} {
		t.Run(tc.name, func(t *testing.T) {
			c, env, support, marker := swarmTemplateE2EFixture(t)
			raw := "name='saved'\n[targets]\nprojects=['Fixture']\n[task]\ntext='task'\n"
			if tc.fixture == "unknown" {
				raw = strings.Replace(raw, "Fixture", "Missing", 1)
			}
			file := filepath.Join(c.home, "input.toml")
			swarmTemplateE2EWrite(t, file, raw)
			if tc.fixture != "" {
				swarmTemplateE2EWrite(t, filepath.Join(support, "swarm_templates", "saved", "v1.toml"), raw)
			}
			if tc.fixture == "malformed" || tc.fixture == "future" {
				bad := "name=["
				if tc.fixture == "future" {
					bad = raw + "[future]\nunknown=true\n"
				}
				swarmTemplateE2EWrite(t, filepath.Join(support, "swarm_templates", "saved", "v2.toml"), bad)
			}
			before := swarmTemplateE2ETree(t, c.home)
			args := append([]string{"swarm"}, tc.args...)
			for i, a := range args {
				if a == "FILE" {
					args[i] = file
				}
			}
			out, se, code := c.runEnv(append(env, tc.extra...), args...)
			if code == 0 || out != "" || !strings.HasPrefix(se, "commandem:") {
				t.Fatalf("expected clean refusal code=%d stdout=%q stderr=%q", code, out, se)
			}
			if !reflect.DeepEqual(before, swarmTemplateE2ETree(t, c.home)) {
				t.Fatal("refused binary action changed private tree")
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatal("provider/check launched", err)
			}
		})
	}
}

func TestSwarmTemplateBinaryGroupSelection(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"static", "smart", "duplicate"} {
		t.Run(kind, func(t *testing.T) {
			c, env, support, marker := swarmTemplateE2EFixture(t)
			filter := ""
			if kind == "smart" {
				filter = "tag:review"
			}
			swarmTemplateE2EWrite(t, filepath.Join(support, "groups", "first.toml"), fmt.Sprintf("name='Chosen'\nmembers=['Fixture']\nfilter=%q\n", filter))
			if kind == "duplicate" {
				swarmTemplateE2EWrite(t, filepath.Join(support, "groups", "second.toml"), "name='CHOSEN'\nmembers=['Fixture']\n")
			}
			swarmTemplateE2EWrite(t, filepath.Join(support, "swarm_templates", "group-binary", "v1.toml"), "name='group-binary'\n[targets]\ngroup='chosen'\n[task]\ntext='Inspect {{project}}'\n")
			before := swarmTemplateE2ETree(t, c.home)
			out, se, code := c.runEnv(env, "swarm", "run", "group-binary", "--json")
			if kind == "static" {
				if code != 0 || se != "" {
					t.Fatalf("healthy binary group: code=%d stderr=%s", code, se)
				}
				p := swarmTemplateE2EEnvelope(t, out, "swarm_plan")
				workers := p["workers"].([]any)
				if len(workers) != 1 || workers[0].(map[string]any)["project"] != "Fixture" {
					t.Fatal(out)
				}
			} else {
				want := "smart group"
				if kind == "duplicate" {
					want = "exactly one"
				}
				if code == 0 || out != "" || !strings.Contains(se, want) {
					t.Fatalf("group boundary: kind=%s code=%d stdout=%q stderr=%q", kind, code, out, se)
				}
			}
			if !reflect.DeepEqual(before, swarmTemplateE2ETree(t, c.home)) {
				t.Fatal("group preview changed private tree")
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatal("provider/check launched", err)
			}
		})
	}
}

func TestSwarmTemplateBinaryFromCapture(t *testing.T) {
	t.Parallel()
	c, env, support, marker := swarmTemplateE2EFixture(t)
	s := &swarm.Swarm{SchemaVersion: 1, ID: "sw-1234567890-abcdef012345", Name: "binary-source", Caps: swarm.Caps{MaxTurns: 7, MaxBudgetUSD: 0.75, Fanout: 2}, Verify: "source-check", Workers: []swarm.Worker{
		{Project: "Fixture", Surface: "local", Task: "first \"quote\"\n{{project}} {{status}} 界", State: swarm.WorkerLaunched, Role: "review", Agent: "codex", Model: "one", Effort: "high", Account: "profile-one", Verify: "gate-one"},
		{Project: "Fixture", Task: "second", State: swarm.WorkerPending, Agent: "claude", Model: "two", Account: "profile-two"},
		{Project: "gone", Surface: "remote", Loadout: "removed", Task: "not-copied", State: swarm.WorkerRemoved},
	}}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	swarmTemplateE2EWrite(t, filepath.Join(support, "swarms", s.ID+".json"), string(b))
	swarmTemplateE2EWrite(t, filepath.Join(support, "swarms", "sw-1234567899-abcdef012345.json"), "{poison")
	bin := filepath.Join(c.home, "owned-bin")
	git := filepath.Join(bin, "git")
	swarmTemplateE2EWrite(t, git, "#!/bin/sh\necho git >> '"+marker+"'\nexit 93\n")
	if err := os.Chmod(git, 0700); err != nil {
		t.Fatal(err)
	}
	env = append(env, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	before := swarmTemplateE2ETree(t, filepath.Join(support, "swarms"))
	out, se, code := c.runEnv(env, "swarm", "template", "save", "captured", "--from", s.ID, "--json")
	if code != 0 || se != "" {
		t.Fatalf("capture exit=%d stdout=%s stderr=%s", code, out, se)
	}
	meta := swarmTemplateE2EEnvelope(t, out, "template_saved")
	raw, err := os.ReadFile(filepath.Join(support, "swarm_templates", "captured", "v1.toml"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := swarmtemplate.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if meta["version"] != float64(1) || meta["revision"] != fmt.Sprintf("%x", sha256.Sum256(raw)) || len(got.Workers) != 2 {
		t.Fatal("version/roster mismatch", out)
	}
	for i, w := range got.Workers {
		src := s.Workers[i]
		want := swarmtemplate.Worker{Project: src.Project, Task: src.Task, Role: src.Role, Agent: src.Agent, Model: src.Model, Effort: src.Effort, Account: src.Account, Verify: src.Verify}
		if !reflect.DeepEqual(w, want) {
			t.Fatalf("task/routing %d got=%+v want=%+v", i, w, want)
		}
	}
	plan, err := swarmtemplate.Render(got, nil)
	if err != nil || plan.Caps.MaxTurns != 7 || plan.Caps.MaxBudgetUSD != 0.75 || plan.Caps.Fanout != 2 || plan.Caps.Verify != s.Verify {
		t.Fatalf("caps %+v %v", plan, err)
	}
	if !reflect.DeepEqual(before, swarmTemplateE2ETree(t, filepath.Join(support, "swarms"))) {
		t.Fatal("source/poison changed")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("provider/check/Git invoked", err)
	}
}
func TestSwarmTemplateBinaryFromRefusals(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, reason string
		change       func(*swarm.Swarm)
		raw          string
		extra        []string
	}{
		{name: "future", reason: "source schema", change: func(s *swarm.Swarm) { s.SchemaVersion = 2 }},
		{name: "remote", reason: "surface", change: func(s *swarm.Swarm) { s.Workers[0].Surface = "node1" }},
		{name: "malformed", reason: "invalid_record", raw: "{bad"},
		{name: "unattended", reason: "unattended", extra: []string{"COMMANDEM_AGENT_RUN=1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, env, support, marker := swarmTemplateE2EFixture(t)
			s := &swarm.Swarm{SchemaVersion: 1, ID: "sw-1234567890-abcdef012345", Workers: []swarm.Worker{{Project: "Fixture", Task: "owned", State: swarm.WorkerPending}}}
			if tc.change != nil {
				tc.change(s)
			}
			raw, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			if tc.raw != "" {
				raw = []byte(tc.raw)
			}
			swarmTemplateE2EWrite(t, filepath.Join(support, "swarms", s.ID+".json"), string(raw))
			before := swarmTemplateE2ETree(t, c.home)
			out, se, code := c.runEnv(append(env, tc.extra...), "swarm", "template", "save", "captured", "--from", s.ID, "--json")
			if code == 0 || out != "" || !strings.Contains(se, tc.reason) {
				t.Errorf("expected %s refusal exit=%d stdout=%q stderr=%q", tc.reason, code, out, se)
			}
			if !reflect.DeepEqual(before, swarmTemplateE2ETree(t, c.home)) {
				t.Error("refusal changed private tree")
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatal("provider/check invoked", err)
			}
		})
	}
}
