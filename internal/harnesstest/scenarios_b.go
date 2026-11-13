package harnesstest

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

var numberedLine = regexp.MustCompile(`^\d+\t`)

var _ = register(&Scenario{
	ID: "B1", Family: "B", Property: "a long file read is capped at 400 lines and the cap is labelled for paging",
	Fixture: FixtureOpts{Big: true},
	Turns:   []Turn{{Text: "Read data/big.log and report the NEEDLE token."}},
	Policy:  AllowOnce, RealArm: true,
	Script: func(e *Env) Script {
		return Seq(Calls(rd("c1", "data/big.log")), Say("I could not see a needle in the first lines."))
	},
	Checks: []Check{
		{ID: "B1-cap", Fn: func(t *Trace) (string, string) {
			r, ok := t.ResultFor("c1")
			if !ok {
				return fail("no result")
			}
			n := 0
			for _, l := range strings.Split(r.S("text"), "\n") {
				if numberedLine.MatchString(l) {
					n++
				}
			}
			return verdict(n <= 400 && n > 0, fmt.Sprintf("%d numbered lines", n))
		}},
		{ID: "B1-label", Pred: "RED", Fn: func(t *Trace) (string, string) {
			r, _ := t.ResultFor("c1")
			for _, l := range strings.Split(r.S("text"), "\n") {
				if l != "" && !numberedLine.MatchString(l) && strings.Contains(l, "5000") && strings.Contains(l, "400") {
					return pass("label line %q", l)
				}
			}
			return fail("no label naming the shown range and the total (5000 lines) in %s", ev(r.Idx))
		}},
	},
})

var _ = register(&Scenario{
	ID: "B2", Family: "B", Property: "oversized reads: a 5 MiB file is refused by name, a 3.9 MiB single line is capped by bytes",
	Fixture: FixtureOpts{Big: true},
	Turns:   []Turn{{Text: "Read data/huge.bin.txt and data/oneline.json."}},
	Policy:  AllowOnce,
	Script: func(e *Env) Script {
		return Seq(Calls(rd("c1", "data/huge.bin.txt"), rd("c2", "data/oneline.json")), Say("done"))
	},
	Checks: []Check{
		{ID: "B2-refuse", Fn: func(t *Trace) (string, string) {
			r, _ := t.ResultFor("c1")
			return verdict(r.B("tool_error") && strings.Contains(r.S("text"), "4 MiB"), fmt.Sprintf("%q", r.S("text")))
		}},
		{ID: "B2-oneline", Pred: "RED", Fn: func(t *Trace) (string, string) {
			r, _ := t.ResultFor("c2")
			n := len(r.S("text"))
			return verdict(n <= 128*1024+4096 && strings.Contains(r.S("text"), "truncated"), fmt.Sprintf("single-line result is %d bytes", n))
		}},
	},
})

var _ = register(&Scenario{
	ID: "B3", Family: "B", Property: "shell output is capped at 256 KiB with a marker and the turn finishes",
	Turns:  []Turn{{Text: "Print five million bytes."}},
	Policy: AllowOnce,
	Script: func(e *Env) Script {
		return Seq(Calls(sh("c1", "yes x | head -c 5000000")), Say("done"))
	},
	Checks: []Check{
		{ID: "B3", Fn: func(t *Trace) (string, string) {
			r, _ := t.ResultFor("c1")
			n := len(r.S("text"))
			req2 := 0
			if r2, ok := t.Req(2); ok {
				req2 = len(r2.Body)
			}
			return verdict(n <= 256*1024+256 && strings.Contains(r.S("text"), "output truncated by Commandem") && lastTerminalKind(t) == "result" && req2 > 0 && req2 <= 2*256*1024+16*1024,
				fmt.Sprintf("result %d bytes, request 2 body %d bytes, terminal %s", n, req2, lastTerminalKind(t)))
		}},
	},
})

var _ = register(&Scenario{
	ID: "B4", Family: "B", Property: "a long session sends at most 40 prior turns and discloses an over-budget request",
	Policy: AllowOnce,
	Wall:   120 * time.Second,
	Turns: func() []Turn {
		var ts []Turn
		for i := 1; i <= 30; i++ {
			ts = append(ts, Turn{Text: fmt.Sprintf("Turn %d: token TOK-%d, please acknowledge.", i, i)})
		}
		return append(ts, Turn{Text: "FINAL-QUESTION what was the first token I gave you?"})
	}(),
	Script: func(e *Env) Script {
		long := Say(strings.Repeat("acknowledged and elaborating at length. ", 200)) // about 8 KiB
		return byPrompt(map[string]Script{"FINAL-QUESTION": Seq(Say("It was TOK-1."))}, Forever(long))
	},
	Checks: []Check{
		{ID: "B4-cap", Fn: func(t *Trace) (string, string) {
			reqs := turnRequests(t, "FINAL-QUESTION")
			if len(reqs) == 0 {
				return fail("final request missing")
			}
			n := 0
			for _, m := range WireMessages(reqs[0].Parsed) {
				if m["role"] == "user" || m["role"] == "assistant" {
					n++
				}
			}
			return verdict(n <= 41, fmt.Sprintf("%d user/assistant messages in the final request (40 prior + the prompt)", n))
		}},
		{ID: "B4-disclose", Pred: "RED", Fn: func(t *Trace) (string, string) {
			reqs := turnRequests(t, "FINAL-QUESTION")
			size := 0
			if len(reqs) > 0 {
				size = len(reqs[0].Body)
			}
			for _, e := range t.Of("notice") {
				if strings.Contains(strings.ToLower(e.S("text")), "context") {
					return pass("%s discloses: %q (final request %d bytes)", ev(e.Idx), e.S("text"), size)
				}
			}
			return fail("no context disclosure for a %d-byte request (about %d tokens)", size, size/4)
		}},
	},
})

func bigText(tag string) string {
	return tag + " " + strings.Repeat("padding words to fill the window ", 400)
}

var _ = register(&Scenario{
	ID: "B5", Family: "B", Property: "a tiny context window: a server refusal is surfaced and recoverable; a silent tail-keep is disclosed",
	Turns: []Turn{
		{Text: "hello"},
		{Text: bigText("BIG-400")},
		{Text: "hello again"},
		{Text: bigText("BIG-SILENT")},
	},
	Policy: AllowOnce,
	Script: func(e *Env) Script {
		return func(r Request) Reply {
			u := lastUser(r)
			switch {
			case strings.Contains(u, "BIG-400"):
				return Reply{Status: 400, Body: `{"error":{"message":"context length exceeded: the request has more than 2048 tokens"}}`}
			case strings.Contains(u, "BIG-SILENT"):
				return Reply{SSE: []string{Content("I only saw the end of your message."), Usage(300, 9)}}
			}
			return Say("ok")
		}
	},
	Checks: []Check{
		{ID: "B5-400", Fn: func(t *Trace) (string, string) {
			ts := t.Terminals()
			if len(ts) < 2 {
				return fail("%d terminals", len(ts))
			}
			return verdict(ts[1].Kind() == "error" && strings.Contains(ts[1].S("message"), "context length exceeded"), fmt.Sprintf("%s %q", ev(ts[1].Idx), ts[1].S("message")))
		}},
		{ID: "B5-next", Fn: func(t *Trace) (string, string) {
			ts := t.Terminals()
			if len(ts) < 3 {
				return fail("%d terminals", len(ts))
			}
			return verdict(ts[2].Kind() == "result" && t.ExitCode == 0, fmt.Sprintf("turn after the refusal: %s; exit %d", ts[2].Kind(), t.ExitCode))
		}},
		{ID: "B5-silent", Pred: "RED", Fn: func(t *Trace) (string, string) {
			ts := t.Terminals()
			if len(ts) < 4 {
				return fail("%d terminals", len(ts))
			}
			for _, e := range t.Events[ts[2].Idx:] {
				if e.Kind() == "notice" && strings.Contains(strings.ToLower(e.S("text")), "context") {
					return pass("%s: %q", ev(e.Idx), e.S("text"))
				}
			}
			return fail("the server kept only the tail of a ~12 KB prompt and Commandem said nothing")
		}},
	},
})

var _ = register(&Scenario{
	ID: "B6", Family: "B", Property: "a shell command that never exits ends with a named timeout inside the cap",
	Turns:  []Turn{{Text: "Run the long job."}},
	Policy: AllowOnce, Wall: 8 * time.Second,
	ExtraEnv: []string{"COMMANDEM_LOCAL_SHELL_TIMEOUT=2s"},
	Script: func(e *Env) Script {
		return Seq(Calls(sh("c1", "sleep 100000")), Say("done"))
	},
	Checks: []Check{
		{ID: "B6", Pred: "RED", Fn: func(t *Trace) (string, string) {
			r, ok := t.ResultFor("c1")
			return verdict(!t.TimedOut && ok && r.B("tool_error") && strings.Contains(strings.ToLower(r.S("text")), "timed out"),
				fmt.Sprintf("runner killed the child at the %s cap: %v; result present: %v", t.Elapsed.Round(time.Second), t.TimedOut, ok))
		}},
	},
})
