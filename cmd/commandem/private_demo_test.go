package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privatedemo"
)

func privateFixture(t *testing.T) (privatedemo.Config, map[string]string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.Chmod(root, 0o700)
	c := privatedemo.Config{Root: root, Home: filepath.Join(root, "commandem"), Support: filepath.Join(root, "swift-support"), Codex: filepath.Join(root, "codex"), Claude: filepath.Join(root, "claude"), Workspaces: filepath.Join(root, "workspaces")}
	for _, d := range []string{c.Home, c.Support, c.Codex, c.Claude, c.Workspaces, filepath.Join(c.Home, "projects"), filepath.Join(c.Home, "groups")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(root, privatedemo.MarkerName), []byte(`{"schema_version":1,"purpose":"p2-private-demo"}`), 0o600)
	os.WriteFile(filepath.Join(c.Home, "agents.runner.stop"), []byte("stop\n"), 0o600)
	return c, map[string]string{"COMMANDEM_PRIVATE_DEMO": "1", "COMMANDEM_PRIVATE_DEMO_ROOT": root, "COMMANDEM_HOME": c.Home, "COMMANDEM_SUPPORT_DIR": c.Support, "CODEX_HOME": c.Codex, "CLAUDE_CONFIG_DIR": c.Claude, "COMMANDEM_NO_DOTENV": "1"}
}

func privateLookup(e map[string]string) privatedemo.Lookup {
	return func(k string) (string, bool) { v, ok := e[k]; return v, ok }
}
func privateRun(t *testing.T, e map[string]string, args ...string) (string, string, int) {
	t.Helper()
	var out, stderr bytes.Buffer
	code := runPrivateDemo(args, privateLookup(e), &out, &stderr)
	return out.String(), stderr.String(), code
}
func privateSeed(t *testing.T, c privatedemo.Config, name string) {
	t.Helper()
	dir := filepath.Join(c.Workspaces, name)
	os.Mkdir(dir, 0o700)
	raw := fmt.Sprintf("name = %q\nworking_dir = %q\ntags = [\"demo\"]\n", name, dir)
	if err := os.WriteFile(filepath.Join(c.Home, "projects", name+".toml"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPrivateDemoEarlyRouteSentinels(t *testing.T) {
	_, valid := privateFixture(t)
	for _, tc := range []struct {
		name        string
		env         map[string]string
		handled     bool
		normalCalls int
	}{{"ordinary", map[string]string{}, false, 1}, {"valid", valid, true, 0}, {"malformed", map[string]string{"COMMANDEM_PRIVATE_DEMO": "0"}, true, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			calls := map[string]int{"cleanup": 0, "dotenv": 0, "prefs": 0, "snapshot": 0, "observe": 0, "provider": 0}
			var out, stderr bytes.Buffer
			handled, _ := tryPrivateDemo([]string{"projects", "--json"}, privateLookup(tc.env), &out, &stderr)
			if !handled {
				for k := range calls {
					calls[k]++
				}
			}
			if handled != tc.handled {
				t.Fatal("wrong dispatch")
			}
			for name, n := range calls {
				if n != tc.normalCalls {
					t.Fatalf("%s calls=%d", name, n)
				}
			}
		})
	}
}

func TestPrivateDemoAuthenticQueueAndStream(t *testing.T) {
	c, e := privateFixture(t)
	for _, name := range []string{"alpha", "beta", "gamma"} {
		privateSeed(t, c, name)
	}
	os.WriteFile(filepath.Join(c.Home, "groups", "demo.toml"), []byte("name = \"demo\"\nmembers = [\"alpha\",\"beta\",\"gamma\"]\n"), 0o600)
	_, stderr, code := privateRun(t, e, "enqueue", "--group", "demo", "Review the launch checklist")
	if code != 0 {
		t.Fatalf("enqueue: %d %s", code, stderr)
	}
	data, err := privateDemoLoad(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Runs) != 3 {
		t.Fatalf("actual runs %d", len(data.Runs))
	}
	for _, r := range data.Runs {
		if r.Task != "Review the launch checklist" || r.Mode != "plan" || string(r.Phase) != "queued" || r.PID != 0 {
			t.Fatalf("wrong actual run: %+v", r)
		}
	}
	out, stderr, code := privateRun(t, e, "queue", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("queue: %s", stderr)
	}
	var q struct {
		Runs    []json.RawMessage `json:"runs"`
		Stopped bool              `json:"runner_stopped"`
	}
	if err := json.Unmarshal([]byte(out), &q); err != nil || len(q.Runs) != 3 || !q.Stopped {
		t.Fatal("actual queue envelope mismatch")
	}
	var streamOut bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := privateDemoStream(ctx, c, &streamOut, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	wire := streamOut.String()
	if !strings.Contains(wire, `"event":"snapshot"`) || !strings.Contains(wire, `"agent"`) || !strings.Contains(wire, `"phase":"queued"`) || !strings.Contains(wire, `"monitor_collectors_enabled":false`) {
		t.Fatal("missing authentic queued snapshot/scope")
	}
	if err := c.CheckBrake(); err != nil {
		t.Fatal(err)
	}
}

func TestPrivateDemoRefusesBeforeWrites(t *testing.T) {
	c, e := privateFixture(t)
	privateSeed(t, c, "alpha")
	for _, args := range [][]string{{"runner"}, {"chat", "alpha"}, {"approve", "--all"}, {"enqueue", "alpha", "task", "--mode", "default"}, {"enqueue", "alpha", "task", "--model", "fake"}, {"enqueue", "--group", "missing", "task"}, {"new", filepath.Join(c.Root, "foreign"), "--template", "documents"}, {"new", filepath.Join(c.Workspaces, "unsafe"), "--template", "site-astro"}, {"stream", "--listen", "127.0.0.1:9000"}, {"recipe", "run", "workspace-documents", "alpha"}} {
		out, _, code := privateRun(t, e, args...)
		if code == 0 || out != "" {
			t.Fatalf("refusal %v: code=%d output=%q", args, code, out)
		}
		if _, err := os.Stat(filepath.Join(c.Home, "agents.json")); !os.IsNotExist(err) {
			t.Fatal("refusal wrote queue")
		}
		if err := c.CheckBrake(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPrivateDemoRejectsActiveAndCorruptStores(t *testing.T) {
	for _, raw := range []string{`{"schema_version":2,"agents":{},"runs":[{"run_id":"r","project":"alpha","task":"t","mode":"plan","phase":"planning"}]}`, `broken`, `{"schema_version":99,"agents":{}}`} {
		c, e := privateFixture(t)
		privateSeed(t, c, "alpha")
		p := filepath.Join(c.Home, "agents.json")
		os.WriteFile(p, []byte(raw), 0o600)
		_, _, code := privateRun(t, e, "queue", "--json")
		if code == 0 {
			t.Fatal("unsafe queue admitted")
		}
		after, _ := os.ReadFile(p)
		if string(after) != raw {
			t.Fatal("private read quarantined or changed corrupt store")
		}
		if _, err := os.Stat(p + ".corrupt"); !os.IsNotExist(err) {
			t.Fatal("private read quarantined input")
		}
	}
}

func TestPrivateDemoRegistryAndGroupRefusals(t *testing.T) {
	for name, extra := range map[string]string{"foreign": "working_dir = \"/foreign\"\n", "active": "check_command = \"touch should-not-run\"\n", "longrun": "process_pattern = \"fixture\"\n", "health": "health_url = \"https://example.invalid\"\n"} {
		t.Run(name, func(t *testing.T) {
			c, e := privateFixture(t)
			privateSeed(t, c, "alpha")
			p := filepath.Join(c.Home, "projects", "alpha.toml")
			if name == "foreign" {
				os.WriteFile(p, []byte("name = \"alpha\"\n"+extra), 0o600)
			} else {
				raw, _ := os.ReadFile(p)
				os.WriteFile(p, append(raw, []byte(extra)...), 0o600)
			}
			_, _, code := privateRun(t, e, "enqueue", "alpha", "task")
			if code == 0 {
				t.Fatal("unsafe registry admitted")
			}
			if _, err := os.Stat(filepath.Join(c.Home, "agents.json")); !os.IsNotExist(err) {
				t.Fatal("unsafe registry wrote queue")
			}
		})
	}
	for _, raw := range []string{"name = \"empty\"\nmembers = []\n", "name = \"empty\"\nmembers = [\"foreign\"]\n", "name = \"empty\"\nfilter = \"attention\"\n"} {
		c, e := privateFixture(t)
		privateSeed(t, c, "alpha")
		os.WriteFile(filepath.Join(c.Home, "groups", "empty.toml"), []byte(raw), 0o600)
		_, _, code := privateRun(t, e, "enqueue", "--group", "empty", "task")
		if code == 0 {
			t.Fatal("empty/foreign/smart group should refuse")
		}
		if _, err := os.Stat(filepath.Join(c.Home, "agents.json")); !os.IsNotExist(err) {
			t.Fatal("unsafe group wrote queue")
		}
	}
}

func TestPrivateDemoAllSelectorRefusals(t *testing.T) {
	c, e := privateFixture(t)
	_, _, code := privateRun(t, e, "enqueue", "--all", "Draft the plan")
	if code == 0 {
		t.Fatal("empty registry accepted an all-project batch")
	}
	if _, err := os.Stat(filepath.Join(c.Home, "agents.json")); !os.IsNotExist(err) {
		t.Fatal("empty registry wrote a queue")
	}
	privateSeed(t, c, "alpha")
	args := [][]string{{"enqueue", "--all", "alpha", "Draft the plan"},
		{"enqueue", "--all", "--group", "demo", "Draft the plan"},
		{"enqueue", "--all", "--tag", "demo", "Draft the plan"},
		{"enqueue", "--all", "--group=", "Draft the plan"},
		{"enqueue", "--all", "--tag=", "Draft the plan"},
		{"enqueue", "--all=false", "alpha", "Draft the plan"},
		{"enqueue", "--all"}, {"enqueue", "--all", "   "}}
	for _, invalid := range args {
		out, _, code := privateRun(t, e, invalid...)
		if code == 0 || out != "" {
			t.Fatalf("conflicting/empty selector accepted: %v", invalid)
		}
		if _, err := os.Stat(filepath.Join(c.Home, "agents.json")); !os.IsNotExist(err) {
			t.Fatal("selector refusal wrote a queue")
		}
	}
	if _, stderr, code := privateRun(t, e, "enqueue", "--all", "Draft the plan"); code != 0 {
		t.Fatalf("valid single-project batch: %s", stderr)
	}
	path := filepath.Join(c.Home, "agents.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range args {
		_, _, code := privateRun(t, e, invalid...)
		after, err := os.ReadFile(path)
		if code == 0 || err != nil || !bytes.Equal(before, after) {
			t.Fatalf("selector refusal changed persisted queue: %v", invalid)
		}
	}
	if err := c.CheckBrake(); err != nil {
		t.Fatal(err)
	}
}

func TestPrivateDemoCreatesRealWorkspace(t *testing.T) {
	c, e := privateFixture(t)
	// A divergent global override must not redirect admitted Config writes.
	foreign := t.TempDir()
	t.Setenv("COMMANDEM_HOME", foreign)
	for _, template := range []string{"documents", "simple", "blank"} {
		dir := filepath.Join(c.Workspaces, template)
		_, stderr, code := privateRun(t, e, "new", dir, "--template", template)
		if code != 0 {
			t.Fatalf("new %s: %s", template, stderr)
		}
		for _, p := range []string{filepath.Join(dir, "commandem.toml"), filepath.Join(dir, ".git", "HEAD")} {
			if _, err := os.Stat(p); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := os.Stat(filepath.Join(dir, ".git", "logs", "HEAD")); !os.IsNotExist(err) {
			t.Fatal("creation made a commit/history")
		}
	}
	d, err := privateDemoLoad(c)
	if err != nil || len(d.Configs) != 3 || len(d.Runs) != 0 {
		t.Fatalf("actual new registry: %v", err)
	}
	if entries, err := os.ReadDir(foreign); err != nil || len(entries) != 0 {
		t.Fatal("creation wrote outside admitted config")
	}
	if _, stderr, code := privateRun(t, e, "enqueue", "--all", "Review the created workspaces"); code != 0 {
		t.Fatalf("from-scratch batch: %s", stderr)
	}
	d, err = privateDemoLoad(c)
	if err != nil || len(d.Runs) != 3 {
		t.Fatalf("from-scratch persisted runs: %v", err)
	}
	expected := map[string]bool{"documents": true, "simple": true, "blank": true}
	for _, run := range d.Runs {
		if !expected[run.Project] || run.Task != "Review the created workspaces" || run.Mode != "plan" || run.Phase != "queued" || run.PID != 0 {
			t.Fatal("from-scratch batch changed target/task/mode or started work")
		}
		delete(expected, run.Project)
	}
	if len(expected) != 0 || len(d.Groups) != 0 {
		t.Fatal("from-scratch batch omitted projects or depended on seeded groups")
	}
}
