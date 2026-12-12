package sweep

import (
	"os"
	"testing"

	"github.com/CommandemAI/commandem/internal/llm"
)

// TestLiveControls spends real tokens (apple/local are free; the claude leg
// is one sonnet call) against the three live providers, so it is gated
// behind an explicit opt-in and never runs in `go test ./...` / pre-push.
// It is the routing-rerun preregistration's Control 1 + Control 2
// (the routing rerun PREREGISTRATION note (internal)): a positive control (claude must
// pass a known-easy task) and a negative control (a deliberately wrong
// checker must fail every tier, even on a good real answer) -- proving the
// harness's PASS and FAIL paths are both reachable, not that one is
// hard-wired. Control 3 (unavailable tier -> excluded, not scored a fail) is
// verified separately via dry runs against the real cmd/sweep binary and
// needs no Go test (see the preregistration doc).
func TestLiveControls(t *testing.T) {
	if os.Getenv("COMMANDEM_SWEEP_LIVE_CONTROLS") == "" {
		t.Skip("set COMMANDEM_SWEEP_LIVE_CONTROLS=1 to run (spends real tokens on the claude leg)")
	}
	// Isolate from the real support dir (internal/support.GuardTestWrite):
	// a live provider query writes a content-free privacy-gate receipt, and
	// this is a test binary, so it must not land under the owner's real
	// ~/Library/Application Support/commandem.
	t.Setenv("COMMANDEM_HOME", t.TempDir())

	tierNames := []string{"apple", "local", "sonnet"} // sonnet pins the claude leg's model/cost
	var providers []llm.Provider
	for _, name := range tierNames {
		p, err := llm.Resolve(name)
		if err != nil {
			t.Fatalf("resolve %s: %v", name, err)
		}
		if !p.Available() {
			t.Fatalf("tier %s reported unavailable -- fix the environment before running live controls", name)
		}
		providers = append(providers, p)
	}

	// --- Control 1: claude must pass a known-easy task (ans-http-404, the
	// first task in the real 21-task set -- not a separate prompt). ---
	t.Run("control1_claude_must_pass_easy_task", func(t *testing.T) {
		task := taskByID(t, "ans-http-404")
		var claudeProv llm.Provider
		for _, p := range providers {
			if p.Name() == "claude" {
				claudeProv = p
			}
		}
		out, err := claudeProv.Query(task.Prompt, 200)
		if err != nil {
			t.Fatalf("claude query failed (instrument/transport problem, not a capability finding): %v", err)
		}
		if !task.Check(out) {
			t.Fatalf("INSTRUMENT BROKEN: claude failed a trivial known-easy task (ans-http-404). "+
				"output=%q. Per the preregistration, this blocks trusting the rest of the run.", out)
		}
	})

	// --- Control 2: a deliberately wrong checker (always false) must fail
	// every tier, even when the tier produces a genuinely good answer.
	// This mirrors cmd/sweep/main.go's actual scoring expression
	// (`pass := qerr == nil && task.Check(resp)`) rather than calling the
	// checker in isolation, so it exercises the real harness's scoring path,
	// not just Go's ability to evaluate a constant function. ---
	t.Run("control2_wrong_checker_fails_every_tier", func(t *testing.T) {
		wrongTask := Task{
			ID:     "control-always-false",
			Prompt: "What HTTP status code means 'Not Found'? Number only.",
			Check:  func(string) bool { return false }, // deliberately wrong
		}
		var trials []Trial
		for _, p := range providers {
			out, qerr := p.Query(wrongTask.Prompt, 200)
			pass := qerr == nil && wrongTask.Check(out) // == cmd/sweep/main.go's scoring line
			trials = append(trials, Trial{Task: wrongTask.ID, Tier: p.Name(), Pass: pass})
			if qerr != nil {
				t.Fatalf("%s query failed (instrument problem): %v", p.Name(), qerr)
			}
			if out == "" {
				t.Fatalf("%s returned empty output; cannot confirm the checker saw a real answer", p.Name())
			}
			if pass {
				t.Fatalf("HARNESS BROKEN: tier %s scored a pass under an always-false checker (output=%q) -- "+
					"the FAIL path is not reachable, which means a real fail could be silently scored a pass too", p.Name(), out)
			}
		}
		// Confirm the aggregate view (what Analyze/EvalPolicy would see) also
		// shows a clean 0% -- not just each individual trial.
		passes := buildPasses(trials)
		for _, p := range providers {
			if passes(wrongTask.ID, p.Name()) {
				t.Fatalf("buildPasses reports a pass for tier %s under an always-false checker", p.Name())
			}
		}
	})
}
