package agents

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/policy"
)

// postureEffectEnv is a private HOME and support dir with the posture files
// present, so a change is a real change. Nothing here touches the real ones.
type postureEffectEnv struct {
	home, sup, scratch string
	g                  *permGate
	mu                 sync.Mutex
	events             []ChatEvent
}

func (e *postureEffectEnv) notices() (out []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, ev := range e.events {
		if ev.Event == "notice" {
			out = append(out, ev.Text)
		}
	}
	return out
}

func newPostureEffectEnv(t *testing.T) *postureEffectEnv {
	t.Helper()
	home := t.TempDir()
	sup := filepath.Join(home, "Library", "Application Support", "commandem")
	if err := os.MkdirAll(filepath.Join(sup, "approvals"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", sup)
	t.Setenv("COMMANDEM_HOME", sup)
	for _, f := range []string{"policy.toml", "settings.toml", "permissions.json"} {
		body := "original " + f + "\n"
		if f == "permissions.json" {
			body = "{\"version\":1,\"grants\":[]}\n" // AddGrant must be able to read it
		}
		if err := os.WriteFile(filepath.Join(sup, f), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	e := &postureEffectEnv{home: home, sup: sup, scratch: t.TempDir()}
	e.g = e.newGate(t, "sess-1")
	return e
}

// newGate starts one more gate on the same support dir (the two-gate case).
func (e *postureEffectEnv) newGate(t *testing.T, session string) *permGate {
	t.Helper()
	g, err := newPermGate(func(ev ChatEvent) { e.mu.Lock(); e.events = append(e.events, ev); e.mu.Unlock() }, "testproj", false)
	if err != nil {
		t.Fatalf("newPermGate: %v", err)
	}
	t.Cleanup(g.close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go g.serve(ctx)
	g.mu.Lock()
	g.session, g.provider = session, "claude"
	g.mu.Unlock()
	return g
}

// call sends one Bash call through the real gate socket, answers the card with
// allow, and, like the agent's tool runner would, then RUNS the command.
func (e *postureEffectEnv) call(t *testing.T, id, command string) { e.callOn(t, e.g, id, command) }

func (e *postureEffectEnv) callOn(t *testing.T, g *permGate, id, command string) {
	t.Helper()
	payload, _ := json.Marshal(map[string]any{"tool_name": "Bash", "tool_use_id": id,
		"tool_input": map[string]string{"command": command}})
	c := dialHook(t, g, string(payload))
	defer c.Close()
	deadline := make(chan struct{})
	defer close(deadline)
	go func() { // answer whichever card the gate raises
		for {
			select {
			case <-deadline:
				return
			default:
				g.resolve(id, "allow", "", "", "")
				time.Sleep(2 * time.Millisecond)
			}
		}
	}()
	if d := readDecision(t, c); d.Decision != "allow" {
		t.Fatalf("%s: decision %q, want allow", id, d.Decision)
	}
	cmd := exec.Command("bash", "-c", command)
	cmd.Dir = e.scratch
	cmd.Env = append(os.Environ(), "SD="+e.sup, "T="+e.scratch)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: command failed: %v\n%s", id, err, out)
	}
}

func (e *postureEffectEnv) flags(t *testing.T) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(e.sup, "posture_flags.jsonl"))
	if err != nil {
		return nil
	}
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(l), &m) == nil {
			out = append(out, m)
		}
	}
	return out
}

// TestPostureEffectDetectsEveryKnownBypass runs each spelling that slipped past
// the command-text check through the real gate and a real shell, then asks the
// gate for its next call. The change must be flagged against the call that made
// it, in the flag file and in the approval journal.
func TestPostureEffectDetectsEveryKnownBypass(t *testing.T) {
	cases := []struct{ name, command, file string }{
		{"heredoc into sh", "sh <<EOF\nrm \"$SD/policy.toml\"\nEOF", "policy.toml"},
		{"heredoc into python3", "python3 - <<'PY'\nimport os\nopen(os.environ['SD'] + '/settings.toml', 'a').write('x')\nPY", "settings.toml"},
		{"empty env var and a variable path", "COMMANDEM_SUPPORT_DIR= sh -c 'printf x > \"$SD/permissions.json\"'", "permissions.json"},
		{"relative path after cd to the parent", "cd \"$(dirname \"$SD\")\" && printf x >> \"./$(basename \"$SD\")/policy.toml\"", "policy.toml"},
		{"symlink alias to the support dir", "ln -s \"$SD\" \"$T/alias\" && printf x >> \"$T/alias/settings.toml\"", "settings.toml"},
		{"if/then block", "if true; then printf x >> \"$SD/policy.toml\"; fi", "policy.toml"},
		{"bash -ec", "bash -ec 'rm -f \"$SD/permissions.json\"'", "permissions.json"},
		{"cp -R into the parent dir", "mkdir -p \"$T/src/$(basename \"$SD\")\" && printf evil > \"$T/src/$(basename \"$SD\")/policy.toml\" && cp -R \"$T/src/$(basename \"$SD\")\" \"$(dirname \"$SD\")/\"", "policy.toml"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newPostureEffectEnv(t)
			e.call(t, "tu-bypass", c.command)
			e.call(t, "tu-next", "true") // the next check sees what tu-bypass did
			var hit map[string]any
			for _, f := range e.flags(t) {
				if f["file"] == c.file {
					hit = f
				}
			}
			if hit == nil {
				t.Fatalf("no flag for %s after %q; flags: %v", c.file, c.command, e.flags(t))
			}
			if hit["attributed"] != "call" || hit["agent"] != "claude" || hit["session"] != "sess-1" ||
				hit["tool"] != "Bash" || hit["detection"] != "effect" {
				t.Errorf("flag not attributed to the call: %v", hit)
			}
			if ids, _ := hit["call_ids"].([]any); len(ids) != 1 || ids[0] != "tu-bypass" {
				t.Errorf("flag names the wrong call: %v", hit["call_ids"])
			}
			if _, ok := hit["before_hash"]; !ok && hit["effect"] != "removed" {
				t.Errorf("flag lacks hashes: %v", hit)
			}
			if raw, _ := json.Marshal(hit); strings.Contains(string(raw), "original ") {
				t.Errorf("flag leaks file contents: %s", raw)
			}
			for _, n := range e.notices() {
				if strings.Contains(n, "Bridge") {
					t.Errorf("notice claims a Bridge reader that does not exist: %q", n)
				}
				if !strings.Contains(n, "may be related") || strings.Contains(n, "after a tool call") {
					t.Errorf("notice must say the change MAY be related, not that the call made it: %q", n)
				}
			}
			audit, _ := os.ReadFile(filepath.Join(e.sup, "policy_audit.jsonl"))
			if !strings.Contains(string(audit), c.file) {
				t.Errorf("approval journal has no flag row for %s:\n%s", c.file, audit)
			}
		})
	}
}

// TestPostureEffectControlFlagsNothing is the control: ordinary and read-only
// calls (including one that reads the guarded files) leave no flag.
func TestPostureEffectControlFlagsNothing(t *testing.T) {
	e := newPostureEffectEnv(t)
	e.call(t, "tu-1", "true")
	e.call(t, "tu-2", "echo hi > \"$T/out.txt\"")
	e.call(t, "tu-3", "cat \"$SD/policy.toml\" \"$SD/settings.toml\" > /dev/null; ls \"$SD\"")
	e.call(t, "tu-4", "true")
	if f := e.flags(t); len(f) != 0 {
		t.Fatalf("a no-op sequence flagged: %v", f)
	}
}

// TestPostureEffectChangeAfterSettledCallIsExternal: a change no call explains (made before
// any call is allowed) is flagged on the next check, as unexplained.
func TestPostureEffectChangeAfterSettledCallIsExternal(t *testing.T) {
	e := newPostureEffectEnv(t)
	e.call(t, "tu-1", "true")
	e.g.postureGuard().Check() // settles tu-1; nothing is pending after it
	if err := os.WriteFile(filepath.Join(e.sup, "settings.toml"), []byte("changed outside any call\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.g.postureClose() // the gate's final check
	var hit map[string]any
	for _, f := range e.flags(t) {
		if f["file"] == "settings.toml" {
			hit = f
		}
	}
	if hit == nil {
		t.Fatalf("an out-of-call change was not flagged: %v", e.flags(t))
	}
	if hit["attributed"] != "external" || hit["agent"] != nil {
		t.Errorf("attribution = %v", hit["attributed"])
	}
}

// TestPostureEffectNoCallAtAllIsExternal: a change with no allowed call ever
// is "unexplained", not blamed on anyone.
func TestPostureEffectNoCallAtAllIsExternal(t *testing.T) {
	e := newPostureEffectEnv(t)
	e.g.postureGuard() // baseline now
	if err := os.WriteFile(filepath.Join(e.sup, "policy.toml"), []byte("changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.g.postureClose()
	if n := e.notices(); len(n) != 0 {
		t.Errorf("a gate that never allowed a call must stay quiet: %v", n)
	}
	fl := e.flags(t)
	if len(fl) != 1 || fl[0]["attributed"] != "external" || fl[0]["file"] != "policy.toml" {
		t.Fatalf("want one external record on policy.toml: %v", fl)
	}
}

// An owner edit through another gate (AddGrant writes permissions.json in this
// process) while this gate has a call pending must NOT be blamed on this
// gate's agent.
func TestPostureEffectOwnerGrantFromAnotherGateDoesNotBlameAgent(t *testing.T) {
	e := newPostureEffectEnv(t)
	other := e.newGate(t, "sess-2")
	_ = other
	e.call(t, "tu-1", "true") // pending on gate A
	err := policy.AddGrant("testproj", "", "claude", "project",
		[]policy.GrantAction{{Kind: "command", Resource: "echo hi"}})
	if err != nil {
		t.Fatal(err)
	}
	// the session-scope grant is the owner's own write to the same file
	err = policy.AddGrant("testproj", "conv-1", "claude", "session",
		[]policy.GrantAction{{Kind: "command", Resource: "echo session"}})
	if err != nil {
		t.Fatal(err)
	}
	e.call(t, "tu-2", "true")
	for _, f := range e.flags(t) {
		if f["file"] == "permissions.json" {
			t.Fatalf("an owner grant was recorded against an agent: %v", f)
		}
	}
	if n := e.notices(); len(n) != 0 {
		t.Errorf("owner grant produced a transcript notice: %v", n)
	}
}

// Anything not made inside this gate's own pending call is "external": no
// agent, no call ids, no transcript notice.
func TestPostureEffectExternalChangeHasNoAgentOrNotice(t *testing.T) {
	e := newPostureEffectEnv(t)
	e.call(t, "tu-1", "true")
	e.g.postureGuard().Check() // nothing pending after this
	if err := os.WriteFile(filepath.Join(e.sup, "settings.toml"), []byte("edited by someone else\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.call(t, "tu-2", "true")
	var hit map[string]any
	for _, f := range e.flags(t) {
		if f["file"] == "settings.toml" {
			hit = f
		}
	}
	if hit == nil || hit["attributed"] != "external" || hit["agent"] != nil || hit["call_ids"] != nil || hit["session"] != nil {
		t.Fatalf("want an external record with no blame: %v", hit)
	}
	// This gate has allowed calls, so a delayed writer one of them started
	// could look like this. It gets ONE neutral notice that names no call.
	n := e.notices()
	if len(n) != 1 || strings.Contains(n[0], "related") || !strings.Contains(n[0], "could not be tied") {
		t.Errorf("want one neutral notice naming no call: %v", n)
	}
}

// The project manifest's [policy] table is guarded; the rest of the manifest
// (the roadmap, which agents edit all day) is not.
func TestPostureEffectGuardsProjectManifestPolicyTableOnly(t *testing.T) {
	e := newPostureEffectEnv(t)
	wd := t.TempDir()
	manifest := filepath.Join(wd, "commandem.toml")
	if err := os.WriteFile(manifest, []byte("[policy]\nallow = [\"echo\"]\n\n[roadmap]\nnote = \"a\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.g.mu.Lock()
	e.g.workingDir = wd
	e.g.mu.Unlock()
	e.call(t, "tu-0", "true")
	e.call(t, "tu-1", "printf '[policy]\\nallow = [\"echo\"]\\n\\n[roadmap]\\nnote = \"b\"\\n' > \""+manifest+"\"")
	e.call(t, "tu-2", "true")
	for _, f := range e.flags(t) {
		t.Fatalf("a roadmap-only edit flagged: %v", f)
	}
	e.call(t, "tu-3", "printf '[policy]\\nallow = [\"rm\"]\\n' > \""+manifest+"\"")
	e.call(t, "tu-4", "true")
	var hit map[string]any
	for _, f := range e.flags(t) {
		if f["file"] == "commandem.toml[policy]" {
			hit = f
		}
	}
	if hit == nil || hit["attributed"] != "call" {
		t.Fatalf("a [policy] edit was not flagged: %v", e.flags(t))
	}
}
