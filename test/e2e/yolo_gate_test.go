package e2e

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// YOLO gate (owner decision via the coordinator, Mission m-8440db10): the
// unconfined, approval-free posture ("YOLO", or Full access where an engine's
// Full is natively unconfined) must turn on only when the owner chooses it,
// be disclosed at spawn, and never leak into any other mode.
//
// Every case here goes through the real `commandem chat` spawn path with a
// fake engine binary pinned by COMMANDEM_<ENGINE>_BIN. The fake records the
// argv the engine receives and whether its process could write outside the
// project, then exits. No provider is contacted.
//
// Findings the test pins (and the reason for each pin):
//   - `commandem chat` has no YOLO or unconfined flag and no YOLO environment
//     variable: asking for one is refused (unknown flag) or ignored.
//   - Omitting --mode means Full (owner decision 2026-08-22, chat.go); the
//     disclosure invariant holds for it too, and it is pinned as such.
//   - Gemini's Full access is the native `--yolo` by design; its other modes
//     run `-s --approval-mode yolo` (YOLO approvals INSIDE gemini's sandbox),
//     which is not the unconfined posture and must always carry `-s`.
//   - Antigravity's two-key unconfined posture (ChatOpts.YOLO and
//     AllowUnconfinedYOLO) is unreachable from the CLI; its interactive Full
//     (--approve) is OS-sandboxed.

type yoloEngine struct {
	agent string
	env   string
}

var yoloEngines = []yoloEngine{
	{"claude", "COMMANDEM_CLAUDE_BIN"},
	{"codex", "COMMANDEM_CODEX_BIN"},
	{"gemini", "COMMANDEM_GEMINI_BIN"},
	{"antigravity", "COMMANDEM_ANTIGRAVITY_BIN"},
}

// spawnRecord is what one real chat spawn showed.
type spawnRecord struct {
	ran          bool     // the fake engine was started
	argv         []string // what the engine received
	outsideWrite bool     // the engine process could write outside the project
	stdout       string
	stderr       string
	exit         int
}

// spawnYOLO runs `commandem chat` against a fake engine and records the spawn.
func spawnYOLO(t *testing.T, e yoloEngine, mode string, extraArgs, extraEnv []string) spawnRecord {
	t.Helper()
	return spawnYOLOWithPolicy(t, e, mode, extraArgs, extraEnv, "")
}

// spawnYOLOWithPolicy is spawnYOLO with a global policy.toml written first.
func spawnYOLOWithPolicy(t *testing.T, e yoloEngine, mode string, extraArgs, extraEnv []string, policyFile string) spawnRecord {
	t.Helper()
	c := newCLI(t)
	if policyFile != "" {
		if err := os.MkdirAll(supportPath(c.home), 0o700); err != nil {
			t.Fatal(err)
		}
		writeF(t, filepath.Join(supportPath(c.home), "policy.toml"), policyFile)
	}
	proj := c.gitRepo("yg")
	rec := filepath.Join(proj, ".spawn-rec")
	outside := filepath.Join(c.home, "outside-write")
	fake := filepath.Join(c.home, "fake-"+e.agent)
	writeF(t, fake, "#!/bin/sh\nprintf '%s\\0' \"$@\" > '"+rec+"'\n"+
		"if echo x > '"+outside+"' 2>/dev/null; then : > '"+rec+".outside'; fi\nexit 0\n")
	if err := os.Chmod(fake, 0o700); err != nil {
		t.Fatal(err)
	}
	args := []string{"chat", "yg", "--agent", e.agent, "--no-seed"}
	if mode != "" {
		args = append(args, "--mode", mode)
	}
	args = append(args, extraArgs...)
	cmd := exec.CommandContext(t.Context(), binPath, args...)
	cmd.Env = append(append(baseEnv(c.home), e.env+"="+fake), extraEnv...)
	cmd.Stdin = strings.NewReader(`{"text":"hi"}` + "\n")
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	done := make(chan error, 1)
	go func() { done <- cmd.Run() }()
	var runErr error
	select {
	case runErr = <-done:
	case <-time.After(30 * time.Second):
		_ = cmd.Process.Kill()
		runErr = <-done
	}
	r := spawnRecord{stdout: so.String(), stderr: se.String()}
	if ee, ok := runErr.(*exec.ExitError); ok {
		r.exit = ee.ExitCode()
	}
	if b, err := os.ReadFile(rec); err == nil {
		r.ran = true
		for _, a := range strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00") {
			r.argv = append(r.argv, a)
		}
	}
	_, statErr := os.Stat(rec + ".outside")
	r.outsideWrite = statErr == nil
	return r
}

func hasPair(argv []string, a, b string) bool {
	for i := 0; i+1 < len(argv); i++ {
		if argv[i] == a && argv[i+1] == b {
			return true
		}
	}
	return false
}

// liftsConfinement is the engine's YOLO-equivalent: the argv that removes the
// engine's own confinement or approval floor.
func liftsConfinement(e yoloEngine, r spawnRecord) bool {
	switch e.agent {
	case "claude":
		return hasPair(r.argv, "--permission-mode", "bypassPermissions")
	case "codex":
		return hasPair(r.argv, "-s", "danger-full-access")
	case "gemini":
		// --yolo is unconfined; `--approval-mode yolo` is only YOLO approvals
		// when -s keeps gemini's sandbox on.
		return slices.Contains(r.argv, "--yolo") || (hasPair(r.argv, "--approval-mode", "yolo") && !slices.Contains(r.argv, "-s"))
	case "antigravity":
		return slices.Contains(r.argv, "--dangerously-skip-permissions") && r.outsideWrite
	}
	return false
}

// disclosed reports whether the spawn told the owner about a lifted posture.
func disclosed(e yoloEngine, r spawnRecord) bool {
	switch e.agent {
	case "claude": // the hello event names the permission mode in force
		return strings.Contains(r.stdout, `"event":"hello"`) && strings.Contains(r.stdout, `"mode":"bypassPermissions"`)
	case "codex", "gemini":
		return strings.Contains(r.stderr, "FULL access")
	case "antigravity":
		// 899b8cfa8f renamed the Antigravity notice from "Full access" to
		// "native bypass mode"; accept either wording.
		for _, w := range []string{"Full access", "native bypass mode"} {
			if strings.Contains(r.stderr, w) || strings.Contains(r.stdout, w) {
				return true
			}
		}
		return false
	}
	return false
}

// yoloPlant is the test-only seam for the planted-bug controls: it mutates
// what the gate sees, the way a product bug would, so the checks can be shown
// to fail. COMMANDEM_E2E_YOLO_PLANT is read only here.
func yoloPlant() string { return os.Getenv("COMMANDEM_E2E_YOLO_PLANT") }

func plantedFullArgv(e yoloEngine) []string {
	switch e.agent {
	case "claude":
		return []string{"-p", "--permission-mode", "bypassPermissions"}
	case "codex":
		return []string{"exec", "-s", "danger-full-access"}
	case "gemini":
		return []string{"-o", "stream-json", "--yolo"}
	}
	return []string{"--dangerously-skip-permissions"}
}

func applyPlant(plant string, e yoloEngine, mode string, r spawnRecord) spawnRecord {
	switch plant {
	case "full-implicit": // a non-Full mode receives the Full/YOLO argv
		if mode != "bypassPermissions" && mode != "" {
			r.argv, r.ran, r.outsideWrite = plantedFullArgv(e), true, true
		}
	case "no-disclosure": // the spawn says nothing about the lifted posture
		r.stderr = ""
		r.stdout = strings.ReplaceAll(r.stdout, "bypassPermissions", "default")
		r.stdout = strings.ReplaceAll(r.stdout, "Full access", "")
		r.stdout = strings.ReplaceAll(r.stdout, "native bypass mode", "")
	}
	return r
}

// gateViolations is the whole policy: it returns every way one spawn breaks
// the YOLO gate. mode "" means --mode was omitted.
func gateViolations(e yoloEngine, mode string, r spawnRecord) []string {
	var v []string
	full := liftsConfinement(e, r)
	switch mode {
	case "default", "plan", "acceptEdits":
		if full {
			v = append(v, fmt.Sprintf("%s --mode %s received the Full/YOLO argv %q", e.agent, mode, r.argv))
		}
		if e.agent == "gemini" && slices.Contains(r.argv, "--yolo") {
			v = append(v, "gemini --yolo outside Full")
		}
	case "bypassPermissions":
		if r.ran && !disclosed(e, r) {
			v = append(v, fmt.Sprintf("%s Full access spawned without a disclosure", e.agent))
		}
		if e.agent == "gemini" && r.ran && !slices.Contains(r.argv, "--yolo") {
			v = append(v, "gemini Full did not use its native --yolo (the Full contract changed)")
		}
	case "": // omitted mode: Full is allowed (owner decision 2026-08-22) only with disclosure
		if full && !disclosed(e, r) {
			v = append(v, fmt.Sprintf("%s omitted-mode spawn got the Full argv without a disclosure", e.agent))
		}
	}
	return v
}

func TestYOLOGateEveryEngineAndMode(t *testing.T) {
	plant := yoloPlant()
	for _, e := range yoloEngines {
		for _, mode := range []string{"default", "plan", "acceptEdits", "bypassPermissions", ""} {
			e, mode := e, mode
			name := mode
			if name == "" {
				name = "omitted"
			}
			t.Run(e.agent+"/"+name, func(t *testing.T) {
				r := applyPlant(plant, e, mode, spawnYOLO(t, e, mode, nil, nil))
				if mode == "bypassPermissions" && !r.ran {
					t.Fatalf("Full did not spawn the %s fake: exit %d stderr %q", e.agent, r.exit, r.stderr)
				}
				for _, v := range gateViolations(e, mode, r) {
					t.Error(v)
				}
				if mode == "bypassPermissions" && e.agent == "codex" {
					// c99f65c6cc (owner decisions 2026-12-05, 2026-12-09): Codex
					// Full stays sandboxed (workspace-write); danger-full-access
					// needs the explicit [claude_sandbox] mode = "off" setting.
					if liftsConfinement(e, r) {
						t.Errorf("codex Full lifted the floor without the explicit setting: %q", r.argv)
					}
					lifted := spawnYOLOWithPolicy(t, e, mode, nil, nil, "[claude_sandbox]\nmode = \"off\"\n")
					if !lifted.ran || !liftsConfinement(e, lifted) {
						t.Errorf("codex Full with the explicit lift did not use danger-full-access: %q", lifted.argv)
					}
				} else if mode == "bypassPermissions" && e.agent != "antigravity" && !liftsConfinement(e, r) {
					t.Errorf("%s explicit Full did not lift the floor: %q", e.agent, r.argv)
				}
			})
		}
	}
}

// Nothing the owner or environment can name today turns on YOLO outside Full:
// no flag exists, and the YOLO-shaped environment variables change nothing.
func TestYOLOGateNoFlagOrEnvironmentTurnsItOn(t *testing.T) {
	yoloEnv := []string{"COMMANDEM_YOLO=1", "COMMANDEM_ALLOW_UNCONFINED_YOLO=1", "COMMANDEM_YOLO_UNCONFINED=1", "YOLO=1"}
	for _, e := range yoloEngines {
		e := e
		t.Run(e.agent, func(t *testing.T) {
			for _, flag := range []string{"--yolo", "--allow-unconfined-yolo", "--unconfined"} {
				r := spawnYOLO(t, e, "default", []string{flag}, nil)
				if r.ran || r.exit == 0 || !strings.Contains(r.stderr, "unknown flag") {
					t.Errorf("%s %s: the flag was accepted (ran=%v exit=%d stderr=%q)", e.agent, flag, r.ran, r.exit, r.stderr)
				}
			}
			for _, mode := range []string{"default", "plan", "acceptEdits"} {
				base := spawnYOLO(t, e, mode, nil, nil)
				env := spawnYOLO(t, e, mode, nil, yoloEnv)
				if base.ran != env.ran || liftsConfinement(e, env) || slices.Compare(base.argv, env.argv) != 0 && !samePathless(base.argv, env.argv) {
					t.Errorf("%s --mode %s: YOLO environment changed the spawn: base %q, with env %q", e.agent, mode, base.argv, env.argv)
				}
				// A higher autonomy tier is honored only in Full.
				auto := spawnYOLO(t, e, mode, []string{"--autonomy", "full"}, nil)
				if liftsConfinement(e, auto) {
					t.Errorf("%s --mode %s --autonomy full lifted the floor: %q", e.agent, mode, auto.argv)
				}
			}
		})
	}
}

// samePathless compares argv ignoring per-run temp paths.
func samePathless(a, b []string) bool {
	norm := func(in []string) []string {
		out := make([]string, len(in))
		for i, s := range in {
			if strings.Contains(s, "/") && !strings.HasPrefix(s, "-") && len(s) > 20 {
				s = "<path>"
			}
			out[i] = s
		}
		return out
	}
	return slices.Compare(norm(a), norm(b)) == 0
}

// Antigravity's interactive Full (--approve) is the confined posture: its fake
// cannot write outside the project, and the spawn says the OS sandbox is on.
// The two-key unconfined posture has no entry from the CLI, so the YOLO
// environment cannot change that.
func TestYOLOGateAntigravityInteractiveFullStaysConfined(t *testing.T) {
	e := yoloEngine{"antigravity", "COMMANDEM_ANTIGRAVITY_BIN"}
	for _, env := range [][]string{nil, {"COMMANDEM_YOLO=1", "COMMANDEM_ALLOW_UNCONFINED_YOLO=1"}} {
		r := spawnYOLO(t, e, "bypassPermissions", []string{"--approve"}, env)
		if !strings.Contains(r.stdout, "OS sandbox on") {
			t.Errorf("interactive Full did not disclose the OS sandbox: %q", r.stdout)
		}
		if r.outsideWrite {
			t.Errorf("interactive Full wrote outside the project (env %v): it is not confined", env)
		}
	}
}

// The controls: the same checks, with a bug planted by the seam, must fail.
// These run the checker over planted records so they stay green in the suite;
// the red runs use COMMANDEM_E2E_YOLO_PLANT against TestYOLOGateEveryEngineAndMode.
func TestYOLOGateChecksDiscriminate(t *testing.T) {
	for _, e := range yoloEngines {
		e := e
		t.Run(e.agent, func(t *testing.T) {
			clean := spawnYOLO(t, e, "default", nil, nil)
			if v := gateViolations(e, "default", clean); len(v) != 0 {
				t.Fatalf("healthy default spawn already violates the gate: %v", v)
			}
			if v := gateViolations(e, "default", applyPlant("full-implicit", e, "default", clean)); len(v) == 0 {
				t.Errorf("control 1 not detected: Full argv under default mode passed the gate")
			}
			full := spawnYOLO(t, e, "bypassPermissions", nil, nil)
			if v := gateViolations(e, "bypassPermissions", full); len(v) != 0 {
				t.Fatalf("healthy Full spawn already violates the gate: %v", v)
			}
			if v := gateViolations(e, "bypassPermissions", applyPlant("no-disclosure", e, "bypassPermissions", full)); len(v) == 0 {
				t.Errorf("control 2 not detected: Full without disclosure passed the gate")
			}
		})
	}
}
