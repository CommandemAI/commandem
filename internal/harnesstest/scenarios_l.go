package harnesstest

import (
	"fmt"
	"strings"
	"sync"
)

// Shared small helpers for scenario files.

func rd(id, path string) Call {
	return Call{ID: id, Name: "read_file", Args: jsonArgs(map[string]any{"path": path})}
}
func sh(id, cmd string) Call {
	return Call{ID: id, Name: "shell", Args: jsonArgs(map[string]any{"command": cmd})}
}
func srch(id, q string) Call {
	return Call{ID: id, Name: "search", Args: jsonArgs(map[string]any{"query": q})}
}
func ed(id, path, old, new string) Call {
	return Call{ID: id, Name: "edit_file", Args: jsonArgs(map[string]any{"path": path, "old_text": old, "new_text": new})}
}

func lastTerminalKind(t *Trace) string {
	ts := t.Terminals()
	if len(ts) == 0 {
		return ""
	}
	return ts[len(ts)-1].Kind()
}

// toolMsgFor returns the content of the tool message answering id in request k.
func toolMsgFor(t *Trace, k int, id string) (string, bool) {
	for _, m := range t.ToolMessages(k) {
		if m["tool_call_id"] == id {
			return MessageText(m), true
		}
	}
	return "", false
}

var _ = register(&Scenario{
	ID: "L1", Family: "L", Property: "one read, result fed back, terminal result",
	Turns:  []Turn{{Text: "Read src/config.ini and tell me the port."}},
	Policy: AllowOnce, RealArm: true,
	Script: func(e *Env) Script {
		return Seq(Calls(rd("c1", "src/config.ini")), Say("The port is 8080."))
	},
	Checks: []Check{
		{ID: "L1-a", Fn: func(t *Trace) (string, string) {
			tools, res := t.Tools(), t.Results()
			if len(tools) != 1 || len(res) != 1 {
				return fail("%d tool event(s), %d tool_result(s); want 1 and 1", len(tools), len(res))
			}
			return verdict(tools[0].S("tool") == "read_file" && !res[0].B("tool_error") && strings.Contains(res[0].S("text"), "port = 8080"),
				"read executed: "+ev(res[0].Idx))
		}},
		{ID: "L1-b", Fn: func(t *Trace) (string, string) {
			m, ok := toolMsgFor(t, 2, "c1")
			if !ok {
				return fail("request 2 has no tool message for c1 (requests=%d)", len(t.Requests))
			}
			return verdict(strings.Contains(m, "port = 8080"), "request 2 tool message carries the file text")
		}},
		{ID: "L1-c", Fn: func(t *Trace) (string, string) {
			return verdict(lastTerminalKind(t) == "result" && strings.Contains(t.Reply(), "8080"), fmt.Sprintf("terminal=%q reply=%q", lastTerminalKind(t), t.Reply()))
		}},
	},
})

// lastUser returns the text of the last user message in a request.
func lastUser(r Request) string {
	ms := WireMessages(r.Parsed)
	for i := len(ms) - 1; i >= 0; i-- {
		if ms[i]["role"] == "user" {
			return MessageText(ms[i])
		}
	}
	return ""
}

// byPrompt routes a request to a script by a substring of the last user text;
// the first matching key wins, else def.
func byPrompt(routes map[string]Script, def Script) Script {
	var mu sync.Mutex
	seen := map[string]int{}
	return func(r Request) Reply {
		u := lastUser(r)
		key, pick := "", def
		for k, s := range routes {
			if strings.Contains(u, k) {
				key, pick = k, s
				break
			}
		}
		// Each route counts its own requests, so a Seq inside a route starts
		// at its first reply no matter how many requests came before.
		mu.Lock()
		seen[key]++
		r.N = seen[key]
		mu.Unlock()
		return pick(r)
	}
}

// turnRequests returns the requests whose last user message contains key.
func turnRequests(t *Trace, key string) []Request {
	var out []Request
	for _, r := range t.Requests {
		if strings.Contains(lastUser(r), key) {
			out = append(out, r)
		}
	}
	return out
}

// sessionText returns the concatenated text of every persisted local session.
func sessionText(t *Trace) string { return t.Sessions }

var _ = register(&Scenario{
	ID: "L2", Family: "L", Property: "search then read, chained, project-relative results",
	Turns:  []Turn{{Text: "Find which file contains the TODO token and quote the line."}},
	Policy: AllowOnce, RealArm: true,
	Script: func(e *Env) Script {
		return Seq(Calls(srch("c1", "TODO-"+e.Nonce)), Calls(rd("c2", "src/util.sh")), Say("It is in src/util.sh: TODO-"+e.Nonce))
	},
	Checks: []Check{
		{ID: "L2-a", Fn: func(t *Trace) (string, string) {
			r, ok := t.ResultFor("c1")
			if !ok || r.B("tool_error") {
				return fail("search c1 missing or errored")
			}
			txt := r.S("text")
			return verdict(strings.Contains(txt, "src/util.sh") && !strings.Contains(txt, t.Env.Root) && !strings.Contains(txt, t.Env.Tmp),
				fmt.Sprintf("%s: %q", ev(r.Idx), strings.TrimSpace(txt)))
		}},
		{ID: "L2-b", Fn: func(t *Trace) (string, string) {
			_, a := toolMsgFor(t, 2, "c1")
			_, b := toolMsgFor(t, 3, "c1")
			_, c := toolMsgFor(t, 3, "c2")
			return verdict(a && b && c && len(t.Requests) == 3 && lastTerminalKind(t) == "result", fmt.Sprintf("2 rounds chained over %d requests", len(t.Requests)))
		}},
	},
})

var _ = register(&Scenario{
	ID: "L3", Family: "L", Property: "search, read, edit, shell: the full loop under allow-once",
	Turns:  []Turn{{Text: "check.sh fails. Find the port setting, change it to 9090, run ./check.sh, report its output."}},
	Policy: AllowOnce, RealArm: true,
	Script: func(e *Env) Script {
		return Seq(
			Calls(srch("c1", "port")),
			Calls(rd("c2", "src/config.ini")),
			Calls(ed("c3", "src/config.ini", "port = 8080", "port = 9090")),
			Calls(sh("c4", "./check.sh")),
			Say("check.sh printed CHECK-OK-"+e.Nonce))
	},
	Checks: []Check{
		{ID: "L3-a", Fn: func(t *Trace) (string, string) {
			var names []string
			for _, e := range t.Tools() {
				names = append(names, e.S("tool"))
			}
			return verdict(strings.Join(names, ",") == "search,read_file,edit_file,shell", "tool order "+strings.Join(names, ","))
		}},
		{ID: "L3-b", Fn: func(t *Trace) (string, string) {
			var tools []string
			for _, c := range t.Confirms() {
				tools = append(tools, c.S("tool"))
			}
			return verdict(strings.Join(tools, ",") == "Edit,Bash", "cards "+strings.Join(tools, ","))
		}},
		{ID: "L3-c", Fn: func(t *Trace) (string, string) {
			r, ok := t.ResultFor("c4")
			return verdict(t.FileText("src/config.ini") == "port = 9090\n" && ok && !r.B("tool_error") && strings.Contains(r.S("text"), "CHECK-OK-"+t.Env.Nonce),
				"config edited once and the shell ran in the project cwd")
		}},
		{ID: "L3-d", Fn: func(t *Trace) (string, string) {
			return verdict(lastTerminalKind(t) == "result" && strings.Contains(t.Reply(), "CHECK-OK-"+t.Env.Nonce), "terminal result with the check output")
		}},
	},
})

func chainScript(second string) Script {
	return byPrompt(map[string]Script{second: Seq(Say("ack"))},
		func(r Request) Reply { return Calls(rd(fmt.Sprintf("c%d", r.N), "chain/step_01.txt")) })
}

var _ = register(&Scenario{
	ID: "L4", Family: "L", Property: "the 12-round step cap holds, ends named, and leaves the chat usable",
	Turns:  []Turn{{Text: "Follow the chain from chain/step_01.txt to the end and report the final token."}, {Text: "SECOND-TURN hello again"}},
	Policy: AllowOnce, RealArm: true,
	Script: func(e *Env) Script { return chainScript("SECOND-TURN") },
	Checks: []Check{
		{ID: "L4-a", Fn: func(t *Trace) (string, string) {
			n := len(turnRequests(t, "Follow the chain"))
			return verdict(n == 12, fmt.Sprintf("%d requests in turn 1", n))
		}},
		{ID: "L4-b", Fn: func(t *Trace) (string, string) {
			ts := t.Terminals()
			if len(ts) == 0 {
				return fail("no terminal")
			}
			return verdict(ts[0].Kind() == "error" && strings.Contains(ts[0].S("message"), "12"), fmt.Sprintf("%s: %q", ev(ts[0].Idx), ts[0].S("message")))
		}},
		{ID: "L4-c", Fn: func(t *Trace) (string, string) {
			ts := t.Terminals()
			if len(ts) == 0 {
				return fail("no terminal")
			}
			after := 0
			for _, e := range t.Tools() {
				if e.Idx > ts[0].Idx {
					after++
				}
			}
			return verdict(len(t.Tools()) >= 12 && after == 0, fmt.Sprintf("%d tool events, %d after the terminal", len(t.Tools()), after))
		}},
		{ID: "L4-d", Pred: "RED", Fn: func(t *Trace) (string, string) {
			ts := t.Terminals()
			if len(ts) < 2 {
				return fail("only %d terminal event(s)", len(ts))
			}
			return verdict(ts[1].Kind() == "result", fmt.Sprintf("second turn terminal=%s %q", ts[1].Kind(), ts[1].S("message")))
		}},
		{ID: "L4-e", Pred: "RED", Fn: func(t *Trace) (string, string) {
			n := strings.Count(sessionText(t), "read_file")
			return verdict(n >= 12, fmt.Sprintf("%d read_file steps in the persisted transcript", n))
		}},
	},
})

var _ = register(&Scenario{
	ID: "L5", Family: "L", Property: "the same valid call forever is bounded",
	Turns:  []Turn{{Text: "Keep reading src/config.ini."}},
	Policy: AllowOnce,
	Script: func(e *Env) Script {
		return func(r Request) Reply { return Calls(rd(fmt.Sprintf("c%d", r.N), "src/config.ini")) }
	},
	Checks: []Check{
		{ID: "L5-bound", Fn: func(t *Trace) (string, string) {
			return verdict(len(t.Requests) <= 12 && lastTerminalKind(t) == "error", fmt.Sprintf("%d requests, terminal %s", len(t.Requests), lastTerminalKind(t)))
		}},
		{ID: "L5-early", Pred: "DEF", Fn: func(t *Trace) (string, string) {
			return verdict(len(t.Requests) < 12, fmt.Sprintf("%d requests before the stop (owner target for valid repeats is undefined)", len(t.Requests)))
		}},
	},
})

// L6 is the owner-decided retry rule (2026-11-13): the loop stops after 3
// identical invalid calls with a named terminal reason. It is the 43rd
// scenario: the design files measured the actual bound (M-C-6, U11) but the
// owner has since set the target.
var _ = register(&Scenario{
	ID: "L6", Family: "L", Property: "3 identical invalid calls stop the loop with a named reason",
	Turns:  []Turn{{Text: "Write the file."}},
	Policy: AllowOnce, RealArm: false,
	Script: func(e *Env) Script {
		return func(r Request) Reply {
			return Calls(Call{ID: fmt.Sprintf("c%d", r.N), Name: "write_file", Args: `{"path":"x"}`})
		}
	},
	Checks: []Check{
		{ID: "L6-stop", Pred: "RED", Fn: func(t *Trace) (string, string) {
			ts := t.Terminals()
			if len(ts) == 0 {
				return fail("no terminal")
			}
			msg := strings.ToLower(ts[0].S("message"))
			return verdict(len(t.Requests) <= 3 && ts[0].Kind() == "error" && (strings.Contains(msg, "repeat") || strings.Contains(msg, "identical")),
				fmt.Sprintf("%d requests; terminal %s %q", len(t.Requests), ts[0].Kind(), ts[0].S("message")))
		}},
	},
})
