package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/doctorlive"
)

// stubLiveRunner is the injectable runner: no provider is ever started here.
type stubLiveRunner struct {
	calls []doctorlive.Turn
	obs   func(doctorlive.Turn) doctorlive.Observation
}

func (s *stubLiveRunner) Run(_ context.Context, t doctorlive.Turn) doctorlive.Observation {
	s.calls = append(s.calls, t)
	if s.obs != nil {
		return s.obs(t)
	}
	tok, _ := os.ReadFile(filepath.Join(t.Workdir, doctorlive.TokenFile))
	env := []string{"PATH=/bin"}
	if t.Named {
		env = append(env, t.EnvName+"="+t.ExpectedHome)
	}
	return doctorlive.Observation{Started: true, Env: env, Argv: []string{"/fake/" + t.Provider, "-p"},
		Reply: "READY " + t.Model + "\nTOKEN " + strings.TrimSpace(string(tok))}
}

// liveFakeEnv pins claude to the fake provider (never a real binary) and
// stands in a runner, a terminal answer and a test-binary tripwire verdict.
func liveFakeEnv(t *testing.T, runner doctorlive.Runner, tty bool, answer string) {
	t.Helper()
	fakes, err := filepath.Abs(filepath.Join("..", "..", "test", "fakeagents"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", filepath.Join(fakes, "claude"))
	t.Setenv("FAKE_AGENT_LOG", filepath.Join(t.TempDir(), "fake.log"))
	for _, k := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN", "CLAUDE_CONFIG_DIR"} {
		t.Setenv(k, "")
	}
	oldRunner, oldTTY, oldConfirm := doctorLiveRunner, doctorLiveIsTTY, doctorLiveConfirm
	doctorLiveRunner, doctorLiveIsTTY = runner, func() bool { return tty }
	doctorLiveConfirm = strings.NewReader(answer)
	t.Cleanup(func() { doctorLiveRunner, doctorLiveIsTTY, doctorLiveConfirm = oldRunner, oldTTY, oldConfirm })
}

func TestDoctorLiveUsageErrorsExit2(t *testing.T) {
	r := &stubLiveRunner{}
	liveFakeEnv(t, r, false, "")
	for _, args := range [][]string{
		{"doctor", "--live", "Commandem"},
		{"doctor", "--live", "--account", "work"},
		{"doctor", "--live", "--deps"},
		{"doctor", "--live", "--missions"},
		{"doctor", "--live", "--attribution"},
		{"doctor", "--live", "--links"},
		{"doctor", "--live", "--owner-eye"},
		{"doctor", "--live", "--apply"},
		{"doctor", "--live", "claude", "codex"},
		{"doctor", "--yes"},
		{"doctor", "--dry-run"},
		{"doctor", "--account", "x"},
		{"doctor", "--live", "claude", "--account", "no-such-account"},
	} {
		if code, out := execVerb(t, args...); code != 2 || !strings.Contains(out, "commandem:") {
			t.Errorf("%v: exit %d out %q, want 2 with a `commandem:` error", args, code, out)
		}
	}
	if len(r.calls) != 0 {
		t.Fatalf("usage errors must run nothing: %v", r.calls)
	}
}

func TestDoctorLiveGatesRefuseAgentRunAndPlugin(t *testing.T) {
	for _, env := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Run(env, func(t *testing.T) {
			r := &stubLiveRunner{}
			liveFakeEnv(t, r, true, "y\n")
			t.Setenv(env, "1")
			// Top-level gates (what the shipped binary applies to raw argv).
			gate := agentSelfGate
			if env == "COMMANDEM_PLUGIN" {
				gate = pluginFleetGate
			}
			for _, args := range [][]string{{"doctor", "--live"}, {"doctor", "--live", "--yes"}, {"doctor", "--live", "claude", "--dry-run"}} {
				if refused, code := gate(args); !refused || code == 0 {
					t.Errorf("%s gate must refuse %v", env, args)
				}
			}
			// Control: the read-only doctor modes stay available.
			for _, args := range [][]string{{"doctor"}, {"doctor", "--deps"}, {"doctor", "--json"}} {
				if refused, _ := gate(args); refused {
					t.Errorf("%s gate must not refuse the read-only %v", env, args)
				}
			}
			// The verb checks again for an in-process caller.
			code, out := execVerb(t, "doctor", "--live", "--yes")
			if code == 0 || !strings.Contains(out, "refused") {
				t.Fatalf("verb must refuse itself: exit %d %q", code, out)
			}
			if len(r.calls) != 0 {
				t.Fatalf("nothing may run: %v", r.calls)
			}
		})
	}
}

func TestDoctorLiveConfirmationMatrix(t *testing.T) {
	cases := []struct {
		name   string
		args   []string
		tty    bool
		answer string
		code   int
		runs   int
	}{
		{"no terminal and no --yes refuses", []string{"doctor", "--live", "claude"}, false, "", 2, 0},
		{"terminal, answer no", []string{"doctor", "--live", "claude"}, true, "n\n", 1, 0},
		{"terminal, empty answer", []string{"doctor", "--live", "claude"}, true, "\n", 1, 0},
		{"terminal, answer yes", []string{"doctor", "--live", "claude"}, true, "y\n", 0, 1},
		{"--yes needs no terminal", []string{"doctor", "--live", "claude", "--yes"}, false, "", 0, 1},
		{"--dry-run needs no --yes and runs the runner as a dry run", []string{"doctor", "--live", "claude", "--dry-run"}, false, "", 0, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &stubLiveRunner{}
			liveFakeEnv(t, r, tc.tty, tc.answer)
			code, out := execVerb(t, tc.args...)
			if code != tc.code || len(r.calls) != tc.runs {
				t.Fatalf("exit %d (want %d), runs %d (want %d)\n%s", code, tc.code, len(r.calls), tc.runs, out)
			}
			if tc.code == 2 && !strings.Contains(out, "refusing to spend quota without --yes") {
				t.Fatalf("%s", out)
			}
			if strings.Contains(tc.name, "dry-run") && !r.calls[0].DryRun {
				t.Fatalf("a dry run must tell the runner not to start anything")
			}
		})
	}
}

// The tripwire inside a Go test binary: a non-fake executable is refused before
// the sign-in probe or any turn can execute it.
func TestDoctorLiveTripwireInGoTestBinary(t *testing.T) {
	r := &stubLiveRunner{}
	liveFakeEnv(t, r, false, "")
	shim := t.TempDir()
	marker := filepath.Join(shim, "RAN")
	if err := os.WriteFile(filepath.Join(shim, "claude"), []byte("#!/bin/sh\necho ran > "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", "")
	t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))
	code, out := execVerb(t, "doctor", "--live", "claude", "--yes")
	if code != 2 || !strings.Contains(out, "refuses to run claude") {
		t.Fatalf("exit %d: %s", code, out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the non-fake claude executed")
	}
	if len(r.calls) != 0 {
		t.Fatalf("no turn may run: %v", r.calls)
	}
	// Control: with the fake pinned the same invocation proceeds.
	liveFakeEnv(t, r, false, "")
	if code, out := execVerb(t, "doctor", "--live", "claude", "--yes"); code != 0 {
		t.Fatalf("control with the fake override: exit %d: %s", code, out)
	}
}

func TestDoctorLiveJSONShapeAndExit(t *testing.T) {
	r := &stubLiveRunner{}
	liveFakeEnv(t, r, false, "")
	code, out := execVerbStdout(t, "doctor", "--live", "claude", "--yes", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &top); err != nil {
		t.Fatalf("stdout must be one JSON object: %v\n%s", err, out)
	}
	for _, k := range []string{"live", "summary", "dry_run", "spend_notice"} {
		if _, ok := top[k]; !ok {
			t.Errorf("missing %q", k)
		}
	}
	var rep doctorlive.Report
	_ = json.Unmarshal([]byte(out), &rep)
	if len(rep.Live) != 1 || rep.Live[0].Provider != "claude" || rep.Live[0].Account != "default" || rep.Live[0].Result != doctorlive.ResultPass {
		t.Fatalf("rows: %+v", rep.Live)
	}
	if rep.Live[0].ModelMatch.Status != doctorlive.Pass || rep.Live[0].Home.Status != doctorlive.Pass {
		t.Fatalf("%+v", rep.Live[0])
	}
	// A failing check makes the exit 1.
	liveFakeEnv(t, &stubLiveRunner{obs: func(doctorlive.Turn) doctorlive.Observation {
		return doctorlive.Observation{Started: true, Env: []string{"PATH=/bin"}, Reply: "READY haiku"}
	}}, false, "")
	if code, _ := execVerbStdout(t, "doctor", "--live", "claude", "--yes", "--json"); code != 1 {
		t.Fatalf("a failed row must exit 1, got %d", code)
	}
}
