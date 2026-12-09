package agents

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/mcpelicitation"
	"github.com/CommandemAI/commandem/internal/support"
)

type promptProvenanceWire struct {
	Source string `json:"approval_source"`
	Reason string `json:"approval_reason"`
}

func checkPublishedApprovalProvenance(t *testing.T, card ChatEvent, source, wantReason, wantPreview, forbidden string) {
	t.Helper()
	var wire promptProvenanceWire
	cardData, err := json.Marshal(card)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(cardData, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Source != source || !strings.Contains(wire.Reason, wantReason) ||
		(forbidden != "" && strings.Contains(wire.Reason, forbidden)) {
		t.Errorf("confirm provenance did not provide source %q and a matching redacted reason", source)
	}
	entry, ok, err := approvals.Get(card.ConfirmID)
	if err != nil || !ok {
		t.Fatalf("get pending approval: present=%t error=%v", ok, err)
	}
	entryData, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	var mirrored promptProvenanceWire
	if err := json.Unmarshal(entryData, &mirrored); err != nil {
		t.Fatal(err)
	}
	if mirrored != wire || mirrored.Source == "" {
		t.Errorf("inbox provenance = %+v, confirm = %+v", mirrored, wire)
	}

	// Read before answering. A decision-only audit misses every outstanding
	// card, including one whose proxy dies while waiting.
	journal, err := os.Open(support.Path("policy_audit.jsonl"))
	if err != nil {
		t.Errorf("pending card has no audit evidence: %v", err)
		return
	}
	defer journal.Close()
	seen := 0
	scanner := bufio.NewScanner(journal)
	for scanner.Scan() {
		if forbidden != "" && strings.Contains(scanner.Text(), forbidden) {
			t.Error("planted secret was emitted into the approval audit")
		}
		var row struct {
			promptProvenanceWire
			ID       string `json:"id"`
			Stage    string `json:"stage"`
			Decision string `json:"decision"`
			Preview  string `json:"preview"`
			Tool     string `json:"tool"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
			t.Fatal(err)
		}
		if row.ID != card.ConfirmID || row.Stage != "presented" {
			continue
		}
		seen++
		if row.promptProvenanceWire != wire || row.Decision != "pending" ||
			row.Tool != card.Tool || !strings.Contains(row.Preview, wantPreview) {
			t.Errorf("pending audit provenance = %+v", row)
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if seen != 1 {
		t.Errorf("found %d presented audit rows for %q, want one", seen, card.ConfirmID)
	}
}

func TestApprovalProvenancePublishedBeforeClaudeDecision(t *testing.T) {
	secret := "ghp" + "_" + strings.Repeat("a1B2c3", 6)
	for _, tc := range []struct {
		name, command, ask, source, reason, preview, secret string
		tier                                                AutonomyTier
		floor                                               bool
	}{
		{"owner-rule", "make release " + secret, "make release " + secret, "gate", "make release", "make release", secret, AutonomyGuarded, false},
		{"outward", "git push", "", "gate", "outward", "git push", "", AutonomyGuarded, false},
		{"floor", "ssh fixture.invalid uptime", "", "override", "hard guardrail", "ssh fixture.invalid uptime", "", AutonomyStandard, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := ""
			if tc.ask != "" {
				project = "ask = [" + strconv.Quote(tc.ask) + "]"
			}
			f := newOwnerRuleGateFixture(t, "# empty owner policy", project, tc.tier, false)
			f.gate.allowOverride = tc.floor
			conn := dialHook(t, f.gate, fmt.Sprintf(`{"tool_name":"Bash","tool_input":{"command":%q},"tool_use_id":"fixture-card"}`, tc.command))
			defer conn.Close()
			card := waitConfirm(t, f.events)
			if card.ToolInput != tc.command {
				t.Fatal("live preview changed")
			}
			checkPublishedApprovalProvenance(t, card, tc.source, tc.reason, tc.preview, tc.secret)
			f.gate.resolve(card.ConfirmID, "deny", "", "", "")
			if d := readDecision(t, conn); d.Decision != "deny" {
				t.Fatal("approval provenance changed the decision")
			}
		})
	}
}

func TestApprovalProvenancePublishedForAntigravityGateControl(t *testing.T) {
	// Default (Ask) mode: Full denies this call without a card (owner rule
	// 2026-12-09), so the card and its provenance are measured in Default.
	g, decisions, events := newTestAntigravityGate(t, "default")
	command := "git -C " + strconv.Quote(g.workingDir) + " -c core.hooksPath=x commit -m fixture"
	// Submit the actual classified tool request only. No command is executed.
	forward, _ := targetDraftForward(t, g, "run_command", map[string]any{"CommandLine": command})
	conn := dialAntigravityHook(t, g, string(forward))
	defer conn.Close()
	card := waitConfirm(t, events)
	checkPublishedApprovalProvenance(t, card, "gate", "protected gate", "git -C", "")
	decisions <- decisionLine{ConfirmID: card.ConfirmID, Decision: "deny"}
	if d := readAntigravityDecision(t, conn); d.Decision != "deny" {
		t.Fatal("approval provenance changed the decision")
	}
	if _, err := io.Copy(io.Discard, conn); err != nil {
		t.Fatalf("gate has not finished writing terminal evidence: %v", err)
	}
}

// Full mode denies the same protected-gate call with no card (owner rule
// 2026-12-09); the audit row for that deny names the built-in check as cause.
func TestApprovalProvenanceAntigravityGateControlFullDeny(t *testing.T) {
	f := newAGYFullPolicyFixture(t, "bypassPermissions", "")
	command := "git -C " + strconv.Quote(f.gate.workingDir) + " -c core.hooksPath=x commit -m fixture"
	r := f.callRaw(t, command, "deny")
	if len(r.confirms) != 0 || r.reply.Decision != "deny" || !strings.Contains(r.reply.Reason, "protected path") {
		t.Fatalf("Full did not deny without a card: reply=%+v cards=%d", r.reply, len(r.confirms))
	}
	interactionevents.FlushApprovalJournal()
	data, err := os.ReadFile(support.Path("policy_audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, line := range strings.Split(string(data), "\n") {
		var row struct {
			Decision string `json:"decision"`
			Cause    string `json:"cause"`
			Reason   string `json:"reason"`
			Preview  string `json:"preview"`
		}
		if json.Unmarshal([]byte(line), &row) != nil || !strings.Contains(row.Preview, "core.hooksPath=x") {
			continue
		}
		found = true
		if row.Decision != "deny" || row.Cause != CauseBuiltinCheck || !strings.Contains(row.Reason, "protected path") {
			t.Errorf("deny provenance = %+v, want deny by %s naming the protected path", row, CauseBuiltinCheck)
		}
	}
	if !found {
		t.Error("the Full deny left no audit row")
	}
}

func TestApprovalProvenanceDoesNotPresentForReadOnlyAntigravityGit(t *testing.T) {
	g, _, events := newTestAntigravityGate(t, "bypassPermissions", time.Second)
	command := "git -C " + strconv.Quote(g.workingDir) + " show HEAD"
	forward, _ := targetDraftForward(t, g, "run_command", map[string]any{"CommandLine": command})
	conn := dialAntigravityHook(t, g, string(forward))
	defer conn.Close()

	if d := readAntigravityDecision(t, conn); d.Decision != "allow" {
		t.Fatalf("read-only git must pass without approval, got %q", d.Decision)
	}
	if _, err := io.Copy(io.Discard, conn); err != nil {
		t.Fatalf("gate has not finished: %v", err)
	}
	for len(events) > 0 {
		if event := <-events; event.Event == "confirm" {
			t.Fatalf("read-only git produced a confirmation: %+v", event)
		}
	}
}

// The generic engine publication path should cover both tool and typed MCP
// cards. The fake emits the wire shape without running a provider or a tool.
type provenanceFixtureEngine struct{ fakeAgent }

func (*provenanceFixtureEngine) MapEvent(line []byte, now time.Time) ([]ChatEvent, string) {
	switch string(line) {
	case "MSG":
		return []ChatEvent{
			{Event: "confirm", ConfirmID: "engine-tool", Tool: "Bash", ToolInput: "echo synthetic",
				PolicyAsk: true, PolicyAskNote: "untrusted flag with no policy basis"},
			{Event: "confirm", ConfirmID: "engine-policy", Tool: "Bash", ToolInput: "make release",
				approvalPolicyCause: CauseAskRule, approvalPolicyNote: "make release"},
			{Event: "confirm", ConfirmID: "engine-form", Tool: "MCP", Elicitation: &mcpelicitation.Request{Mode: "form"}},
		}, "fixture-session"
	case "DONE":
		return []ChatEvent{{Event: "result"}}, ""
	}
	return nil, ""
}

func TestApprovalProvenancePublishedForEngineAndMCP(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	var out strings.Builder
	if err := ChatViaAgent(t.Context(), &provenanceFixtureEngine{}, ChatOpts{
		Project: "fixture", WorkingDir: t.TempDir(),
	}, strings.NewReader("{\"text\":\"test\"}\n"), &out); err != nil {
		t.Fatal(err)
	}
	cards := map[string]promptProvenanceWire{}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var event struct {
			promptProvenanceWire
			Event string `json:"event"`
			ID    string `json:"confirm_id"`
		}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatal(err)
		}
		if event.Event == "confirm" {
			cards[event.ID] = event.promptProvenanceWire
		}
	}
	if len(cards) != 3 || cards["engine-tool"].Source != "engine" || cards["engine-form"].Source != "engine" ||
		cards["engine-policy"].Source != "gate" || !strings.Contains(cards["engine-policy"].Reason, "make release") ||
		strings.Contains(cards["engine-tool"].Reason, "untrusted flag") || !strings.Contains(cards["engine-form"].Reason, "tool form") {
		t.Errorf("missing engine provenance on live confirmations: %+v", cards)
	}
	raw, err := os.ReadFile(support.Path("policy_audit.jsonl"))
	if err != nil {
		t.Fatalf("missing audit for engine confirms: %v", err)
	}
	for _, id := range []string{"engine-tool", "engine-form", "engine-policy"} {
		if n := strings.Count(string(raw), `"id":"`+id+`"`); n != 1 {
			t.Errorf("presented audit rows for %s = %d, want 1", id, n)
		}
	}
}

// A presented card's journal row carries its reason in the reason column, not
// only in approval_reason (2026-12-08: every ask row read as unexplained).
func TestPresentedApprovalRowRecordsReason(t *testing.T) {
	state := t.TempDir()
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	card := approvalCard(ChatEvent{ConfirmID: "c1", Tool: "Bash"}, approvalSourceGate, "protected entry approval:wipe")
	journalPresentedApproval(card, journalRow{Project: "p", Kind: "ask", Preview: "x"})
	b, err := os.ReadFile(filepath.Join(state, "policy_audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"reason":"protected entry approval:wipe"`) {
		t.Fatalf("ASK_ROW_REASON_EMPTY: %s", b)
	}
}
