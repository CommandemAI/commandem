package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// These controls exercise the actual command and local process boundary. The
// fixture only counts real resume requests; capability/version probes do not
// count as model turns. No provider is used.
// This wrapper observes the flags on the command that actually executes. It
// invokes the original production handler exactly once, without a second parse.
func automaticNudgeVerb(t *testing.T, wantWatch bool, args ...string) (int, string, string) {
	t.Helper()
	out, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	diag, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer diag.Close()
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = out, diag
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	root := newRootCmd()
	command, _, err := root.Find([]string{"nudge"})
	if err != nil || command.Name() != "nudge" || command.RunE == nil {
		t.Fatal("INSTRUMENT_INVALID: actual nudge command absent")
	}
	original := command.RunE
	admitted := false
	command.RunE = func(c *cobra.Command, positionals []string) error {
		watch, watchErr := c.Flags().GetBool("watch")
		maxTurns, turnsErr := c.Flags().GetInt("max-turns")
		watchFlag, turnsFlag := c.Flags().Lookup("watch"), c.Flags().Lookup("max-turns")
		if watchErr != nil || turnsErr != nil || watchFlag == nil || turnsFlag == nil || watchFlag.Value.Type() != "bool" || turnsFlag.Value.Type() != "int" || watch != wantWatch || maxTurns != 2 || watchFlag.Changed != wantWatch || !turnsFlag.Changed {
			t.Fatal("INSTRUMENT_INVALID: actual executing watch/max-turns flag admission")
		}
		if admitted {
			t.Fatal("INSTRUMENT_INVALID: duplicate command dispatch")
		}
		admitted = true
		t.Logf("NUDGE_FLAGS_ADMITTED watch=%t watch_changed=%t max_turns=%d max_turns_changed=true getters_ok=true", watch, watchFlag.Changed, maxTurns)
		return original(c, positionals)
	}
	root.SetArgs(args)
	runErr := root.Execute()
	if !admitted {
		t.Fatal("INSTRUMENT_INVALID: nudge handler was not reached")
	}
	code := 0
	var exit *exitErr
	if errors.As(runErr, &exit) {
		code = exit.code
	} else if runErr != nil {
		code = 1
	}
	ob, readErr := os.ReadFile(out.Name())
	if readErr != nil {
		t.Fatal(readErr)
	}
	eb, readErr := os.ReadFile(diag.Name())
	if readErr != nil {
		t.Fatal(readErr)
	}
	return code, string(ob), string(eb)
}

func automaticNudgeFixture(t *testing.T, firstResult string, watch bool, explicit string, observeArgs ...func([]string, []string)) int {
	t.Helper()
	dir := roleFixture(t, "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
	t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
	t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")
	priorTail := "Next step: migrate the remaining matcher."
	if explicit != "" {
		priorTail = "No remaining work."
	}
	seedOwnedSession(t, home, dir, "role-fixture", "sess-owned", priorTail)
	bin := filepath.Join(t.TempDir(), "claude-fixture")
	calls := filepath.Join(home, "actual-turns")
	allCalls := filepath.Join(home, "all-invocations")
	probes := filepath.Join(home, "version-probes")
	argsFile := filepath.Join(home, "actual-argv")
	firstArgsFile := filepath.Join(home, "first-actual-argv")
	lastArgsFile := filepath.Join(home, "last-actual-argv")
	first := filepath.Join(home, "first-turn-complete")
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	result := func(text string) string {
		b, err := json.Marshal(map[string]any{"type": "result", "subtype": "success", "result": text, "session_id": "sess-owned", "total_cost_usd": 0})
		if err != nil {
			t.Fatal(err)
		}
		return quote(string(b))
	}
	script := "#!/bin/sh\nset -eu\n" +
		"printf '%s\n' invocation >> " + quote(allCalls) + "\n" +
		"printf '%s\\0' \"$@\" >> " + quote(argsFile) + "\n" +
		"if [ \"$#\" -eq 1 ] && [ \"$1\" = --version ]; then printf '%s\n' probe >> " + quote(probes) + "; printf '%s\n' 'claude fixture 1.0'; exit 0; fi\n" +
		"case \" $* \" in *\" --resume sess-owned \"*) ;; *) printf '%s\n' 'INSTRUMENT_INVALID: unclassified or wrong-resume fake invocation' >&2; exit 9;; esac\n" +
		"printf '%s\n' actual-turn >> " + quote(calls) + "\n" +
		"printf '%s\\0' \"$@\" > " + quote(lastArgsFile) + "\n" +
		"printf '%s\n' '{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":\"sess-owned\"}'\n" +
		"if [ ! -f " + quote(first) + " ]; then\n printf '%s\\0' \"$@\" > " + quote(firstArgsFile) + "\n : > " + quote(first) + "\n printf '%s\n' " + result(firstResult) +
		"\nelse\n printf '%s\n' " + result("AUTOPILOT_DONE") + "\nfi\n"
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	args := []string{"nudge", "role-fixture"}
	if explicit != "" {
		args = append(args, explicit)
	}
	args = append(args, "--yes", "--max-turns", "2")
	if watch {
		args = append(args, "--watch")
	}
	code, out, diag := automaticNudgeVerb(t, watch, args...)
	if code != 0 {
		t.Fatalf("INSTRUMENT_INVALID: nudge exit=%d out=%s diagnostic=%s", code, out, diag)
	}
	if !strings.Contains(out, firstResult) {
		t.Fatal("INSTRUMENT_INVALID: first result was not delivered through nudge output")
	}
	data, err := os.ReadFile(calls)
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: actual resume receiver absent: %v", err)
	}
	argv, err := os.ReadFile(firstArgsFile)
	if err != nil {
		t.Fatal(err)
	}
	wantInput := "finish the policy migration"
	if explicit != "" {
		wantInput = explicit
	}
	if !strings.Contains(string(argv), wantInput) {
		t.Fatal("INSTRUMENT_INVALID: actual resume did not receive the expected authorized input")
	}
	n := strings.Count(string(data), "actual-turn\n")
	allData, err := os.ReadFile(allCalls)
	if err != nil {
		t.Fatal("INSTRUMENT_INVALID: all-invocation receipt absent")
	}
	probeData, err := os.ReadFile(probes)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	allCount, probeCount := strings.Count(string(allData), "invocation\n"), strings.Count(string(probeData), "probe\n")
	if allCount != n+probeCount {
		t.Fatal("INSTRUMENT_INVALID: closed probe/turn counts disagree")
	}
	t.Logf("receiver_actual_turn_count=%d all_invocations=%d version_probes=%d first_result_delivered=true first_argv_admitted=true init_session_emitted=true", n, allCount, probeCount)
	if len(observeArgs) > 0 {
		last, err := os.ReadFile(lastArgsFile)
		if err != nil {
			t.Fatal("INSTRUMENT_INVALID: last actual nudge argv receipt")
		}
		firstTokens := strings.Split(strings.TrimSuffix(string(argv), "\x00"), "\x00")
		lastTokens := strings.Split(strings.TrimSuffix(string(last), "\x00"), "\x00")
		for _, observe := range observeArgs {
			observe(firstTokens, lastTokens)
		}
	}
	return n
}

func TestAutomaticNudgeWatchStopsAfterCompletedReply(t *testing.T) {
	if n := automaticNudgeFixture(t, "No remaining work.", true, ""); n != 1 {
		t.Fatalf("AUTOMATIC_TURN_WITHOUT_PENDING_COMPLETED: actual_turns=%d want=1", n)
	}
}

func TestAutomaticNudgeWatchStopsForOwnerDecision(t *testing.T) {
	if n := automaticNudgeFixture(t, "Which option do you prefer?", true, ""); n != 1 {
		t.Fatalf("AUTOMATIC_TURN_WITHOUT_PENDING_DECISION: actual_turns=%d want=1", n)
	}
}

func TestAutomaticNudgeWatchContinuesUnfinishedWork(t *testing.T) {
	if n := automaticNudgeFixture(t, "Next step: finish migrating the matcher.", true, ""); n != 2 {
		t.Fatalf("unfinished authorized work got %d actual turns, want 2", n)
	}
}

func TestAutomaticNudgePreservesExplicitOwnerRequest(t *testing.T) {
	if n := automaticNudgeFixture(t, "No remaining work.", false, "Owner requested status."); n != 1 {
		t.Fatalf("explicit one-shot request got %d actual turns, want 1", n)
	}
}

// These two cases bind stop telemetry to the actual newly returned session.
// The original four dispatch baseline cases above remain byte-identical.
func automaticNudgeHaltLedger(t *testing.T, reply, reason, decision string) {
	t.Helper()
	dir := roleFixture(t, "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
	t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
	t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")
	seedOwnedSession(t, home, dir, "role-fixture", "sess-owned", "Next step: migrate the remaining matcher.")
	returned := "sess-returned-" + reason
	bin := filepath.Join(t.TempDir(), "claude-halt-ledger-fixture")
	calls, argv := filepath.Join(home, "actual-turns"), filepath.Join(home, "actual-argv")
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	encode := func(v map[string]any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return quote(string(b))
	}
	initEvent := encode(map[string]any{"type": "system", "subtype": "init", "session_id": returned})
	result := encode(map[string]any{"type": "result", "subtype": "success", "result": reply, "session_id": returned, "total_cost_usd": 0})
	script := "#!/bin/sh\nset -eu\n" +
		"if [ \"$#\" -eq 1 ] && [ \"$1\" = --version ]; then printf '%s\\n' 'claude fixture 1.0'; exit 0; fi\n" +
		"case \" $* \" in *\" --resume sess-owned \"*) ;; *) printf '%s\\n' 'INSTRUMENT_INVALID: unexpected halt-ledger invocation' >&2; exit 9;; esac\n" +
		"printf '%s\\n' actual-turn >> " + quote(calls) + "\n" +
		"printf '%s\\0' \"$@\" >> " + quote(argv) + "\n" +
		"printf '%s\\n' " + initEvent + "\nprintf '%s\\n' " + result + "\n"
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	code, out, diag := automaticNudgeVerb(t, true, "nudge", "role-fixture", "--yes", "--watch", "--max-turns", "2")
	if code != 0 || !strings.Contains(out, reply) {
		t.Fatalf("INSTRUMENT_INVALID: halt-ledger result not delivered: exit=%d out=%s diagnostic=%s", code, out, diag)
	}
	actual, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	if string(actual) != "actual-turn\n" {
		t.Fatalf("HALT_LEDGER_MUST_STOP_AFTER_ONE_TURN: %q", actual)
	}
	actualArgs, err := os.ReadFile(argv)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(actualArgs), "--resume\x00sess-owned\x00") || !strings.Contains(string(actualArgs), "finish the policy migration") {
		t.Fatal("INSTRUMENT_INVALID: initial owned resume/authorized goal absent")
	}
	got := readAutoContinueOutcomes(0)
	if len(got) != 2 {
		t.Fatalf("HALT_LEDGER_SENT_AND_HALT_ROWS: want2 got%d: %+v", len(got), got)
	}
	sent, halt := got[0], got[1]
	if sent.Source != "cli" || sent.Project != "role-fixture" || sent.Decision != "continue" || sent.SessionID != "sess-owned" || sent.HaltReason != "" {
		t.Fatalf("HALT_LEDGER_MUST_PRESERVE_SENT_TURN: %+v", sent)
	}
	if halt.Source != "cli" || halt.Project != "role-fixture" || halt.Decision != decision || halt.HaltReason != reason || halt.SessionID != returned || halt.NextTurn != nil || halt.Remaining != 1 || halt.TS == "" {
		t.Fatalf("HALT_LEDGER_MUST_NAME_ACTUAL_RETURNED_SESSION_AND_STOP: %+v", halt)
	}
	data, err := os.ReadFile(filepath.Join(stateDir(), "agents.json"))
	if err != nil {
		t.Fatal(err)
	}
	var store struct {
		Runs []struct {
			Project string `json:"project"`
			Kind    string `json:"kind"`
			Phase   string `json:"phase"`
			Reason  string `json:"reason"`
			EndedAt string `json:"ended_at"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(data, &store); err != nil {
		t.Fatal(err)
	}
	if len(store.Runs) != 1 || store.Runs[0].Project != "role-fixture" || store.Runs[0].Kind != "nudge" || store.Runs[0].Phase != "done" || store.Runs[0].Reason != reason || store.Runs[0].EndedAt == "" {
		t.Fatalf("HALT_LEDGER_TERMINAL_RUN_MUST_RETAIN_ACTUAL_REASON: %+v", store.Runs)
	}
	t.Logf("NUDGE_HALT_LEDGER admitted=true actual_turn_count=1 sent_rows=1 halt_rows=1 returned_session_distinct=true next_turn_absent=true terminal_reason=%s", reason)
}

func TestAutomaticNudgeCompletedHaltLedgerUsesReturnedSession(t *testing.T) {
	automaticNudgeHaltLedger(t, "No remaining work.", "done_phrase", "halt_done")
}

func TestAutomaticNudgeDecisionHaltLedgerUsesReturnedSession(t *testing.T) {
	automaticNudgeHaltLedger(t, "Which option do you prefer?", "awaiting_decision", "halt_waiting")
}

func TestAutomaticProducerNudgeWatchReason(t *testing.T) {
	var first, last []string
	n := automaticNudgeFixture(t, "Next step: finish migrating the matcher.", true, "", func(a, b []string) { first, last = a, b })
	if n != 2 || len(first) == 0 || len(last) == 0 || strings.HasPrefix(first[len(first)-1], "⟳ commandem automatic ") {
		t.Fatal("INSTRUMENT_INVALID: two actual invocations and unchanged explicit first task")
	}
	if last[len(last)-1] != "⟳ commandem automatic v1: idle_continue\n\nPlease continue." {
		t.Error("GO_NUDGE_WATCH_FOLLOWON_REASON")
	}
}

func TestAutomaticProducerNudgeOwnerLiteral(t *testing.T) {
	const owner = "Owner requested status."
	var first, last []string
	n := automaticNudgeFixture(t, "No remaining work.", false, owner, func(a, b []string) { first, last = a, b })
	if n != 1 || len(first) == 0 || len(last) == 0 || first[len(first)-1] != owner || last[len(last)-1] != owner {
		t.Fatal("explicit owner one-shot must remain exact unwrapped input")
	}
}
