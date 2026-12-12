package agents

import (
	"bytes"
	"context"
	"fmt"
	"github.com/CommandemAI/commandem/internal/policy"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func compatFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "claude_2.1.346", name+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestKeepAliveDoesNotResetWatchdog(t *testing.T) {
	keep := compatFixture(t, "keep_alive")
	progress := compatFixture(t, "progress")
	for _, tc := range []struct {
		name  string
		input []byte
		want  bool
	}{
		{"heartbeat", keep, false}, {"repeated", bytes.Repeat(keep, 3), false},
		{"progress", progress, true}, {"mixed", append(append([]byte{}, keep...), progress...), true},
		{"blank", []byte("\n"), false},
		{"incomplete", []byte(`{"type":"stream_event"`), false},
		{"malformed", []byte("not json\n"), false},
	} {
		for _, size := range []int{1, 7, 4096} {
			t.Run(fmt.Sprintf("%s/%d", tc.name, size), func(t *testing.T) {
				w := newStallWatchdog(bytes.NewReader(tc.input))
				buf := make([]byte, size)
				for {
					_, err := w.Read(buf)
					if err == io.EOF {
						break
					}
					if err != nil {
						t.Fatal(err)
					}
				}
				if got := len(w.reset) > 0; got != tc.want {
					t.Fatalf("watchdog reset=%v, want %v", got, tc.want)
				}
			})
		}
	}
	if !knownClaudeTypes["keep_alive"] {
		t.Error("keep_alive falsely reported as schema drift")
	}
	if ev := mapClaudeEvent(keep, time.Time{}); len(ev) != 0 {
		t.Fatalf("heartbeat rendered: %+v", ev)
	}
}

func TestIsErrorSubtype(t *testing.T) {
	for _, line := range bytes.Split(bytes.TrimSpace(compatFixture(t, "errors")), []byte("\n")) {
		ev := mapClaudeEvent(line, time.Time{})
		subtype := strings.Split(string(line), `"subtype":"`)[1]
		subtype = strings.Split(subtype, `"`)[0]
		if len(ev) != 1 || ev[0].Event != "error" || !strings.Contains(ev[0].Message, subtype) {
			t.Errorf("missing subtype %s: %+v", subtype, ev)
		}
		d := parseAgentRunDetailObserved(bytes.NewReader(append(line, '\n')), "", "", nil, nil)
		if !strings.Contains(d.errMsg, subtype) {
			t.Errorf("headless error omitted subtype: %q", d.errMsg)
		}
	}
}

func TestKeepAliveStreamStillStalls(t *testing.T) {
	for _, progress := range []bool{false, true} {
		t.Run(fmt.Sprint(progress), func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			t.Setenv("COMMANDEM_EGRESS_SANDBOX", "0")
			t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
			t.Setenv("COMMANDEM_TURN_STALL_TIMEOUT", "1s")
			fixture := "keep_alive"
			if progress {
				fixture = "progress"
			}
			stream := filepath.Join(dir, "stream.jsonl")
			if err := os.WriteFile(stream, compatFixture(t, fixture), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMPAT_STREAM", stream)
			bin := filepath.Join(dir, "claude")
			script := "#!/bin/sh\ni=0\nwhile [ $i -lt 15 ]; do cat \"$COMPAT_STREAM\"; sleep 0.15; i=$((i+1)); done\nprintf '%s\\n' '{\"type\":\"result\",\"result\":\"done\",\"is_error\":false}'\n"
			if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			result, _, _, err := runClaudeTurnLocked(ctx, dir, "test", "plan", "", "", "", 0, false, nil)
			if progress {
				if err != nil || result != "done" {
					t.Fatalf("real progress was killed: result=%q err=%v", result, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "no output") {
				t.Fatalf("heartbeat-only stream must stall: %v", err)
			}
		})
	}
}

func TestAllowAccountSwitch(t *testing.T) {
	for _, version := range []string{"2.1.340", "2.1.341", "2.1.346", "2.2.0", "3.0.0", "unknown", "2.1.341-rc.1"} {
		t.Run(version, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			t.Setenv("COMMANDEM_EGRESS_SANDBOX", "0")
			t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
			bin := filepath.Join(dir, "claude")
			argv := filepath.Join(dir, "argv")
			t.Setenv("COMPAT_ARGV", argv)
			script := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo '" + version + " (Claude Code)'; exit; fi\nprintf '%s\\n' \"$@\" > \"$COMPAT_ARGV\"\nprintf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"result\":\"done\",\"is_error\":false}'\n"
			if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
			supported := version == "2.1.341" || version == "2.1.346" || version == "2.2.0" || version == "3.0.0"
			for _, resume := range []string{"", "saved-session"} {
				want := supported && resume != ""
				for _, fork := range []bool{false, true} {
					args := chatArgs(policy.EffectiveFor(""), "plan", resume, fork, "", "", "", false, false, AutonomyStandard)
					if got := contains(args, "--allow-account-switch"); got != want {
						t.Errorf("chat resume=%q fork=%v flag=%v want=%v", resume, fork, got, want)
					}
				}
				_, _, _, err := runClaudeTurnLocked(context.Background(), dir, "test", "plan", "", "", resume, 0, false, nil)
				if err != nil {
					t.Fatal(err)
				}
				b, err := os.ReadFile(argv)
				if err != nil {
					t.Fatal(err)
				}
				if got := contains(strings.Fields(string(b)), "--allow-account-switch"); got != want {
					t.Errorf("headless resume=%q flag=%v want=%v", resume, got, want)
				}
			}
		})
	}
}

func TestClaudeVersionProbedOncePerBinary(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	counter := filepath.Join(dir, "probes")
	write := func(version string) {
		script := "#!/bin/sh\necho x >> '" + counter + "'\necho '" + version + " (Claude Code)'\n"
		if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	probes := func() int {
		b, _ := os.ReadFile(counter)
		return strings.Count(string(b), "x")
	}
	write("2.1.346")
	if got := claudeAccountSwitchArgsKnown(bin); len(got) != 0 || probes() != 0 {
		t.Fatalf("known-only lookup must not run the binary: args=%v probes=%d", got, probes())
	}
	for i := 0; i < 3; i++ {
		if got := claudeAccountSwitchArgs(bin); !contains(got, "--allow-account-switch") {
			t.Fatalf("spawn %d: flag missing: %v", i, got)
		}
	}
	if probes() != 1 {
		t.Fatalf("three spawns of one binary probed %d times, want 1", probes())
	}
	if got := claudeAccountSwitchArgsKnown(bin); !contains(got, "--allow-account-switch") {
		t.Fatalf("cached version not used by known-only lookup: %v", got)
	}
	// A changed binary (new size) is probed again.
	write("2.1.340 padding")
	if got := claudeAccountSwitchArgs(bin); len(got) != 0 {
		t.Fatalf("older rewritten binary got the flag: %v", got)
	}
	if probes() != 2 {
		t.Fatalf("changed binary probed %d times in total, want 2", probes())
	}
}

func TestClaudeVersionLearnedFromInitNeedsNoProbe(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	rememberClaudeVersion(bin, "2.1.346")
	before := claudeVersionProbes.Load()
	if got := claudeAccountSwitchArgs(bin); !contains(got, "--allow-account-switch") {
		t.Fatalf("remembered version ignored: %v", got)
	}
	if claudeVersionProbes.Load() != before {
		t.Fatal("a remembered version still triggered a probe")
	}
}

func TestClaudeVersionProbeIsolated(t *testing.T) {
	dir := t.TempDir()
	out := t.TempDir()
	bin := filepath.Join(dir, "claude")
	script := "#!/bin/sh\necho stray > agent-output.txt\necho \"$PROJECT_SECRET\" > '" + filepath.Join(out, "env") + "'\npwd > '" + filepath.Join(out, "cwd") + "'\necho '2.1.346 (Claude Code)'\n"
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROJECT_SECRET", "leaked")
	t.Chdir(dir)
	if got := claudeAccountSwitchArgs(bin); !contains(got, "--allow-account-switch") {
		t.Fatalf("flag missing: %v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "agent-output.txt")); err == nil {
		t.Fatal("probe wrote into the caller's working directory")
	}
	if b, _ := os.ReadFile(filepath.Join(out, "env")); strings.Contains(string(b), "leaked") {
		t.Fatal("probe inherited project environment")
	}
	cwd, _ := os.ReadFile(filepath.Join(out, "cwd"))
	if p := strings.TrimSpace(string(cwd)); p == "" || p == dir {
		t.Fatalf("probe cwd = %q", p)
	}
	if m, _ := filepath.Glob(filepath.Join(os.TempDir(), "commandem-claude-version-*")); len(m) != 0 {
		t.Fatalf("probe temp dir not removed: %v", m)
	}
}
