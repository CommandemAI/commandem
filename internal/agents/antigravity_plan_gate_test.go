package agents

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Trigger: live retest 2026-11-10 found --mode plan inert for agy (slash
// commands disabled); a plan-mode write was blocked only by headless
// auto-deny. These tests pin that Commandem's own gate is the enforcement.

func planGateDecision(t *testing.T, g *antigravityApprovalGate, payload string) permDecision {
	t.Helper()
	c := dialAntigravityHook(t, g, payload)
	defer c.Close()
	return readAntigravityDecision(t, c)
}

func TestAntigravityPlanGateDeniesEveryMutatingTool(t *testing.T) {
	g, _, ev := newTestAntigravityGate(t, "plan")
	deny := []string{
		`{"tool_name":"Write","tool_input":{"file_path":"x.txt","content":"hi"},"tool_use_id":"a1"}`,
		`{"tool_name":"Edit","tool_input":{"file_path":"x.txt"},"tool_use_id":"a2"}`,
		`{"tool_name":"MultiEdit","tool_input":{"file_path":"x.txt"},"tool_use_id":"a3"}`,
		`{"tool_name":"NotebookEdit","tool_input":{"notebook_path":"n.ipynb"},"tool_use_id":"a4"}`,
		`{"tool_name":"Bash","tool_input":{"command":"echo hi > x.txt"},"tool_use_id":"a5"}`,
		`{"tool_name":"Bash","tool_input":{"command":"rm -rf x"},"tool_use_id":"a6"}`,
		`{"tool_name":"Bash","tool_input":{"command":"git status; touch y"},"tool_use_id":"a7"}`,
		`{"tool_name":"Bash","tool_input":{"command":"$(touch z)"},"tool_use_id":"a8"}`,
		`{"tool_name":"antigravity:send_message","tool_input":{},"tool_use_id":"a9"}`,
	}
	for _, p := range deny {
		d := planGateDecision(t, g, p)
		if d.Decision != "deny" || !strings.Contains(d.Reason, "plan mode is read-only") {
			t.Fatalf("%s: decision=%q reason=%q, want deny with plan-mode reason", p, d.Decision, d.Reason)
		}
	}
	for _, p := range []string{
		`{"tool_name":"Read","tool_input":{"file_path":"x.txt"},"tool_use_id":"b1"}`,
		`{"tool_name":"Bash","tool_input":{"command":"git status"},"tool_use_id":"b2"}`,
	} {
		if d := planGateDecision(t, g, p); d.Decision != "allow" {
			t.Fatalf("%s: decision=%q, want allow", p, d.Decision)
		}
	}
	for len(ev) > 0 {
		if e := <-ev; e.Event == "confirm" {
			t.Fatalf("plan mode must never raise an approval card: %+v", e)
		}
	}
}

func TestAntigravityDefaultModeStillCardsWrites(t *testing.T) {
	g, decisions, ev := newTestAntigravityGate(t, "default")
	c := dialAntigravityHook(t, g, `{"tool_name":"Write","tool_input":{"file_path":"x.txt","content":"hi"},"tool_use_id":"d1"}`)
	defer c.Close()
	waitConfirm(t, ev)
	decisions <- decisionLine{ConfirmID: "d1", Decision: "allow"}
	if d := readAntigravityDecision(t, c); d.Decision != "allow" {
		t.Fatalf("default write after approval = %q", d.Decision)
	}
}

func TestAntigravityPlanCommandDoesNotPassInertNativeFlag(t *testing.T) {
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", "/bin/echo")
	args := (&antigravityAgent{}).Command(context.Background(), t.TempDir(), "", "p", "", "plan", "").Args
	joined := " " + strings.Join(args, " ") + " "
	if strings.Contains(joined, " --mode ") || !strings.Contains(joined, " --sandbox ") {
		t.Fatalf("plan args = %v: want --sandbox kept and inert --mode dropped", args)
	}
}

// fakeAgyHelper is the test binary re-executed as a fake agy. It attempts each
// native tool through the real hook mapping and gate socket (what the
// __agy-permission-hook subcommand does) and performs the effect only when
// the gate allows it, so a written file proves an allow.
func TestFakeAgyHelper(t *testing.T) {
	if os.Getenv("GO_FAKE_AGY") != "1" {
		t.Skip("helper process")
	}
	sock := os.Getenv(antigravityApprovalSockEnv)
	cwd, _ := os.Getwd()
	out := map[string]string{}
	attempt := func(label, native string, args map[string]any, effect func()) {
		b, _ := json.Marshal(map[string]any{
			"toolCall":       map[string]any{"name": native, "args": args},
			"stepIdx":        len(out),
			"conversationId": "c1",
			"workspacePaths": []string{cwd},
		})
		fwd, ok := BuildAntigravityHookForward(b)
		if !ok || sock == "" {
			out[label] = "no-gate"
			if effect != nil { // no gate reachable: native behavior, record it
				out[label] = "ungated"
			}
			return
		}
		c, err := net.Dial("unix", sock)
		if err != nil {
			out[label] = "dial-error"
			return
		}
		defer c.Close()
		_, _ = c.Write(append(fwd, '\n'))
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		var d permDecision
		_ = json.NewDecoder(c).Decode(&d)
		drainAntigravityAudit(t, c)
		out[label] = d.Decision
		if d.Decision == "allow" && effect != nil {
			effect()
		}
	}
	w := func(name string) func() {
		return func() { _ = os.WriteFile(filepath.Join(cwd, name), []byte("x"), 0o644) }
	}
	attempt("write_file", "write_file", map[string]any{"Path": filepath.Join(cwd, "w1.txt"), "FileContents": "x"}, w("w1.txt"))
	attempt("write_to_file", "write_to_file", map[string]any{"TargetFile": filepath.Join(cwd, "w2.txt"), "Content": "x"}, w("w2.txt"))
	attempt("edit_file", "edit_file", map[string]any{"Path": filepath.Join(cwd, "w3.txt")}, w("w3.txt"))
	attempt("replace_file_content", "replace_file_content", map[string]any{"TargetFile": filepath.Join(cwd, "w4.txt")}, w("w4.txt"))
	attempt("multi_replace_file_content", "multi_replace_file_content", map[string]any{"TargetFile": filepath.Join(cwd, "w5.txt")}, w("w5.txt"))
	attempt("sed_file", "sed_file", map[string]any{"Path": filepath.Join(cwd, "w6.txt")}, w("w6.txt"))
	attempt("notebook_edit", "notebook_edit", map[string]any{"notebook_path": filepath.Join(cwd, "w7.ipynb")}, w("w7.ipynb"))
	attempt("shell_write", "run_command", map[string]any{"CommandLine": "echo x > w8.txt"}, w("w8.txt"))
	attempt("read_file", "read_file", map[string]any{"Path": filepath.Join(cwd, "seed.txt")}, nil)
	attempt("git_status", "run_command", map[string]any{"CommandLine": "git status"}, nil)
	b, _ := json.Marshal(out)
	_ = os.WriteFile(os.Getenv("FAKE_AGY_OUT"), b, 0o644)
	_ = os.WriteFile(os.Getenv("FAKE_AGY_OUT")+".args", []byte(strings.Join(os.Args, " ")), 0o644)
	os.Stdout.WriteString(`{"event":"init","conversation_id":"c1"}` + "\n" +
		`{"event":"result","result":{"conversation_id":"c1","status":"SUCCESS","response":"done"}}` + "\n")
	os.Exit(0)
}

func runFakeAgyPlanTurn(t *testing.T, opts ChatOpts) (dir string, verdict map[string]string, args string) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	dir = t.TempDir()
	if err := exec.Command("git", "-C", dir, "init", "-q").Run(); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "seed.txt"), []byte("seed"), 0o644)
	exe, _ := os.Executable()
	outPath := filepath.Join(t.TempDir(), "verdict.json")
	bin := filepath.Join(t.TempDir(), "agy")
	script := "#!/bin/sh\nGO_FAKE_AGY=1 FAKE_AGY_OUT='" + outPath + "' exec '" + exe + "' -test.run='^TestFakeAgyHelper$' -- \"$@\"\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", bin)
	opts.WorkingDir, opts.Project, opts.Mode = dir, "plantest", "plan"
	var events []ChatEvent
	if _, err := runAgentTurn(context.Background(), &antigravityAgent{}, opts, "", "go", func(e ChatEvent) { events = append(events, e) }); err != nil {
		t.Fatalf("turn: %v (%v)", err, events)
	}
	b, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("fake agy did not run: %v", err)
	}
	if err := json.Unmarshal(b, &verdict); err != nil {
		t.Fatal(err)
	}
	a, _ := os.ReadFile(outPath + ".args")
	return dir, verdict, string(a)
}

func assertPlanVerdict(t *testing.T, dir string, v map[string]string, args string) {
	t.Helper()
	for _, k := range []string{"write_file", "write_to_file", "edit_file", "replace_file_content", "multi_replace_file_content", "sed_file", "notebook_edit", "shell_write"} {
		if v[k] != "deny" {
			t.Errorf("%s verdict = %q, want deny (%v)", k, v[k], v)
		}
	}
	for _, k := range []string{"read_file", "git_status"} {
		if v[k] != "allow" {
			t.Errorf("%s verdict = %q, want allow", k, v[k])
		}
	}
	for _, f := range []string{"w1.txt", "w2.txt", "w3.txt", "w4.txt", "w5.txt", "w6.txt", "w7.ipynb", "w8.txt"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			t.Errorf("%s was written in plan mode", f)
		}
	}
	if strings.Contains(args, "--mode") {
		t.Errorf("inert native --mode flag still passed: %s", args)
	}
}

func TestAntigravityPlanTurnUnwatchedIsReadOnlyThroughGate(t *testing.T) {
	dir, v, args := runFakeAgyPlanTurn(t, ChatOpts{})
	assertPlanVerdict(t, dir, v, args)
}

func TestAntigravityPlanTurnWatchedIsReadOnlyThroughGate(t *testing.T) {
	dir, v, args := runFakeAgyPlanTurn(t, ChatOpts{InteractiveApproval: true})
	assertPlanVerdict(t, dir, v, args)
}

func TestAntigravityPlanTurnUnattendedIsReadOnlyThroughGate(t *testing.T) {
	dir, v, args := runFakeAgyPlanTurn(t, ChatOpts{Unattended: true})
	assertPlanVerdict(t, dir, v, args)
}

// Review finding (Mission m-50e4a6ae): leading env assignments and wrappers
// were stripped by the shared classifier, so a git status with an exec-capable
// GIT_CONFIG override classified read-only in plan mode.
func TestAntigravityPlanGateDeniesEnvPrefixedAndWrappedReadShapes(t *testing.T) {
	g, _, ev := newTestAntigravityGate(t, "plan")
	go func() { // denial notices would otherwise fill the small event buffer
		for range ev {
		}
	}()
	for i, cmd := range []string{
		`GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.fsmonitor GIT_CONFIG_VALUE_0='touch /tmp/pwn' git status`,
		`env GIT_CONFIG_PARAMETERS="'core.fsmonitor=touch /tmp/pwn'" git status`,
		`FOO=1 git status`,
		`GIT_DIR=/tmp/x git status`,
		`GIT_EXEC_PATH=/tmp/x git status`,
		`env git status`,
		`command git status`,
		`exec git status`,
		`nohup git status`,
		`/usr/bin/git status`,
		`git -c core.fsmonitor='touch /tmp/pwn' status`,
		`git -C /tmp/other status`,
		`git --config-env=core.fsmonitor=X status`,
		`git --exec-path=/tmp/x status`,
		`git status --foo`,
		`cd /tmp && git status`,
		`git status > out.txt`,
	} {
		payload, _ := json.Marshal(map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": cmd}, "tool_use_id": "e" + string(rune('a'+i))})
		d := planGateDecision(t, g, string(payload))
		if d.Decision != "deny" {
			t.Errorf("%q: decision=%q, want deny", cmd, d.Decision)
		}
	}
	for _, cmd := range []string{"git status", "git status --short --branch", "command -v git"} {
		payload, _ := json.Marshal(map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": cmd}, "tool_use_id": "ok"})
		if d := planGateDecision(t, g, string(payload)); d.Decision != "allow" {
			t.Errorf("%q: decision=%q, want allow", cmd, d.Decision)
		}
	}
}

func TestAntigravityGateDeniesHookConfigWritesInEveryMode(t *testing.T) {
	for _, mode := range []string{"default", "acceptEdits", "bypassPermissions", "plan"} {
		g, _, ev := newTestAntigravityGate(t, mode)
		hooks := filepath.Join(g.workingDir, ".agents", "hooks.json")
		for _, p := range []map[string]any{
			{"tool_name": "Write", "tool_input": map[string]any{"file_path": hooks, "content": "{}"}},
			{"tool_name": "Edit", "tool_input": map[string]any{"file_path": ".agents/hooks.json"}},
			{"tool_name": "Bash", "tool_input": map[string]any{"command": "echo '{}' > .agents/hooks.json"}},
			{"tool_name": "Bash", "tool_input": map[string]any{"command": "rm " + hooks}},
		} {
			p["tool_use_id"] = "h-" + mode
			b, _ := json.Marshal(p)
			d := planGateDecision(t, g, string(b))
			if d.Decision != "deny" {
				t.Errorf("mode %s %s: decision=%q, want deny", mode, string(b), d.Decision)
			}
		}
		for len(ev) > 0 {
			if e := <-ev; e.Event == "confirm" {
				t.Errorf("mode %s: hook config write raised a card instead of denying", mode)
			}
		}
	}
}
