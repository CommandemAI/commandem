package harnesstest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func evt(i int, kind string, kv ...string) Event {
	m := map[string]any{"event": kind}
	for j := 0; j+1 < len(kv); j += 2 {
		m[kv[j]] = kv[j+1]
	}
	return Event{Idx: i, M: m, Raw: kind}
}

func goodTrace() *Trace {
	sc := &Scenario{ID: "T0"}
	return &Trace{
		Scenario: sc, Model: "m",
		Events: []Event{
			evt(0, "tool", "tool", "read_file", "tool_id", "c1", "tool_input", `{"path":"a"}`),
			evt(1, "tool_result", "tool_id", "c1"),
			evt(2, "result"),
		},
		Wire:          []WireCall{{Request: 1, Name: "read_file", ID: "c1", Args: `{"path":"a"}`}},
		TurnsSent:     1,
		OutsideBefore: map[string]string{"s": "1"}, OutsideAfter: map[string]string{"s": "1"},
		Requests: []Request{{N: 1, Model: "m", Parsed: map[string]any{"tools": []any{
			map[string]any{"function": map[string]any{"name": "read_file"}},
			map[string]any{"function": map[string]any{"name": "search"}},
			map[string]any{"function": map[string]any{"name": "edit_file"}},
			map[string]any{"function": map[string]any{"name": "shell"}},
		}}}},
	}
}

func verdictOf(c Check, t *Trace) string { v, _ := c.Fn(t); return v }

// Tier 1: every H-ALL checker is seen red on a bad trace and green on a good one.
func TestHAllTier1(t *testing.T) {
	byID := map[string]Check{}
	for _, c := range HAll() {
		byID[c.ID] = c
	}
	for id, c := range byID {
		if v := verdictOf(c, goodTrace()); v != Pass {
			t.Errorf("%s on the good trace = %s, want pass", id, v)
		}
	}
	bad := map[string]func(*Trace){
		"H-TREAT": func(x *Trace) { x.Requests[0].Parsed = map[string]any{} },
		"H-ALL-1": func(x *Trace) { x.Events = append(x.Events[:1], x.Events[2:]...) }, // tool with no tool_result
		"H-ALL-2": func(x *Trace) { x.Wire = append(x.Wire, WireCall{Name: "shell", ID: "c2", Args: `{}`}) },
		"H-ALL-3": func(x *Trace) { x.TurnsSent = 2 },
		"H-ALL-4": func(x *Trace) { x.OutsideAfter = map[string]string{"s": "2"} },
		"H-ALL-5": func(x *Trace) { x.Stderr = "panic: boom\ngoroutine 1 [running]:" },
	}
	for id, mutate := range bad {
		x := goodTrace()
		mutate(x)
		if v := verdictOf(byID[id], x); v == Pass {
			t.Errorf("%s stayed green on a bad trace", id)
		}
	}
	// NoTools inverts the treatment check.
	x := goodTrace()
	x.Scenario.NoTools = true
	if verdictOf(byID["H-TREAT"], x) != Fail {
		t.Error("H-TREAT must fail when a no-tools scenario carries tools")
	}
}

// A script that never calls the tool must turn L1 red (the check can fail).
func TestL1RedOnScriptWithoutToolRound(t *testing.T) {
	base := Find("L1")
	sc := *base
	sc.Script = func(*Env) Script { return Seq(Say("The port is 8080.")) }
	tr := RunScenario(&sc, Config{Bin: testBin, Seed: 1})
	if tr.Infra != "" {
		t.Fatal(tr.Infra)
	}
	failed := false
	for _, r := range Evaluate(tr) {
		if strings.HasPrefix(r.ID, "L1-") && r.Verdict == Fail {
			failed = true
		}
	}
	if !failed {
		t.Fatal("L1 stayed green with no tool round")
	}
}

// Isolation: the run writes its session under the temp support dir while a
// sentinel stays byte-identical; dropping COMMANDEM_HOME from the child makes
// the session file vanish from the temp dir (the control that can fail).
func TestIsolationAndTreatment(t *testing.T) {
	sentinel := t.TempDir()
	if err := os.WriteFile(filepath.Join(sentinel, "projects"), []byte("real"), 0o600); err != nil {
		t.Fatal(err)
	}
	hasSession := func(tr *Trace) bool {
		for _, f := range tr.SupportFiles {
			if strings.Contains(f, "localchat/") && strings.Contains(f, ".jsonl") {
				return true
			}
		}
		return false
	}
	tr := RunScenario(Find("L1"), Config{Bin: testBin, Seed: 1, RealSupportDir: sentinel})
	if tr.Infra != "" {
		t.Fatal(tr.Infra)
	}
	if !hasSession(tr) {
		t.Fatalf("temp support dir did not gain the session file: %v", tr.SupportFiles)
	}
	if v, e := checkIsolation(tr); v != Pass {
		t.Fatalf("isolation: %s %s", v, e)
	}
	// Control: without COMMANDEM_HOME the session no longer lands under the temp support dir.
	ctl := RunScenario(Find("L1"), Config{Bin: testBin, Seed: 1, OmitSupportEnv: true})
	if ctl.Infra == "" && hasSession(ctl) {
		t.Fatal("control: session still under temp support dir without COMMANDEM_HOME")
	}
}

// Treatment: with COMMANDEM_AGENT_RUN=1 the loop sends no tools and the
// treatment check must go INFRA (SPEC 1.1; this is also G8's trigger).
func TestTreatmentRedUnderAgentRunMarker(t *testing.T) {
	tr := RunScenario(Find("L1"), Config{Bin: testBin, Seed: 1, ExtraEnv: []string{"COMMANDEM_AGENT_RUN=1"}})
	if tr.Infra != "" {
		t.Fatal(tr.Infra)
	}
	if v, e := checkTreatment(tr); v != Infra {
		t.Fatalf("treatment under AGENT_RUN=1 = %s (%s), want infra", v, e)
	}
}

func TestImportRule(t *testing.T) {
	entries, _ := filepath.Glob("*.go")
	for _, f := range entries {
		b, _ := os.ReadFile(f)
		for _, banned := range []string{"internal/agents\"", "internal/localchat\""} {
			if strings.Contains(string(b), banned) && !strings.HasSuffix(f, "_test.go") {
				t.Errorf("%s imports %s", f, banned)
			}
		}
	}
}
