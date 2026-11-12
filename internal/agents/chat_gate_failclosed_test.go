package agents

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// gateFixture installs a fake claude that records every spawn and its argv.
func gateFixture(t *testing.T) (home, spawns, argvLog string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_POWER_MODE", "")
	t.Setenv("COMMANDEM_CHAT_ALLOW_OVERRIDE", "")
	spawns = filepath.Join(home, "spawns")
	argvLog = filepath.Join(home, "argv")
	t.Setenv("CM_GATE_SPAWNS", spawns)
	t.Setenv("CM_GATE_ARGV", argvLog)
	bin := filepath.Join(home, "claude")
	script := `#!/bin/sh
printf 'spawn\n' >> "$CM_GATE_SPAWNS"
printf '%s\n' "$*" >> "$CM_GATE_ARGV"
printf '%s\n' '{"type":"system","subtype":"init","session_id":"gate-fx","model":"opus"}'
IFS= read -r turn || exit 0
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"session_id":"gate-fx","result":"ok"}'
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	return home, spawns, argvLog
}

func runGateChat(t *testing.T, opts ChatOpts) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	opts.NoSeed = true
	var out bytes.Buffer
	err := Chat(ctx, opts, strings.NewReader("{\"text\":\"hi\"}\n"), &out)
	return out.String(), err
}

func TestPermGateLongTMPDIRStillGetsShortGate(t *testing.T) {
	long := filepath.Join(t.TempDir(), strings.Repeat("harbor-root-", 10), "tmp")
	if err := os.MkdirAll(long, 0o700); err != nil {
		t.Fatal(err)
	}
	if len(long) < 120 {
		t.Fatalf("fixture TMPDIR only %d bytes", len(long))
	}
	t.Setenv("TMPDIR", long)
	g, err := newPermGate(func(ChatEvent) {}, "p", false)
	if err != nil {
		t.Fatalf("gate must not depend on TMPDIR length: %v", err)
	}
	defer g.close()
	if len(g.sock) > permGateMaxSockPath {
		t.Fatalf("socket path %d bytes: %s", len(g.sock), g.sock)
	}
	if strings.HasPrefix(g.sock, long) {
		t.Fatalf("socket placed under TMPDIR: %s", g.sock)
	}
	fi, err := os.Stat(filepath.Dir(g.sock))
	if err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("gate dir not private: %v %v", fi, err)
	}
}

func TestPermGateFailsClosedInEveryInteractiveBranch(t *testing.T) {
	cases := []struct {
		name  string
		mode  string
		power bool
		ovr   bool
		auto  AutonomyTier
	}{
		{name: "default", mode: "default"},
		{name: "acceptEdits", mode: "acceptEdits"},
		{name: "bypass-power", mode: "bypassPermissions", power: true},
		{name: "bypass-override", mode: "bypassPermissions", ovr: true},
		{name: "guarded-power", mode: "bypassPermissions", power: true, auto: AutonomyGuarded},
		{name: "guardedweb-override", mode: "bypassPermissions", ovr: true, auto: AutonomyGuardedWeb},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home, spawns, _ := gateFixture(t)
			old := permGateBase
			permGateBase = func() (string, error) { return "", errors.New("forced gate failure") }
			t.Cleanup(func() { permGateBase = old })
			if tc.power {
				t.Setenv("COMMANDEM_POWER_MODE", "1")
			}
			out, err := runGateChat(t, ChatOpts{Project: "gate-fx", WorkingDir: home, Mode: tc.mode,
				InteractiveApproval: true, AllowOverride: tc.ovr, Autonomy: tc.auto})
			if err == nil {
				t.Fatalf("expected refusal; output:\n%s", out)
			}
			if _, serr := os.Stat(spawns); serr == nil {
				t.Fatal("provider was spawned despite missing gate")
			}
			if n := strings.Count(out, "interactive approval is unavailable"); n != 2 {
				// one system message + one error event, same plain text
				t.Fatalf("want one notice (message+error event), got %d:\n%s", n, out)
			}
			if !strings.Contains(out, "forced gate failure") {
				t.Fatalf("notice lacks reason:\n%s", out)
			}
		})
	}
}

func TestPermGateGuardedWithoutApprovalDemotesToFullWall(t *testing.T) {
	home, spawns, argvLog := gateFixture(t)
	old := permGateBase
	permGateBase = func() (string, error) { return "", errors.New("forced gate failure") }
	t.Cleanup(func() { permGateBase = old })
	out, err := runGateChat(t, ChatOpts{Project: "gate-fx", WorkingDir: home, Mode: "bypassPermissions", Autonomy: AutonomyGuarded})
	if err != nil {
		t.Fatalf("chat: %v\n%s", err, out)
	}
	if _, serr := os.Stat(spawns); serr != nil {
		t.Fatal("expected a spawn under the full static wall")
	}
	argv, _ := os.ReadFile(argvLog)
	a := string(argv)
	if strings.Contains(a, "--settings") {
		t.Fatalf("no gate, yet --settings present: %s", a)
	}
	if !strings.Contains(a, "--disallowedTools") || !strings.Contains(a, "WebFetch") {
		t.Fatalf("full wall (incl. liftable WebFetch) not applied: %s", a)
	}
	if !strings.Contains(out, "approval gate unavailable") {
		t.Fatalf("no visible notice:\n%s", out)
	}
}

func TestPermGateNormalPathUnchanged(t *testing.T) {
	home, _, argvLog := gateFixture(t)
	out, err := runGateChat(t, ChatOpts{Project: "gate-fx", WorkingDir: home, Mode: "default", InteractiveApproval: true})
	if err != nil {
		t.Fatalf("chat: %v\n%s", err, out)
	}
	argv, _ := os.ReadFile(argvLog)
	a := string(argv)
	if !strings.Contains(a, "--settings") || !strings.Contains(a, "__chat-permission-hook") {
		t.Fatalf("gate not installed on normal path: %s", a)
	}
	if strings.Contains(out, "unavailable") {
		t.Fatalf("unexpected notice:\n%s", out)
	}
}
