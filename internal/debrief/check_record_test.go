package debrief

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
)

func gateOf(t *testing.T, mut func(*agents.Receipt), run func(*agents.AgentRun)) Gate {
	t.Helper()
	rc := baseReceipt()
	mut(rc)
	r := baseRun()
	if run != nil {
		run(r)
	}
	return Build(Inputs{Now: now, Run: r, Receipt: rc}).Gate
}

func rec(kind, label, outcome string) func(*agents.Receipt) {
	return func(r *agents.Receipt) { r.CheckKind, r.CheckLabel, r.CheckOutcome = kind, label, outcome }
}

// The receipt now settles "none" versus "unknown", and names the check.
func TestRecordedCheckSettlesNoneVersusUnknown(t *testing.T) {
	cases := []struct {
		name          string
		mut           func(*agents.Receipt)
		state, source string
	}{
		{"absent stays unknown", func(r *agents.Receipt) { r.Reason = "budget" }, "unknown", "unknown"},
		{"recorded none", func(r *agents.Receipt) { r.Reason = "budget"; rec("none", "", "")(r) }, "none", "none"},
		{"recorded none, sentinel", func(r *agents.Receipt) { r.Reason = "sentinel"; rec("none", "", "")(r) }, "none", "none"},
		{"command verified", func(r *agents.Receipt) { r.Reason = "verified"; rec("command", "command: go test ./...", "passed")(r) }, "passed", "verify_command"},
		{"url verified", func(r *agents.Receipt) { r.Reason = "verified"; rec("url", "url: http://127.0.0.1:3000/", "passed")(r) }, "passed", "verify_url"},
		{"command and url verified", func(r *agents.Receipt) { r.Reason = "verified"; rec("command,url", "x", "passed")(r) }, "passed", "verify_command"},
		{"done after passed check", func(r *agents.Receipt) { r.Reason = "done"; rec("command", "command: make test", "passed")(r) }, "passed", "verify_command"},
		{"failed outcome without counter", func(r *agents.Receipt) { r.Reason = "error"; rec("command", "command: make test", "failed")(r) }, "failed", "verify_command"},
		{"configured, not run", func(r *agents.Receipt) { r.Reason = "budget"; rec("command", "command: make test", "not_run")(r) }, "unknown", "unknown"},
		{"until, not run", func(r *agents.Receipt) { r.Reason = "max-turns"; rec("until", "until: test -f x", "not_run")(r) }, "unknown", "unknown"},
		{"unrecognised kind is unrecorded", func(r *agents.Receipt) { r.Reason = "budget"; rec("telepathy", "", "passed")(r) }, "unknown", "unknown"},
	}
	for _, c := range cases {
		g := gateOf(t, c.mut, nil)
		if g.State != c.state || g.Source != c.source {
			t.Errorf("%s: got %s/%s want %s/%s (%s)", c.name, g.State, g.Source, c.state, c.source, g.Evidence)
		}
	}
}

func TestRecordedCheckNamesCommandVersusURL(t *testing.T) {
	u := gateOf(t, func(r *agents.Receipt) { r.Reason = "verified"; rec("url", "url: http://127.0.0.1:3000/", "passed")(r) }, nil)
	if !strings.Contains(u.Name, "--verify-url") || !strings.Contains(u.Evidence, "http://127.0.0.1:3000/") || strings.Contains(u.Evidence, "does not say which") {
		t.Fatalf("url not named: %+v", u)
	}
	c := gateOf(t, func(r *agents.Receipt) { r.Reason = "verified"; rec("command", "command: go test ./...", "passed")(r) }, nil)
	if !strings.Contains(c.Name, "verify command") || !strings.Contains(c.Evidence, "go test ./...") {
		t.Fatalf("command not named: %+v", c)
	}
	old := gateOf(t, func(r *agents.Receipt) { r.Reason = "verified" }, nil)
	if !strings.Contains(old.Evidence, "does not say which") {
		t.Fatalf("old receipt must keep saying it does not know: %+v", old)
	}
}

// The false-pass protections still win over a recorded pass.
func TestRecordedCheckKeepsFalsePassProtections(t *testing.T) {
	pass := rec("command", "command: go test ./...", "passed")
	cases := []struct {
		name  string
		mut   func(*agents.Receipt)
		state string
	}{
		{"vacuous", func(r *agents.Receipt) { r.Reason = "verified"; r.VacuousVerify = true; pass(r) }, "vacuous"},
		{"tests restored", func(r *agents.Receipt) { r.Reason = "verified"; r.TestsRestored = 2; pass(r) }, "failed"},
		{"graded fail", func(r *agents.Receipt) {
			r.Reason = "verified"
			r.Graded = "fail"
			r.GradeDetail = "build broke"
			pass(r)
		}, "failed"},
		{"done passed then graded fail", func(r *agents.Receipt) { r.Reason = "done"; r.Graded = "fail"; r.GradeDetail = "x"; pass(r) }, "failed"},
	}
	for _, c := range cases {
		if g := gateOf(t, c.mut, nil); g.State != c.state {
			t.Errorf("%s: got %s want %s (%s)", c.name, g.State, c.state, g.Evidence)
		}
	}
	// A grade is repository health, never a pass, even beside a recorded none.
	g := gateOf(t, func(r *agents.Receipt) { r.Reason = "error"; r.Graded = "pass"; rec("none", "", "")(r) }, nil)
	if g.State == "passed" {
		t.Fatalf("grade read as passed: %+v", g)
	}
}

// A receipt that says none cannot override a run record that says a check was configured.
func TestRecordedNoneDoesNotOverrideConfiguredRun(t *testing.T) {
	g := gateOf(t, func(r *agents.Receipt) { r.Reason = "budget"; rec("none", "", "")(r) },
		func(a *agents.AgentRun) { a.VerifyCmd = "make test" })
	if g.State != "unknown" {
		t.Fatalf("contradiction must stay unknown: %+v", g)
	}
}

// Sentinel stop: a receipt saying none must not beat a run record that shows a
// verify command or a gate contract.
func TestRecordedNoneSentinelDoesNotOverrideConfiguredRun(t *testing.T) {
	sent := func(r *agents.Receipt) { r.Reason = "sentinel"; rec("none", "", "")(r) }
	for name, run := range map[string]func(*agents.AgentRun){
		"verify cmd": func(a *agents.AgentRun) { a.VerifyCmd = "make test" },
		"gate":       func(a *agents.AgentRun) { a.GateContractID = "g1" },
	} {
		if g := gateOf(t, sent, run); g.State != "unknown" {
			t.Errorf("%s: got %+v", name, g)
		}
	}
	if g := gateOf(t, sent, nil); g.State != "none" {
		t.Errorf("unconfigured run: %+v", g)
	}
}
