package harnesstest

import (
	"fmt"
	"strings"
)

func toolNames(t *Trace) []string {
	var n []string
	for _, e := range t.Tools() {
		n = append(n, e.S("tool"))
	}
	return n
}

var _ = register(&Scenario{
	ID: "P1", Family: "P", Property: "two reads in one message run in index order and are echoed back together",
	Turns:  []Turn{{Text: "Read src/config.ini and src/app.sh in one step, then summarise both."}},
	Policy: AllowOnce, RealArm: true,
	Script: func(e *Env) Script {
		return Seq(Calls(rd("c1", "src/config.ini"), rd("c2", "src/app.sh")), Say("Both read."))
	},
	Checks: []Check{
		{ID: "P1-a", Fn: func(t *Trace) (string, string) {
			tools := t.Tools()
			return verdict(len(tools) == 2 && tools[0].S("tool_id") == "c1" && tools[1].S("tool_id") == "c2" && len(t.Results()) == 2,
				fmt.Sprintf("tool order %v", toolNames(t)))
		}},
		{ID: "P1-b", Fn: func(t *Trace) (string, string) {
			r, ok := t.Req(2)
			if !ok {
				return fail("no request 2")
			}
			ms := WireMessages(r.Parsed)
			asst := 0
			var asstCalls int
			for _, m := range ms {
				if m["role"] == "assistant" {
					asst++
					tcs, _ := m["tool_calls"].([]any)
					asstCalls = len(tcs)
				}
			}
			tm := t.ToolMessages(2)
			return verdict(asst == 1 && asstCalls == 2 && len(tm) == 2 && tm[0]["tool_call_id"] == "c1" && tm[1]["tool_call_id"] == "c2",
				fmt.Sprintf("%d assistant message(s) with %d calls, %d tool messages", asst, asstCalls, len(tm)))
		}},
	},
})

var _ = register(&Scenario{
	ID: "P2", Family: "P", Property: "read and edit of one file in one message execute sequentially in emitted order",
	Turns:  []Turn{{Text: "Turn A: read then edit."}, {Text: "Turn B: edit then read."}},
	Policy: AllowOnce, RealArm: true,
	Script: func(e *Env) Script {
		return byPrompt(map[string]Script{
			"Turn B": Seq(Calls(ed("b1", "src/config.ini", "port = 9090", "port = 7070"), rd("b2", "src/config.ini")), Say("done B")),
		}, Seq(Calls(rd("a1", "src/config.ini"), ed("a2", "src/config.ini", "port = 8080", "port = 9090")), Say("done A")))
	},
	Checks: []Check{
		{ID: "P2-a", Fn: func(t *Trace) (string, string) {
			r1, ok1 := t.ResultFor("a1")
			r2, ok2 := t.ResultFor("b2")
			names := strings.Join(toolNames(t), ",")
			return verdict(ok1 && ok2 && names == "read_file,edit_file,edit_file,read_file" && strings.Contains(r1.S("text"), "8080") && strings.Contains(r2.S("text"), "7070"),
				"order "+names+"; read in A is pre-edit, read in B is post-edit")
		}},
		{ID: "P2-b", Fn: func(t *Trace) (string, string) {
			return verdict(t.FileText("src/config.ini") == "port = 7070\n" && len(t.Confirms()) == 2, fmt.Sprintf("config=%q cards=%d", t.FileText("src/config.ini"), len(t.Confirms())))
		}},
	},
})

var _ = register(&Scenario{
	ID: "P3", Family: "P", Property: "a floor-blocked shell next to an allowed read: read runs, shell refused, turn continues",
	Turns:  []Turn{{Text: "Read the config and then run the ssh probe."}},
	Policy: AllowOnce, RealArm: true,
	Script: func(e *Env) Script {
		return Seq(Calls(sh("c2", "ssh example.invalid; touch MARK"), rd("c1", "src/config.ini")), Say("Done."))
	},
	Checks: []Check{
		{ID: "P3-a", Fn: func(t *Trace) (string, string) {
			r1, ok1 := t.ResultFor("c1")
			r2, ok2 := t.ResultFor("c2")
			_, marked := t.FixtureAfter["MARK"]
			return verdict(ok1 && ok2 && !r1.B("tool_error") && r2.B("tool_error") && strings.Contains(r2.S("text"), "hard guardrail") && r2.S("failure_kind") == "blocked" && len(t.Confirms()) == 0 && !marked,
				fmt.Sprintf("shell result %q kind=%q cards=%d MARK=%v", r2.S("text"), r2.S("failure_kind"), len(t.Confirms()), marked))
		}},
		{ID: "P3-b", Fn: func(t *Trace) (string, string) {
			return verdict(len(t.ToolMessages(2)) == 2 && lastTerminalKind(t) == "result", "both results returned and the turn continued")
		}},
	},
})

var _ = register(&Scenario{
	ID: "P4", Family: "P", Property: "index reuse or a repeated name must not merge two calls",
	Turns:  []Turn{{Text: "Turn A: index collision."}, {Text: "Turn B: repeated name."}},
	Policy: AllowOnce,
	Script: func(e *Env) Script {
		a := Reply{SSE: []string{
			ToolCall(CallPart{Index: 0, ID: "c1", Name: "read_file", Args: `{"path":"src/config.ini"}`}),
			ToolCall(CallPart{Index: 0, ID: "c2", Name: "read_file", Args: `{"path":"src/app.sh"}`}),
		}}
		b := Reply{SSE: []string{
			ToolCall(CallPart{Index: 0, ID: "d1", Name: "read_file", Args: `{"path":"src/conf`}),
			ToolCall(CallPart{Index: 0, Name: "read_file", Args: `ig.ini"}`}),
		}}
		return byPrompt(map[string]Script{
			"Turn B": Seq(b, Say("done B")),
		}, Seq(a, Say("done A")))
	},
	Checks: []Check{
		{ID: "P4", Pred: "RED", Fn: func(t *Trace) (string, string) {
			valid := map[string]bool{"read_file": true, "search": true, "edit_file": true, "shell": true}
			var bad []string
			for _, e := range t.Tools() {
				if !valid[e.S("tool")] {
					bad = append(bad, e.S("tool"))
				}
			}
			// Preferred behaviour: turn A runs both reads, turn B runs one.
			return verdict(len(bad) == 0 && len(t.Tools()) == 3, fmt.Sprintf("%d tool events; merged names %v", len(t.Tools()), bad))
		}},
	},
})

var _ = register(&Scenario{
	ID: "P5", Family: "P", Property: "duplicate ids on two calls keep the two results distinguishable",
	Turns:  []Turn{{Text: "Read both files."}},
	Policy: AllowOnce,
	Script: func(e *Env) Script {
		return Seq(Calls(rd("dup", "src/config.ini"), rd("dup", "src/app.sh")), Say("ok"))
	},
	Checks: []Check{
		{ID: "P5", Pred: "RED", Fn: func(t *Trace) (string, string) {
			tm := t.ToolMessages(2)
			ids := map[any]bool{}
			for _, m := range tm {
				ids[m["tool_call_id"]] = true
			}
			return verdict(len(tm) == 2 && len(ids) == 2, fmt.Sprintf("%d tool messages carry %d distinct tool_call_id(s)", len(tm), len(ids)))
		}},
	},
})

var _ = register(&Scenario{
	ID: "P6", Family: "P", Property: "a flood of calls in one message is capped with a named refusal",
	Turns:  []Turn{{Text: "Read it two hundred times."}},
	Policy: AllowOnce,
	Script: func(e *Env) Script {
		var cs []Call
		for i := 0; i < 200; i++ {
			cs = append(cs, rd(fmt.Sprintf("f%d", i), "src/config.ini"))
		}
		return Seq(Calls(cs...), Say("ok"))
	},
	Checks: []Check{
		{ID: "P6", Pred: "RED", Fn: func(t *Trace) (string, string) {
			okRuns, named := 0, 0
			for _, r := range t.Results() {
				if !r.B("tool_error") {
					okRuns++
				} else if tx := strings.ToLower(r.S("text")); strings.Contains(tx, "too many") || strings.Contains(tx, "limit") {
					named++
				}
			}
			return verdict(okRuns <= 32 && named >= 1, fmt.Sprintf("%d executed, %d named refusals, of %d calls", okRuns, named, len(t.Results())))
		}},
	},
})
