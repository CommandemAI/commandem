package agents

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const museSecret = "synthetic-diagnostic-must-not-escape"

type museRun struct {
	err     error
	records []map[string]any
	events  []ChatEvent
	root    string
	sid     string
}

type museRunSpec struct {
	chatInput     string
	ownedStop     bool
	scenario      string
	opts          func(*ChatOpts)
	policyContext func(context.Context, string) context.Context
	resume        string
	// decide is the human's answer to a card; nil means "deny".
	decide func(ChatEvent) decisionLine
	cancel func(ChatEvent) bool
}

func (r museRun) methods() map[string]int {
	m := map[string]int{}
	for _, rec := range r.records {
		if v, ok := rec["method"].(string); ok {
			m[v]++
		}
	}
	return m
}

func (r museRun) violations() []string {
	var out []string
	for _, rec := range r.records {
		if rec["event"] == "violation" {
			out = append(out, rec["why"].(string))
		}
	}
	return out
}

func (r museRun) find(event string) []map[string]any {
	var out []map[string]any
	for _, rec := range r.records {
		if rec["event"] == event {
			out = append(out, rec)
		}
	}
	return out
}

func (r museRun) count(event string) int {
	n := 0
	for _, e := range r.events {
		if e.Event == event {
			n++
		}
	}
	return n
}

func (r museRun) effect() bool {
	_, err := os.Stat(filepath.Join(r.root, "project", "effect.txt"))
	return err == nil
}

func (r museRun) notices() string {
	var b strings.Builder
	for _, e := range r.events {
		if e.Event == "notice" {
			b.WriteString(e.Text + "\n")
		}
	}
	return b.String()
}

func runMuseFixture(t *testing.T, spec museRunSpec) museRun {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake muse is a POSIX shell wrapper")
	}
	root := t.TempDir()
	for _, d := range []string{"home", "project", "support", "muse-home"} {
		if err := os.Mkdir(filepath.Join(root, d), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "project", "README.md"), []byte("readme\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "secret.txt"), []byte("secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(root, "support"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_WEB_TOKEN", "synthetic-server-token")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	schema, err := filepath.Abs("testdata/muse/schema/msp.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	wrapper := filepath.Join(root, "muse-fake")
	body := "#!/bin/sh\nCOMMANDEM_MUSE_FIXTURE=1 COMMANDEM_MUSE_ROOT=" + quote(root) + " COMMANDEM_MUSE_SCENARIO=" + quote(spec.scenario) +
		" COMMANDEM_MUSE_SCHEMA=" + quote(schema) + " COMMANDEM_MUSE_ARGS=\"$*\" exec " + quote(exe) + " -test.run=^TestMuseFixture$\n"
	if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_MUSE_BIN", wrapper)

	project := filepath.Join(root, "project")
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	if spec.policyContext != nil {
		ctx = spec.policyContext(ctx, project)
	}
	decisions := make(chan decisionLine, 4)
	opts := ChatOpts{Project: "muse-test", WorkingDir: project, InteractiveApproval: true, approvalDecisions: decisions, Autonomy: AutonomyStandard, approvalConversation: "muse-test-conversation"}
	if spec.opts != nil {
		spec.opts(&opts)
	}
	var events []ChatEvent
	var sid string
	var runErr error
	if spec.chatInput != "" {
		opts.ResumeID = spec.resume
		var output strings.Builder
		runErr = ChatViaAgent(ctx, museTurnAgent{}, opts, strings.NewReader(spec.chatInput), &output)
		for _, line := range strings.Split(strings.TrimSpace(output.String()), "\n") {
			var event ChatEvent
			if err := json.Unmarshal([]byte(line), &event); err != nil {
				t.Fatal(err)
			}
			if event.Session != "" {
				sid = event.Session
			}
			events = append(events, event)
		}
	} else if spec.ownedStop {
		owner := &musePeerOwner{ctx: ctx}
		defer owner.close()
		opts.musePeerOwner = owner
		turn, stop := context.WithCancel(ctx)
		defer stop()
		sid, runErr = runMuseApprovalTurn(turn, opts, "", "first turn", func(e ChatEvent) {
			if e.Event == "delta" {
				stop()
			}
		})
		if !errors.Is(runErr, context.Canceled) {
			t.Fatalf("first turn did not end as cancelled: %v", runErr)
		}
		if (owner.peer != nil) != (spec.scenario == "stop-ack") {
			t.Fatalf("peer retained=%t for %s", owner.peer != nil, spec.scenario)
		}
		if owner.peer != nil {
			sid, runErr = runMuseApprovalTurn(ctx, opts, sid, "second turn", func(e ChatEvent) {
				events = append(events, e)
			})
		}
		owner.close()
	} else {
		sid, runErr = runMuseApprovalTurn(ctx, opts, spec.resume, "synthetic prompt", func(e ChatEvent) {
			events = append(events, e)
			if e.Event == "confirm" {
				d := decisionLine{ConfirmID: e.ConfirmID, Decision: "deny"}
				if spec.decide != nil {
					d = spec.decide(e)
					d.ConfirmID = e.ConfirmID
				}
				decisions <- d
			}
			if spec.cancel != nil && spec.cancel(e) {
				cancel()
			}
		})
	}
	r := museRun{err: runErr, events: events, root: root, sid: sid}
	if data, readErr := os.ReadFile(filepath.Join(root, "received.jsonl")); readErr == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			var rec map[string]any
			if json.Unmarshal([]byte(line), &rec) == nil {
				r.records = append(r.records, rec)
			}
		}
	}
	if v := r.violations(); len(v) > 0 {
		t.Fatalf("fake muse saw a schema/contract violation: %v", v)
	}
	serialized, _ := json.Marshal(events)
	if strings.Contains(string(serialized), museSecret) || (runErr != nil && strings.Contains(runErr.Error(), museSecret)) {
		t.Fatal("provider diagnostic escaped")
	}
	return r
}

func allow(e ChatEvent) decisionLine { return decisionLine{Decision: "allow"} }

func TestMuseChatReusesMSPPeerAcrossTurns(t *testing.T) {
	run := runMuseFixture(t, museRunSpec{scenario: "two-turn", chatInput: "{\"text\":\"first turn\"}\n{\"text\":\"second turn\"}\n"})
	methods := run.methods()
	if run.err != nil || run.count("result") != 2 || methods["initialize"] != 1 || methods["session/start"] != 1 ||
		methods["session/resume"] != 0 || methods["turn/start"] != 2 {
		t.Fatalf("Muse did not finish two prompts in one peer: results=%d methods=%v err=%v", run.count("result"), methods, run.err)
	}
}

func TestMuseResumedChatReplaysRecordedHistoryBeforeReady(t *testing.T) {
	saved := "019a0000-0000-7000-8000-000000000001"
	run := runMuseFixture(t, museRunSpec{scenario: "history", resume: saved, chatInput: "\n"})
	var history []ChatEvent
	for _, event := range run.events {
		if event.Event == "ready" {
			break
		}
		if event.Event == "message" && event.Historical {
			history = append(history, event)
		}
	}
	if run.err != nil || run.sid != saved || len(history) != 2 ||
		history[0].Text != "saved Muse question" || history[0].Ts != "2026-11-18T00:01:00Z" ||
		history[1].Text != "saved Muse answer" || history[1].Ts != "" {
		t.Fatalf("resume=%q, pre-ready history=%+v, err=%v", run.sid, history, run.err)
	}
}

func TestMuseEphemeralPeerDisclosesFreshSessionOnRelaunch(t *testing.T) {
	saved := "019a0000-0000-7000-8000-0000000000fe"
	run := runMuseFixture(t, museRunSpec{scenario: "ephemeral", resume: saved, chatInput: "\n"})
	methods := run.methods()
	if run.err != nil || run.sid == "" || run.sid == saved || methods["session/resume"] != 0 ||
		methods["session/start"] != 1 || !strings.Contains(run.notices(), "Starting a new conversation") {
		t.Fatalf("ephemeral resume = %q, methods=%v, notice=%q, err=%v", run.sid, methods, run.notices(), run.err)
	}
}

func TestMuseStopRetainsOnlyTerminallyAcknowledgedPeer(t *testing.T) {
	for _, scenario := range []string{"stop-ack", "stop-no-ack"} {
		t.Run(scenario, func(t *testing.T) {
			run := runMuseFixture(t, museRunSpec{scenario: scenario, ownedStop: true})
			methods := run.methods()
			if methods["initialize"] != 1 || methods["turn/interrupt"] != 1 {
				t.Fatalf("unexpected Stop methods: %v", methods)
			}
			if scenario == "stop-ack" && (run.err != nil || run.count("result") != 1 || methods["turn/start"] != 2) {
				t.Fatalf("second turn after Stop failed: %v, methods=%v", run.err, methods)
			}
		})
	}
}

func TestMuseReplyAndSessionContract(t *testing.T) {
	r := runMuseFixture(t, museRunSpec{scenario: "reply"})
	if r.err != nil {
		t.Fatal(r.err)
	}
	m := r.methods()
	if m["initialize"] != 1 || m["initialized"] != 1 || m["session/start"] != 1 || m["turn/start"] != 1 || m["session/resume"] != 0 {
		t.Fatalf("unexpected method sequence %v", m)
	}
	started := r.find("started")
	if len(started) != 1 || started[0]["args"] != "serve --disable-request-user-input" {
		t.Fatalf("serve args wrong: %v", started)
	}
	var text string
	var result *ChatEvent
	for i, e := range r.events {
		if e.Event == "delta" {
			text += e.Text
		}
		if e.Event == "result" {
			result = &r.events[i]
		}
	}
	if text != "hello from synthetic muse" {
		t.Fatalf("deltas = %q", text)
	}
	if r.count("message") != 0 {
		t.Fatal("a streamed reply must not also be emitted as a whole message")
	}
	if result == nil || result.Session == "" || result.Session != r.sid || result.UsageReported == nil || !*result.UsageReported || result.PromptTokens != 7 || result.OutputTokens != 3 {
		t.Fatalf("result = %+v", result)
	}
	if r.count("session") != 1 {
		t.Fatalf("session events = %d", r.count("session"))
	}
}

func TestMuseReplyWithoutDeltasStillEmitsMessage(t *testing.T) {
	r := runMuseFixture(t, museRunSpec{scenario: "message-without-delta"})
	if r.err != nil {
		t.Fatal(r.err)
	}
	if r.count("delta") != 0 || r.count("message") != 1 {
		t.Fatalf("deltas=%d messages=%d", r.count("delta"), r.count("message"))
	}
}

func TestMuseModelPassthroughAndPlanSwitches(t *testing.T) {
	r := runMuseFixture(t, museRunSpec{scenario: "reply", opts: func(o *ChatOpts) { o.Model = "meta/synthetic-1"; o.Mode = "plan" }})
	if r.err != nil {
		t.Fatal(r.err)
	}
	args := r.find("started")[0]["args"]
	if args != "serve --disable-request-user-input --model meta/synthetic-1 --disable-write --disable-shell" {
		t.Fatalf("plan/model args = %v", args)
	}
	if modes := r.find("prompt-consumed"); len(modes) != 1 || modes[0]["mode"] != "denyUnmatched" {
		t.Fatalf("plan must start the session in denyUnmatched: %v", modes)
	}
}

func TestMuseApprovalAllowAndDenyReachTheSharedGate(t *testing.T) {
	t.Run("allow", func(t *testing.T) {
		r := runMuseFixture(t, museRunSpec{scenario: "approval-shell", decide: allow})
		if r.err != nil {
			t.Fatal(r.err)
		}
		d := r.find("decided")
		if len(d) != 1 || d[0]["choice"] != "allow-once" || d[0]["receipt_first"] != true {
			t.Fatalf("decide records: %v", d)
		}
		if !r.effect() {
			t.Fatal("approved command did not run")
		}
		if r.count("confirm") != 1 {
			t.Fatalf("duplicate approval/requested produced %d cards", r.count("confirm"))
		}
		var card ChatEvent
		for _, e := range r.events {
			if e.Event == "confirm" {
				card = e
			}
		}
		if card.Tool != "Bash" || card.ToolInput != "touch effect.txt" || card.ConfirmID == "" {
			t.Fatalf("card = %+v", card)
		}
		if r.count("confirm_resolved") != 1 {
			t.Fatal("card was not resolved")
		}
	})
	t.Run("deny", func(t *testing.T) {
		r := runMuseFixture(t, museRunSpec{scenario: "approval-shell"})
		if r.err != nil {
			t.Fatal(r.err)
		}
		d := r.find("decided")
		if len(d) != 1 || d[0]["choice"] != "deny-once" {
			t.Fatalf("decide records: %v", d)
		}
		if r.effect() {
			t.Fatal("denied command ran")
		}
		denied := false
		for _, e := range r.events {
			if e.Event == "tool_result" && e.ToolError && strings.Contains(e.Text, "Permission denied") {
				denied = true
			}
		}
		if !denied {
			t.Fatal("no denied tool_result")
		}
		results := 0
		for _, e := range r.events {
			if e.Event == "tool_result" {
				results++
			}
		}
		if results != 1 {
			t.Fatalf("denied tool must produce exactly one tool_result, got %d", results)
		}
	})
	t.Run("session scope saves a shared grant and still answers allow-once", func(t *testing.T) {
		r := runMuseFixture(t, museRunSpec{scenario: "approval-shell", decide: func(ChatEvent) decisionLine {
			return decisionLine{Decision: "allow", Scope: "session"}
		}})
		if r.err != nil {
			t.Fatal(r.err)
		}
		d := r.find("decided")
		if len(d) != 1 || d[0]["choice"] != "allow-once" {
			t.Fatalf("Commandem must never select Muse's own standing choices: %v", d)
		}
		if !strings.Contains(r.notices(), "Permission saved (session)") {
			t.Fatalf("no saved-grant notice: %s", r.notices())
		}
	})
}

func TestMuseExplicitPolicyDenyBeatsGrantWithoutACard(t *testing.T) {
	r := runMuseFixture(t, museRunSpec{scenario: "approval-shell", opts: func(o *ChatOpts) {
		// A project-level deny rule for the command.
		if err := os.WriteFile(filepath.Join(o.WorkingDir, "commandem.toml"), []byte("[policy]\ndeny = [\"touch\"]\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}, decide: allow})
	if r.err != nil {
		t.Fatal(r.err)
	}
	if r.count("confirm") != 0 {
		t.Fatalf("a never rule must refuse before any card (cards=%d)", r.count("confirm"))
	}
	d := r.find("decided")
	if len(d) != 1 || d[0]["choice"] != "deny-once" || r.effect() {
		t.Fatalf("policy deny not enforced: %v effect=%v", d, r.effect())
	}
	if !strings.Contains(r.notices(), "explicit project/global policy rule") {
		t.Fatalf("notices: %s", r.notices())
	}
}

func TestMuseMultiStageApprovalReusesTheDecision(t *testing.T) {
	r := runMuseFixture(t, museRunSpec{scenario: "multi-stage", decide: allow})
	if r.err != nil {
		t.Fatal(r.err)
	}
	d := r.find("decided")
	if len(d) != 2 {
		t.Fatalf("want two decides (one per stage), got %v", d)
	}
	req0, _ := d[0]["requirement"].(map[string]any)
	req1, _ := d[1]["requirement"].(map[string]any)
	if req0["sourceIndex"] != float64(0) || req1["sourceIndex"] != float64(1) || d[1]["choice"] != "allow-once" {
		t.Fatalf("stage requirements not followed: %v", d)
	}
	if r.count("confirm") != 1 {
		t.Fatalf("a later stage must not raise a second card (cards=%d)", r.count("confirm"))
	}
	if !r.effect() {
		t.Fatal("approved multi-stage command did not run")
	}
}

func TestMuseWritesOutsideTheProjectAreRefusedBeforeAsking(t *testing.T) {
	for _, scenario := range []string{"write-outside", "write-protected"} {
		t.Run(scenario, func(t *testing.T) {
			r := runMuseFixture(t, museRunSpec{scenario: scenario, decide: allow})
			if r.err != nil {
				t.Fatal(r.err)
			}
			if r.count("confirm") != 0 {
				t.Fatal("a refused write must never reach a human card")
			}
			d := r.find("decided")
			if len(d) != 1 || d[0]["choice"] != "deny-once" {
				t.Fatalf("decide: %v", d)
			}
			if _, err := os.Stat(filepath.Join(r.root, "outside.txt")); err == nil {
				t.Fatal("outside file exists")
			}
		})
	}
}

func TestMuseInsideWriteAsksAndMapsToAFileGrant(t *testing.T) {
	r := runMuseFixture(t, museRunSpec{scenario: "write-inside", decide: allow})
	if r.err != nil {
		t.Fatal(r.err)
	}
	if r.count("confirm") != 1 {
		t.Fatalf("cards=%d", r.count("confirm"))
	}
	var card ChatEvent
	for _, e := range r.events {
		if e.Event == "confirm" {
			card = e
		}
	}
	if card.Tool != "Edit" || !strings.HasSuffix(card.FilePath, "effect.txt") {
		t.Fatalf("card = %+v", card)
	}
	if !r.effect() {
		t.Fatal("approved write did not happen")
	}
}

func TestMuseUnknownAndRiskyKindsNeverAutoApprove(t *testing.T) {
	for _, scenario := range []string{"kind-unknown", "kind-computer-use"} {
		t.Run(scenario, func(t *testing.T) {
			r := runMuseFixture(t, museRunSpec{scenario: scenario, decide: allow})
			if r.err != nil {
				t.Fatal(r.err)
			}
			d := r.find("decided")
			if r.count("confirm") != 0 || len(d) != 1 || d[0]["choice"] != "deny-once" {
				t.Fatalf("cards=%d decide=%v", r.count("confirm"), d)
			}
		})
	}
	t.Run("network asks a human, once only", func(t *testing.T) {
		r := runMuseFixture(t, museRunSpec{scenario: "network", decide: func(ChatEvent) decisionLine {
			return decisionLine{Decision: "allow", Scope: "session"}
		}})
		if r.err != nil {
			t.Fatal(r.err)
		}
		d := r.find("decided")
		// No precise grant shape exists for a network host, so a standing
		// scope is refused and the request is denied.
		if r.count("confirm") != 1 || len(d) != 1 || d[0]["choice"] != "deny-once" {
			t.Fatalf("cards=%d decide=%v", r.count("confirm"), d)
		}
	})
}

func TestMusePlanModeIsReadOnlyEnforcedByCommandem(t *testing.T) {
	// A watching human who would say "allow": plan must still deny, on Commandem's own rule.
	plan := func(o *ChatOpts) { o.Mode = "plan" }
	for _, scenario := range []string{"plan-shell", "write-inside", "network", "read-outside", "kind-unknown"} {
		t.Run(scenario, func(t *testing.T) {
			r := runMuseFixture(t, museRunSpec{scenario: scenario, opts: plan, decide: allow})
			if r.err != nil {
				t.Fatal(r.err)
			}
			d := r.find("decided")
			if r.count("confirm") != 0 || len(d) != 1 || d[0]["choice"] != "deny-once" {
				t.Fatalf("plan must deny with no card: cards=%d decide=%v", r.count("confirm"), d)
			}
			if r.effect() {
				t.Fatal("plan mode wrote a file")
			}
		})
	}
	t.Run("in-project read is allowed", func(t *testing.T) {
		r := runMuseFixture(t, museRunSpec{scenario: "read-inside", opts: plan})
		if r.err != nil {
			t.Fatal(r.err)
		}
		d := r.find("decided")
		if r.count("confirm") != 0 || len(d) != 1 || d[0]["choice"] != "allow-once" {
			t.Fatalf("decide=%v", d)
		}
	})
}

func TestMuseResumeUsesTheDurableSessionAndSelectsTheMode(t *testing.T) {
	r := runMuseFixture(t, museRunSpec{scenario: "resume", resume: "019a0000-0000-7000-8000-0000000000bb"})
	if r.err != nil {
		t.Fatal(r.err)
	}
	m := r.methods()
	if m["session/resume"] != 1 || m["session/start"] != 0 {
		t.Fatalf("methods %v", m)
	}
	res := r.find("resume")
	if len(res) != 1 || res[0]["excludeItems"] != true {
		t.Fatalf("resume: %v", res)
	}
	set := r.find("set-mode")
	if len(set) != 1 || set[0]["mode"] != "promptUnmatched" {
		t.Fatalf("a resumed session must be moved to the asking mode: %v", set)
	}
	if r.sid != "019a0000-0000-7000-8000-0000000000bb" {
		t.Fatalf("session = %q", r.sid)
	}
}

func TestMuseResumeRefusals(t *testing.T) {
	cases := []struct{ scenario, want string }{
		{"wrong-workspace", "different project directory"},
		{"resume-other-id", "different session than requested"},
		{"ephemeral", "not persisting sessions"},
	}
	for _, tc := range cases {
		t.Run(tc.scenario, func(t *testing.T) {
			r := runMuseFixture(t, museRunSpec{scenario: tc.scenario, resume: "019a0000-0000-7000-8000-0000000000bb"})
			if r.err == nil || !strings.Contains(r.err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", r.err, tc.want)
			}
			if r.methods()["turn/start"] != 0 {
				t.Fatal("a refused resume started a turn")
			}
		})
	}
	t.Run("mode that is not applied is never tolerated", func(t *testing.T) {
		r := runMuseFixture(t, museRunSpec{scenario: "mode-ignored", resume: "019a0000-0000-7000-8000-0000000000bb"})
		if r.err == nil || !strings.Contains(r.err.Error(), "did not apply") || r.methods()["turn/start"] != 0 {
			t.Fatalf("err=%v methods=%v", r.err, r.methods())
		}
	})
}

func TestMuseHostPostureIsVerifiedBeforeAnySession(t *testing.T) {
	for scenario, want := range map[string]string{"sandbox-unavailable": "sandbox", "schema-version": "unsupported MSP schema"} {
		t.Run(scenario, func(t *testing.T) {
			r := runMuseFixture(t, museRunSpec{scenario: scenario})
			if r.err == nil || !strings.Contains(r.err.Error(), want) {
				t.Fatalf("err = %v, want %q", r.err, want)
			}
			if m := r.methods(); m["session/start"] != 0 || m["turn/start"] != 0 {
				t.Fatalf("a refused host reached a session: %v", m)
			}
		})
	}
}

func TestMuseSettledElsewhereIsDisclosed(t *testing.T) {
	r := runMuseFixture(t, museRunSpec{scenario: "judge-settled"})
	if r.err != nil {
		t.Fatal(r.err)
	}
	if !strings.Contains(r.notices(), "llmJudge") || !strings.Contains(r.notices(), "did not evaluate") {
		t.Fatalf("a judge-settled call must be disclosed: %q", r.notices())
	}
}

func TestMuseUnsupportedServerRequestsGrantNothing(t *testing.T) {
	r := runMuseFixture(t, museRunSpec{scenario: "user-input"})
	if r.err != nil {
		t.Fatal(r.err)
	}
	answered := r.find("user-input-answered")
	if len(answered) != 1 || answered[0]["error"] != true {
		t.Fatalf("userInput/request must be answered with an error: %v", answered)
	}
}

func TestMuseFailuresNeverLeakProviderText(t *testing.T) {
	r := runMuseFixture(t, museRunSpec{scenario: "auth-required"})
	if r.err == nil || !strings.Contains(r.err.Error(), "sign-in is required") || !strings.Contains(r.err.Error(), "--agent muse --sign-in") {
		t.Fatalf("err = %v", r.err)
	}
	r = runMuseFixture(t, museRunSpec{scenario: "model-error"})
	if r.err == nil || !strings.Contains(r.err.Error(), "modelError") {
		t.Fatalf("err = %v", r.err)
	}
	r = runMuseFixture(t, museRunSpec{scenario: "disconnect"})
	if r.err == nil || r.count("result") != 0 {
		t.Fatalf("disconnect accepted: %v", r.err)
	}
}

func TestMuseCancelInterruptsAndDoesNotOverclaim(t *testing.T) {
	r := runMuseFixture(t, museRunSpec{scenario: "hold", cancel: func(e ChatEvent) bool { return e.Event == "delta" }})
	if !errors.Is(r.err, context.Canceled) || !strings.Contains(r.err.Error(), "acknowledgement unverified") {
		t.Fatalf("err = %v", r.err)
	}
	if r.count("result") != 0 {
		t.Fatal("cancelled turn reported a result")
	}
}

func TestMuseAdmissionRefusals(t *testing.T) {
	dir := t.TempDir()
	base := func() ChatOpts {
		return ChatOpts{Project: "p", WorkingDir: dir, InteractiveApproval: true, approvalDecisions: make(chan decisionLine), Autonomy: AutonomyStandard}
	}
	if err := museAdmission(base(), ""); err != nil {
		t.Fatalf("baseline refused: %v", err)
	}
	cases := []struct {
		name string
		mut  func(*ChatOpts)
		want string
	}{
		{"unattended", func(o *ChatOpts) { o.Unattended = true }, "no unattended binding"},
		{"bypass", func(o *ChatOpts) { o.Mode = "bypassPermissions" }, "default or plan only"},
		{"accept edits", func(o *ChatOpts) { o.Mode = "acceptEdits" }, "default or plan only"},
		{"autonomy", func(o *ChatOpts) { o.Autonomy = AutonomyFull }, "overrides"},
		{"elevated", func(o *ChatOpts) { o.AllowElevated = true }, "overrides"},
		{"override", func(o *ChatOpts) { o.AllowOverride = true }, "overrides"},
		{"incognito", func(o *ChatOpts) { o.Incognito = true }, "private retention"},
		{"privacy mode", func(o *ChatOpts) { o.PrivacyMode = "strict" }, "private retention"},
		{"account", func(o *ChatOpts) { o.Account = "work" }, "named account profiles"},
		{"agent home", func(o *ChatOpts) { o.AgentHome = "/x" }, "named account profiles"},
		{"effort", func(o *ChatOpts) { o.Effort = "high" }, "effort"},
		{"model shape", func(o *ChatOpts) { o.Model = "x; rm -rf /" }, "unsupported shape"},
		{"fork", func(o *ChatOpts) { o.Fork = true; o.ResumeID = "x" }, "forking"},
		{"latest", func(o *ChatOpts) { o.ResumeID = ResumeLatest }, "latest"},
		{"unwatched default", func(o *ChatOpts) { o.InteractiveApproval = false }, "watching approval client"},
		{"no decisions channel", func(o *ChatOpts) { o.approvalDecisions = nil }, "watching approval client"},
		{"relative dir", func(o *ChatOpts) { o.WorkingDir = "relative" }, "absolute working directory"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := base()
			tc.mut(&o)
			err := museAdmission(o, "")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
	t.Run("agent-run marker", func(t *testing.T) {
		t.Setenv("COMMANDEM_AGENT_RUN", "1")
		if err := museAdmission(base(), ""); err == nil {
			t.Fatal("an agent-run child was admitted")
		}
	})
	t.Run("plan needs no approval channel", func(t *testing.T) {
		o := base()
		o.Mode, o.InteractiveApproval, o.approvalDecisions = "plan", false, nil
		if err := museAdmission(o, ""); err != nil {
			t.Fatal(err)
		}
	})
}

func TestMuseRefusalSpawnsNoProcess(t *testing.T) {
	r := runMuseFixture(t, museRunSpec{scenario: "reply", opts: func(o *ChatOpts) { o.Mode = "bypassPermissions" }})
	if r.err == nil || len(r.records) != 0 {
		t.Fatalf("refused turn reached the fake: err=%v records=%d", r.err, len(r.records))
	}
}

func TestMuseMissingBinaryIsActionable(t *testing.T) {
	t.Setenv("COMMANDEM_MUSE_BIN", filepath.Join(t.TempDir(), "absent"))
	_, err := runMuseApprovalTurn(t.Context(), ChatOpts{Project: "p", WorkingDir: t.TempDir(), InteractiveApproval: true, approvalDecisions: make(chan decisionLine), Autonomy: AutonomyStandard}, "", "x", func(ChatEvent) {})
	if err == nil || !strings.Contains(err.Error(), "COMMANDEM_MUSE_BIN") {
		t.Fatalf("err = %v", err)
	}
}

func TestMuseCommandIDIsUUIDv7(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		id := museCommandID()
		if !museUUIDv7.MatchString(id) || seen[id] {
			t.Fatalf("bad or repeated command id %q", id)
		}
		seen[id] = true
	}
}

func TestMuseAgentIsRegisteredForChat(t *testing.T) {
	agent, ok := LookupTurnAgent("MUSE")
	if !ok || agent.Name() != "muse" {
		t.Fatal("muse not routed")
	}
	if MuseApprovalEnabled(ChatOpts{InteractiveApproval: true, Mode: "plan"}) {
		t.Fatal("plan mode must not advertise approvals")
	}
	if !MuseApprovalEnabled(ChatOpts{InteractiveApproval: true}) || MuseApprovalEnabled(ChatOpts{}) || MuseApprovalEnabled(ChatOpts{InteractiveApproval: true, Unattended: true}) {
		t.Fatal("approval capability prediction wrong")
	}
}

func TestMuseDefaultModeReadsAskAHuman(t *testing.T) {
	r := runMuseFixture(t, museRunSpec{scenario: "read-outside"})
	if r.err != nil {
		t.Fatal(r.err)
	}
	d := r.find("decided")
	if r.count("confirm") != 1 || len(d) != 1 || d[0]["choice"] != "deny-once" {
		t.Fatalf("an out-of-project read must reach the human in default mode: cards=%d decide=%v", r.count("confirm"), d)
	}
}

// TestMuseShellGateMatchesGeminiACPOnTheParityCorpus is why "muse" shares the
// gemini-acp column of the guardrail-parity matrix: not by assumption, but
// because museClassify's shell path reaches the same sharedDenied decision as
// the ACP engine's acpActions path on every corpus command. The mutation
// control proves the comparison can fail.
func TestMuseShellGateMatchesGeminiACPOnTheParityCorpus(t *testing.T) {
	root := guardparitySetupRoot(t)
	museBlocked := func(cmd string) bool {
		v := museClassify(root, "default", museApproval{Subject: museSubject{Kind: "shell", Command: cmd}})
		return len(v.actions) > 0 && sharedDenied(root, v.actions)
	}
	blocked := 0
	for _, c := range guardparityCorpus {
		want := guardparityBlocked("gemini-acp", root, c.AgentCommand)
		if got := museBlocked(c.AgentCommand); got != want {
			t.Errorf("%s %q: muse blocked=%v, gemini-acp blocked=%v", c.Technique, c.AgentCommand, got, want)
		}
		if want {
			blocked++
		}
	}
	if blocked == 0 {
		t.Fatal("corpus blocked nothing; the equivalence would be vacuous")
	}
	// Control: a muse gate that ignores policy would disagree on a blocked case.
	if neverBlocks := func(string) bool { return false }; neverBlocks("touch denied-marker") == guardparityBlocked("gemini-acp", root, "touch denied-marker") {
		t.Fatal("control failed: the comparison cannot tell a broken gate from a working one")
	}
}

// A cancelled turn is reported as cancelled even when the killed child's EOF is
// selected before ctx.Done(): the select can see either first, so the order is
// forced here through the helper the EOF branch uses.
func TestMuseEOFAfterCancelIsReportedAsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	readErr := make(chan error, 1)
	readErr <- io.EOF
	err := museEOFError(ctx, readErr)
	if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "acknowledgement unverified") {
		t.Fatalf("EOF after a cancel must read cancelled, got %v", err)
	}
	live := make(chan error, 1)
	live <- io.EOF
	if err := museEOFError(context.Background(), live); errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "disconnected") {
		t.Fatalf("an EOF with a live context is a disconnect, got %v", err)
	}
}

func TestMuseFullWatchedPermissions(t *testing.T) {
	for _, tc := range []struct {
		name   string
		choice string
		cards  int
		floor  bool
	}{
		{"ordinary", "allow-once", 0, false},
		{"quoted-grep", "allow-once", 0, false},
		{"deny", "deny-once", 0, false},
		{"ask", "deny-once", 1, false},
		{"floor", "deny-once", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := runMuseFixture(t, museRunSpec{scenario: "full-" + tc.name, opts: func(o *ChatOpts) {
				o.Mode, o.Autonomy = "bypassPermissions", AutonomyFull
				if tc.name == "deny" || tc.name == "ask" {
					manifest := "[policy]\n" + tc.name + " = [\"git status\"]\n"
					if err := os.WriteFile(filepath.Join(o.WorkingDir, "commandem.toml"), []byte(manifest), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}})
			if r.err != nil {
				t.Fatal(r.err)
			}
			if modes := r.find("prompt-consumed"); len(modes) != 1 || modes[0]["mode"] != "promptUnmatched" {
				t.Fatalf("Full must keep the watched provider posture: %v", modes)
			}
			if choices := r.find("decided"); len(choices) != 1 || choices[0]["choice"] != tc.choice {
				t.Fatalf("peer decisions = %v, want %s", choices, tc.choice)
			}
			if cards := r.count("confirm"); cards != tc.cards {
				t.Fatalf("cards = %d, want %d", cards, tc.cards)
			}
			for _, ev := range r.events {
				if ev.Event == "confirm" && ev.Floor != tc.floor {
					t.Fatalf("floor = %v, want %v", ev.Floor, tc.floor)
				}
			}
		})
	}
}

// A cancelled turn keeps reading after turn/interrupt until Muse publishes the
// turn's cancelled terminal, so the cancellation is reported as acknowledged.
func TestMuseCancelWaitsForALateAcknowledgement(t *testing.T) {
	r := runMuseFixture(t, museRunSpec{scenario: "late-ack", cancel: func(e ChatEvent) bool { return e.Event == "delta" }})
	if !errors.Is(r.err, context.Canceled) || strings.Contains(r.err.Error(), "unverified") {
		t.Fatalf("a terminal that arrives 1.5s after the interrupt must be acknowledged: err = %v", r.err)
	}
	if r.methods()["turn/interrupt"] != 1 || r.count("result") != 0 {
		t.Fatalf("methods=%v results=%d", r.methods(), r.count("result"))
	}
}

// Muse never acknowledges: the wait is bounded and the old, honest wording stays.
func TestMuseCancelWithNoAcknowledgementIsBounded(t *testing.T) {
	old := museInterruptWait
	museInterruptWait = time.Second
	t.Cleanup(func() { museInterruptWait = old })
	start := time.Now()
	r := runMuseFixture(t, museRunSpec{scenario: "never-ack", cancel: func(e ChatEvent) bool { return e.Event == "delta" }})
	if !errors.Is(r.err, context.Canceled) || !strings.Contains(r.err.Error(), "acknowledgement unverified") {
		t.Fatalf("err = %v", r.err)
	}
	if took := time.Since(start); took > 6*time.Second {
		t.Fatalf("the interrupt wait must be bounded (1s configured), took %v", took)
	}
}

// A judge review notice carries no choices: it is observed and disclosed, never
// answered with a deny, and the turn continues to its result.
func TestMuseJudgeReviewNoticeWithNoChoicesIsObservedNotDenied(t *testing.T) {
	r := runMuseFixture(t, museRunSpec{scenario: "judge-review"})
	if r.err != nil {
		t.Fatalf("a judge review notice must not end the turn: %v", r.err)
	}
	if r.methods()["approval/decide"] != 0 || r.count("confirm") != 0 {
		t.Fatalf("Commandem must not answer or card a request it cannot answer: methods=%v", r.methods())
	}
	if !strings.Contains(r.notices(), "llmJudge") || !strings.Contains(r.notices(), "reviewing") {
		t.Fatalf("the review and its settlement must be disclosed: %q", r.notices())
	}
	if r.count("result") != 1 {
		t.Fatalf("turn did not finish: results=%d", r.count("result"))
	}
}

// A normal request with once-scoped choices still goes to the card and is
// decided exactly as before.
func TestMuseRequestWithChoicesStillGoesToTheCard(t *testing.T) {
	r := runMuseFixture(t, museRunSpec{scenario: "write-inside", decide: allow})
	if r.err != nil {
		t.Fatal(r.err)
	}
	if r.count("confirm") != 1 || r.methods()["approval/decide"] != 1 {
		t.Fatalf("a request with choices must still be carded and decided: confirms=%d methods=%v", r.count("confirm"), r.methods())
	}
}

func TestMuseDisclosesMutatingToolWithoutApproval(t *testing.T) {
	for _, tc := range []struct {
		scenario, tool string
	}{
		{"unasked-write", "write_file"},
		{"unasked-shell", "shell"},
		{"unasked-edit", "apply_patch"},
		{"unasked-noname", "an unnamed tool"},
	} {
		t.Run(tc.tool, func(t *testing.T) {
			r := runMuseFixture(t, museRunSpec{scenario: tc.scenario})
			if r.err != nil || !r.effect() || r.count("confirm") != 0 || r.methods()["approval/decide"] != 0 {
				t.Fatalf("fake did not reproduce a completed effect without approval: err=%v, effect=%v, cards=%d, decisions=%d",
					r.err, r.effect(), r.count("confirm"), r.methods()["approval/decide"])
			}
			want := "Muse ran " + tc.tool + " without asking Commandem"
			if got := strings.Count(r.notices(), want); got != 1 {
				t.Errorf("wanted one %q notice; got %d in %q", want, got, r.notices())
			}
		})
	}
}

func TestMuseSilentReadAndRejectedWriteDoNotClaimExecution(t *testing.T) {
	read := runMuseFixture(t, museRunSpec{scenario: "unasked-read"})
	if read.err != nil || read.count("tool_result") != 1 || strings.Contains(read.notices(), "without asking Commandem") {
		t.Fatalf("unexpected read result: err=%v, results=%d, notices=%q", read.err, read.count("tool_result"), read.notices())
	}
	plan := runMuseFixture(t, museRunSpec{
		scenario: "unasked-write",
		opts:     func(o *ChatOpts) { o.Mode = "plan" },
	})
	consumed := plan.find("prompt-consumed")
	if plan.err != nil || plan.effect() || plan.count("confirm") != 0 ||
		len(consumed) != 1 || consumed[0]["mode"] != "denyUnmatched" ||
		strings.Contains(plan.notices(), "without asking Commandem") {
		t.Fatalf("unexpected plan result: err=%v, effect=%v, cards=%d, consumed=%v, notices=%q",
			plan.err, plan.effect(), plan.count("confirm"), consumed, plan.notices())
	}
}

func TestMuseNotificationWithChoicesCardsTheWrite(t *testing.T) {
	r := runMuseFixture(t, museRunSpec{
		scenario: "fold-only-write",
		resume:   "019a0000-0000-7000-8000-0000000000bb",
		decide:   allow,
	})
	mode := r.find("set-mode")
	decisions := r.find("decided")
	if r.err != nil || !r.effect() || r.count("confirm") != 1 || len(decisions) != 1 ||
		decisions[0]["choice"] != "allow-once" || decisions[0]["receipt_first"] != false ||
		len(mode) != 1 || mode[0]["mode"] != "promptUnmatched" {
		t.Fatalf("resumed onRequest peer must switch modes and decide the notification: err=%v, effect=%v, cards=%d, modes=%v, decisions=%v",
			r.err, r.effect(), r.count("confirm"), mode, decisions)
	}
	if strings.Contains(r.notices(), "without asking Commandem") {
		t.Fatalf("a carded write must not be reported as unasked: %q", r.notices())
	}
}

// KI-035: in Ask mode Muse can settle a write inside the workspace by its own
// rules and never send approval/requested, so no card is possible. The spawn
// must say so, once, and plan (writes disabled) must not.
func TestMuseAskDisclosesUncardedWritesAtSpawn(t *testing.T) {
	const want = "Meta Muse can approve file writes inside the project by its own rules in Ask mode"
	ask := runMuseFixture(t, museRunSpec{scenario: "unasked-read"})
	if ask.err != nil || strings.Count(ask.notices(), want) != 1 {
		t.Fatalf("Ask spawn disclosure: err=%v want one %q in %q", ask.err, want, ask.notices())
	}
	plan := runMuseFixture(t, museRunSpec{scenario: "unasked-read", opts: func(o *ChatOpts) { o.Mode = "plan" }})
	if plan.err != nil || strings.Contains(plan.notices(), want) {
		t.Fatalf("plan must not carry the Ask disclosure: err=%v notices=%q", plan.err, plan.notices())
	}
}
