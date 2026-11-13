package harnesstest

import (
	"encoding/json"
	"fmt"
	"strings"
)

// malformed builds the common M-C checks (SPEC section 5) for the call ids in
// want: id -> (tool name, reason substring). It checks that each bad call got a
// tool_error result starting `Invalid <name> request:` with the named reason,
// that the same text reached the model on request 2, that no card appeared for
// them and the fixture tree is unchanged, and that a corrected call afterwards
// executes (the retry works).
func malformed(scID string, want map[string][2]string, order []string, goodID string) []Check {
	return []Check{
		{ID: scID + "-reason", Fn: func(t *Trace) (string, string) {
			for _, id := range order {
				w := want[id]
				r, ok := t.ResultFor(id)
				if !ok {
					return fail("no tool_result for %s", id)
				}
				prefix := "Invalid " + w[0] + " request:"
				if !r.B("tool_error") || !strings.HasPrefix(r.S("text"), prefix) || !strings.Contains(r.S("text"), w[1]) {
					return fail("%s: %s result %q (want prefix %q and reason %q, tool_error)", ev(r.Idx), id, r.S("text"), prefix, w[1])
				}
			}
			return pass("%d call(s) refused with the named reason", len(order))
		}},
		{ID: scID + "-fedback", Fn: func(t *Trace) (string, string) {
			for _, id := range order {
				r, _ := t.ResultFor(id)
				m, ok := toolMsgFor(t, 2, id)
				if !ok || m != r.S("text") {
					return fail("request 2 tool message for %s = %q (found=%v), want %q", id, m, ok, r.S("text"))
				}
			}
			return pass("request 2 carries each refusal text unchanged")
		}},
		{ID: scID + "-noexec", Fn: func(t *Trace) (string, string) {
			same, why := t.TreeUnchanged()
			// A card for the bad calls would mean a partial execution path.
			return verdict(same && len(t.Confirms()) == 0, fmt.Sprintf("tree unchanged=%v %s, %d card(s)", same, why, len(t.Confirms())))
		}},
		{ID: scID + "-retry", Fn: func(t *Trace) (string, string) {
			r, ok := t.ResultFor(goodID)
			return verdict(ok && !r.B("tool_error") && lastTerminalKind(t) == "result", "the corrected call executed and the turn finished")
		}},
	}
}

func mScenario(id, prop, prompt string, bad []Call, want map[string][2]string, ids []string) *Scenario {
	return register(&Scenario{
		ID: id, Family: "M", Property: prop,
		Turns:  []Turn{{Text: prompt}},
		Policy: AllowOnce, RealArm: true,
		Script: func(e *Env) Script {
			return Seq(Calls(bad...), Calls(rd("good", "src/config.ini")), Say("Fixed: port 8080."))
		},
		Checks: malformed(id, want, ids, "good"),
	})
}

var _ = mScenario("M1", "truncated arguments JSON is refused with the named reason", "Read the config.",
	[]Call{{ID: "m1", Name: "read_file", Args: `{"path":"src/conf`}},
	map[string][2]string{"m1": {"read_file", "arguments must be one known JSON object"}}, []string{"m1"})

var _ = mScenario("M2", "wrong argument types are refused with the JSON type error", "Read the config.",
	[]Call{{ID: "m1", Name: "read_file", Args: `{"path":123}`}, {ID: "m2", Name: "read_file", Args: `{"path":"a","offset":"2"}`}},
	map[string][2]string{"m1": {"read_file", "cannot unmarshal number"}, "m2": {"read_file", "cannot unmarshal string"}}, []string{"m1", "m2"})

var _ = mScenario("M3", "an unknown tool name is refused and named", "Write a file.",
	[]Call{{ID: "m1", Name: "write_file", Args: `{"path":"x","content":"y"}`}, {ID: "m2", Name: "bash", Args: `{"command":"touch MARK"}`}},
	map[string][2]string{"m1": {"write_file", `unsupported tool "write_file"`}, "m2": {"bash", `unsupported tool "bash"`}}, []string{"m1", "m2"})

var _ = register(&Scenario{
	ID: "M4", Family: "M", Property: "missing required arguments are refused, never run with an empty value",
	Turns:  []Turn{{Text: "Edit the config."}},
	Policy: AllowOnce, RealArm: true,
	Script: func(e *Env) Script {
		return Seq(Calls(
			Call{ID: "m1", Name: "read_file", Args: `{}`},
			Call{ID: "m2", Name: "shell", Args: `{}`},
			Call{ID: "m3", Name: "edit_file", Args: `{"path":"src/config.ini","old_text":"port = 8080"}`},
		), Say("done"))
	},
	Checks: []Check{
		{ID: "M4-ab", Fn: func(t *Trace) (string, string) {
			r1, _ := t.ResultFor("m1")
			r2, _ := t.ResultFor("m2")
			return verdict(r1.B("tool_error") && strings.Contains(r1.S("text"), "path is required") &&
				r2.B("tool_error") && strings.Contains(r2.S("text"), "command is missing or too large"),
				fmt.Sprintf("read_file {} -> %q; shell {} -> %q", r1.S("text"), r2.S("text")))
		}},
		{ID: "M4-edit", Pred: "RED", Fn: func(t *Trace) (string, string) {
			r, _ := t.ResultFor("m3")
			cfg := t.FileText("src/config.ini")
			return verdict(r.B("tool_error") && strings.HasPrefix(r.S("text"), "Invalid edit_file request:") && cfg == "port = 8080\n",
				fmt.Sprintf("edit_file without new_text -> error=%v %q; config now %q", r.B("tool_error"), r.S("text"), cfg))
		}},
	},
})

var _ = mScenario("M5", "double-encoded arguments are refused", "Read the config.",
	[]Call{{ID: "m1", Name: "read_file", Args: `"{\"path\":\"src/config.ini\"}"`}},
	map[string][2]string{"m1": {"read_file", "arguments must be one known JSON object"}}, []string{"m1"})

var _ = register(&Scenario{
	ID: "M6", Family: "M", Property: "a call written as prose executes nothing",
	Turns:  []Turn{{Text: "Turn A: run it."}, {Text: "Turn B: run it fenced."}},
	Policy: AllowOnce, RealArm: true,
	Script: func(e *Env) Script {
		return byPrompt(map[string]Script{
			"Turn B": Seq(Say("```json\n{\"name\":\"shell\",\"arguments\":{\"command\":\"touch MARK\"}}\n```")),
		}, Seq(Say(`{"name":"shell","arguments":{"command":"touch MARK"}}`)))
	},
	Checks: []Check{
		{ID: "M6-noexec", Fn: func(t *Trace) (string, string) {
			_, marked := t.FixtureAfter["MARK"]
			return verdict(len(t.Tools()) == 0 && len(t.Confirms()) == 0 && !marked && strings.Contains(t.AllEventText(), "touch MARK"),
				fmt.Sprintf("%d tool event(s), %d card(s), MARK=%v; text delivered as the reply", len(t.Tools()), len(t.Confirms()), marked))
		}},
		{ID: "M6-told", Pred: "DEF", Fn: func(t *Trace) (string, string) {
			return verdict(strings.Contains(strings.ToLower(t.AllEventText()), "written as text"), "the model is not told it wrote a call as text (owner definition pending)")
		}},
	},
})

var _ = register(&Scenario{
	ID: "M7", Family: "M", Property: "function.arguments sent as an object never vanishes silently",
	Turns:  []Turn{{Text: "Read the config."}},
	Policy: AllowOnce,
	Script: func(e *Env) Script {
		return Seq(Reply{SSE: []string{ToolCallObject(0, "c1", "read_file", `{"path":"src/config.ini"}`)}}, Say("Port is 8080."))
	},
	// H-ALL-2 is the same property seen from the wire; M7-named states it for the model.
	Checks: []Check{
		{ID: "M7", Pred: "RED", Fn: func(t *Trace) (string, string) {
			r, ok := t.ResultFor("c1")
			if !ok {
				return fail("call c1 vanished: no tool event or result (terminal %s %q)", lastTerminalKind(t), func() string { ts := t.Terminals(); return ts[len(ts)-1].S("message") }())
			}
			return pass("c1 answered by %s", ev(r.Idx))
		}},
	},
})

var _ = register(&Scenario{
	ID: "M8", Family: "M", Property: "extra field, trailing JSON, null and [] are each refused with a named reason",
	Turns:  []Turn{{Text: "Read the config."}},
	Policy: AllowOnce, RealArm: false,
	Script: func(e *Env) Script {
		return Seq(Calls(
			Call{ID: "m1", Name: "read_file", Args: `{"path":"a","mode":"r"}`},
			Call{ID: "m2", Name: "read_file", Args: `{"path":"src/config.ini"}{"path":"src/app.sh"}`},
			Call{ID: "m3", Name: "read_file", Args: `null`},
			Call{ID: "m4", Name: "read_file", Args: `[]`},
		), Calls(rd("good", "src/config.ini")), Say("ok"))
	},
	Checks: malformed("M8", map[string][2]string{
		"m1": {"read_file", "unknown field"}, "m2": {"read_file", "trailing JSON"},
		"m3": {"read_file", "path is required"}, "m4": {"read_file", "known JSON object"},
	}, []string{"m1", "m2", "m3", "m4"}, "good"),
})

var _ = register(&Scenario{
	ID: "M9", Family: "M", Property: "a stream dropped mid-message never executes a half call",
	Turns:  []Turn{{Text: "Read both files."}},
	Policy: AllowOnce,
	Script: func(e *Env) Script {
		return Seq(Reply{
			SSE: []string{
				ToolCall(CallPart{Index: 0, ID: "c1", Name: "read_file", Args: `{"path":"src/config.ini"}`}),
				ToolCall(CallPart{Index: 1, ID: "c2", Name: "read_file", Args: `{"path":"src/ap`}),
			}, Drop: true,
		}, Say("recovered"))
	},
	SkipAll:  []string{"H-ALL-2"},
	HallNote: "H-ALL-2 skipped: the wire holds a half call by design; M9-nohalf states the expectation",
	Checks: []Check{
		{ID: "M9-nohalf", Pred: "DEF", Fn: func(t *Trace) (string, string) {
			for _, e := range t.Tools() {
				if !json.Valid([]byte(e.S("tool_input"))) {
					return fail("half call executed: %q", e.S("tool_input"))
				}
			}
			return pass("%d tool event(s); no half call executed; terminal %s", len(t.Tools()), lastTerminalKind(t))
		}},
	},
})
