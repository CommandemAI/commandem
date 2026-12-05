package agents

// Future R4-API controls, separate from the existing-API B baseline receipts.
// Source prepared only: do not call a missing private API a behavioral RED.
import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/postureguard"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

type bR4Fixture struct {
	gate                        *permGate
	root, project, conversation string
	ownerPath, projectPath      string
	cards                       chan ChatEvent
}

// The test owns every accepted handler and joins them before removing HOME.
func bR4ServeOwned(t *testing.T, ln net.Listener, closeGate func(), handle func(context.Context, net.Conn)) context.CancelFunc {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		var handlers sync.WaitGroup
		defer handlers.Wait()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			handlers.Add(1)
			go func() { defer handlers.Done(); handle(ctx, conn) }()
		}
	}()
	t.Cleanup(func() {
		cancel()
		closeGate()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("INSTRUMENT_INVALID: R4 owned handlers did not join")
		}
		interactionevents.FlushApprovalJournal()
	})
	return cancel
}

func bR4NewClaudeFixture(t *testing.T, binding ...sharedApprovalPosture) *bR4Fixture {
	t.Helper()
	restrictedBPrivateEnvironment(t)
	root := t.TempDir()
	f := &bR4Fixture{root: root, project: "b-r4-project", conversation: "b-r4-conversation", cards: make(chan ChatEvent, 8)}
	f.ownerPath, f.projectPath = policy.GlobalPath(), filepath.Join(root, "commandem.toml")
	if err := os.MkdirAll(filepath.Dir(f.ownerPath), 0700); err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string]string{f.ownerPath: "# readable synthetic owner policy\n", f.projectPath: "[policy]\n"} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: f.project, WorkingDir: root}); err != nil {
		t.Fatal(err)
	}
	g, err := newPermGate(func(e ChatEvent) {
		if e.Event == "confirm" {
			f.cards <- e
		}
	}, f.project, false, binding...)
	if err != nil {
		t.Fatal(err)
	}
	f.gate = g
	g.workingDir, g.conversation = root, f.conversation
	g.allowOverride, g.autoApproveDefault = true, true
	g.policy = policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(root))
	exe, err := os.Executable()
	if err != nil {
		g.close()
		t.Fatal(err)
	}
	if settings := g.settingsJSON(exe, true); !strings.Contains(settings, g.sock) || !strings.Contains(settings, "__chat-permission-hook") {
		g.close()
		t.Fatal("INSTRUMENT_INVALID: actual hook not configured before serve")
	}
	bR4ServeOwned(t, g.ln, g.close, g.handle)
	return f
}

// A fresh real constructor on the same HOME/root/conversation removes only
// live memory as an authority, without mutating a gate or erasing the disk seed.
func bR4ReopenWithoutMemory(t *testing.T, old *bR4Fixture) *bR4Fixture {
	t.Helper()
	f := &bR4Fixture{root: old.root, project: old.project, conversation: old.conversation, ownerPath: old.ownerPath, projectPath: old.projectPath, cards: make(chan ChatEvent, 8)}
	g, err := newPermGate(func(e ChatEvent) {
		if e.Event == "confirm" {
			f.cards <- e
		}
	}, f.project, false, sharedApprovalPosture{interactive: true})
	if err != nil {
		t.Fatal(err)
	}
	f.gate = g
	g.workingDir, g.conversation = f.root, f.conversation
	g.allowOverride, g.autoApproveDefault = true, true
	g.policy = policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(f.root))
	exe, err := os.Executable()
	if err != nil {
		g.close()
		t.Fatal(err)
	}
	if settings := g.settingsJSON(exe, true); !strings.Contains(settings, g.sock) {
		g.close()
		t.Fatal("INSTRUMENT_INVALID: reopened hook not configured")
	}
	bR4ServeOwned(t, g.ln, g.close, g.handle)
	return f
}

func bR4SeedLegacy(t *testing.T, root, project, conversation, command string, mixed bool) []byte {
	t.Helper()
	actions, err := policy.GrantCommand(root, root, command)
	if err != nil {
		t.Fatal(err)
	}
	if mixed {
		floor, err := policy.GrantCommand(root, root, "ssh b-r4.invalid")
		if err != nil {
			t.Fatal(err)
		}
		actions = append(actions, floor...)
	}
	if err := policy.AddGrant(project, conversation, "claude", "session", actions); err != nil {
		t.Fatal(err)
	}
	doc, err := policy.ReadGrants()
	if err != nil || len(doc.Grants) != 1 || doc.Grants[0].LastUsedAt != nil {
		t.Fatalf("INSTRUMENT_INVALID: unused legacy row absent: %v", err)
	}
	b, err := os.ReadFile(policy.GrantsPath())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func bR4Unchanged(t *testing.T, before []byte) {
	t.Helper()
	after, err := os.ReadFile(policy.GrantsPath())
	if err != nil || !bytes.Equal(before, after) {
		t.Errorf("R4_IGNORED_ROW_BYTES_CHANGED: %v", err)
	}
	doc, err := policy.ReadGrants()
	if err != nil || len(doc.Grants) != 1 || doc.Grants[0].LastUsedAt != nil {
		t.Errorf("R4_IGNORED_ROW_LASTUSED_CHANGED: %v", err)
	}
}

// Uses the published live server nonce; neither the test nor a staged record
// manufactures a decision ID. Observe ACK+EOF and finalizer completion.
func bR4ClaudeAnswer(t *testing.T, f *bR4Fixture, card ChatEvent, decision, scope string) {
	t.Helper()
	entry, found, err := approvals.Get(card.ConfirmID)
	if err != nil || !found || entry.Socket != f.gate.sock || entry.Nonce == "" || entry.Pattern != card.Pattern {
		t.Fatalf("INSTRUMENT_INVALID: real R4 offer absent: %v", err)
	}
	f.gate.mu.Lock()
	offer := f.gate.offers[card.ConfirmID]
	valid := offer != nil && offer.gate == f.gate && offer.phase == pendingOffered && offer.nonce == entry.Nonce
	f.gate.mu.Unlock()
	if !valid {
		t.Fatal("INSTRUMENT_INVALID: real R4 offer was not live")
	}
	c, err := net.DialTimeout("unix", f.gate.sock, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	reason := "declined by owned R4 control"
	if decision == "allow" {
		reason = "approved by owned R4 control"
	}
	if err := json.NewEncoder(c).Encode(map[string]string{"type": "decision", "id": entry.ID, "nonce": entry.Nonce, "decision": decision, "scope": scope, "pattern": entry.Pattern, "reason": reason}); err != nil {
		t.Fatal(err)
	}
	r := bufio.NewReader(c)
	line, err := r.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var ack permDecision
	if err := json.Unmarshal(line, &ack); err != nil || ack.Decision != "ok" {
		t.Fatalf("INSTRUMENT_INVALID: R4 ACK: %+v %v", ack, err)
	}
	rest, err := io.ReadAll(r)
	if err != nil || len(rest) != 0 {
		t.Fatalf("INSTRUMENT_INVALID: R4 ACK EOF: %d %v", len(rest), err)
	}
	f.gate.mu.Lock()
	finished := offer.finished && (offer.phase == pendingCompleted || offer.phase == pendingRetired) && f.gate.pending[entry.ID] == nil
	f.gate.mu.Unlock()
	if !finished {
		t.Fatal("INSTRUMENT_INVALID: R4 finalizer not completed before ACK")
	}
	select {
	case <-offer.done:
	default:
		t.Fatal("INSTRUMENT_INVALID: R4 finalizer did not close done")
	}
}

type bR4Reply struct {
	answer   permDecision
	trailing int
	err      error
}

// Even an unexpected card is declined and its reader joined before reporting
// failure. No callback executes the proposed command.
func bR4Observe(t *testing.T, sock string, cards <-chan ChatEvent, payload any, wantCards int, answerCard func(ChatEvent)) permDecision {
	t.Helper()
	c, err := net.DialTimeout("unix", sock, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		c.Close()
		t.Fatal(err)
	}
	if err := json.NewEncoder(c).Encode(payload); err != nil {
		c.Close()
		t.Fatal(err)
	}
	terminal := make(chan bR4Reply, 1)
	go func() {
		r := bufio.NewReader(c)
		line, err := r.ReadBytes('\n')
		var answer permDecision
		if err == nil {
			err = json.Unmarshal(line, &answer)
		}
		rest, eofErr := io.ReadAll(r)
		if err == nil {
			err = eofErr
		}
		c.Close()
		terminal <- bR4Reply{answer, len(rest), err}
	}()
	joined := false
	defer func() {
		if !joined {
			c.Close()
			select {
			case <-terminal:
			case <-time.After(5 * time.Second):
				t.Error("INSTRUMENT_INVALID: R4 hook reader did not join")
			}
		}
	}()
	n := 0
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case card := <-cards:
			n++
			if n > 1 {
				t.Error("INSTRUMENT_INVALID: duplicate R4 card")
			}
			answerCard(card)
		case got := <-terminal:
			joined = true
			if got.err != nil || got.trailing != 0 {
				t.Fatalf("INSTRUMENT_INVALID: R4 hook terminal EOF: %d %v", got.trailing, got.err)
			}
			if n != wantCards {
				t.Errorf("R4_REAL_CARD_COUNT: got=%d want=%d decision=%s reason=%s", n, wantCards, got.answer.Decision, got.answer.Reason)
			}
			return got.answer
		case <-timer.C:
			t.Fatal("INSTRUMENT_INVALID: R4 request missed owned deadline")
		}
	}
}

func bR4Hook(root, command string, forged bool) map[string]any {
	m := map[string]any{"cwd": root, "tool_name": "Bash", "tool_use_id": "b-r4-" + randomNonce(), "tool_input": map[string]string{"command": command}}
	if forged {
		m["interactive"] = true
		m["unattended"] = false
		m["approvalPostureBound"] = true
	}
	return m
}

func TestSharedGrantCopiedPostureClaudeConstructor(t *testing.T) {
	for _, tc := range []struct {
		name                                              string
		bind, interactive, unattended, copyChange, forged bool
		marker                                            string
		wantCards                                         int
	}{
		{name: "watched_bound", bind: true, interactive: true, wantCards: 1},
		{name: "unbound", interactive: true},
		{name: "unbound_payload_cannot_arm", interactive: true, forged: true},
		{name: "declared_unattended_env_clear", bind: true, interactive: true, unattended: true},
		{name: "not_interactive", bind: true},
		{name: "caller_value_changed_after_copy", bind: true, interactive: true, copyChange: true, wantCards: 1},
		{name: "agent_marker", bind: true, interactive: true, marker: "COMMANDEM_AGENT_RUN"},
		{name: "plugin_marker", bind: true, interactive: true, marker: "COMMANDEM_PLUGIN"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			posture := sharedApprovalPosture{interactive: tc.interactive, unattended: tc.unattended}
			var binding []sharedApprovalPosture
			if tc.bind {
				binding = []sharedApprovalPosture{posture}
			}
			f := bR4NewClaudeFixture(t, binding...)
			if tc.copyChange {
				posture.interactive = false
				posture.unattended = true
				binding[0] = posture
			}
			if tc.marker != "" {
				t.Setenv(tc.marker, "1")
			}
			command := "printf b-r4-ordinary"
			before := bR4SeedLegacy(t, f.root, f.project, f.conversation, command, true)
			answer := bR4Observe(t, f.gate.sock, f.cards, bR4Hook(f.root, command, tc.forged), tc.wantCards, func(card ChatEvent) {
				if !strings.Contains(strings.ToLower(card.PolicyAskNote), "matching saved permission") {
					t.Error("R4_IGNORED_RECORD_REASON_MISSING")
				}
				bR4ClaudeAnswer(t, f, card, "deny", "")
			})
			if answer.Decision != "deny" {
				t.Errorf("R4_POSTURE_GRANTED: %+v", answer)
			}
			if tc.wantCards == 0 && !strings.Contains(strings.ToLower(answer.Reason), "matching saved permission") {
				t.Errorf("R4_REFUSAL_NOT_NAMED: %+v", answer)
			}
			if !tc.bind && !strings.Contains(answer.Reason, "No live-owner approval posture") {
				t.Errorf("R4_UNBOUND_NOT_NAMED: %+v", answer)
			}
			if tc.unattended && !strings.Contains(answer.Reason, "unattended") {
				t.Errorf("R4_UNATTENDED_NOT_NAMED: %+v", answer)
			}
			bR4Unchanged(t, before)
		})
	}
}

func TestSharedGrantCopiedPostureAntigravityConstructor(t *testing.T) {
	for _, tc := range []struct {
		name                                            string
		interactive, unattended, copyChange, nilChannel bool
		marker                                          string
		wantCards                                       int
	}{
		{name: "watched_bound", interactive: true, wantCards: 1},
		{name: "declared_unattended_env_clear", interactive: true, unattended: true},
		{name: "not_interactive"},
		{name: "caller_opts_changed_after_copy", interactive: true, copyChange: true, wantCards: 1},
		{name: "nil_decision_channel", interactive: true, nilChannel: true},
		{name: "agent_marker", interactive: true, marker: "COMMANDEM_AGENT_RUN"},
		{name: "plugin_marker", interactive: true, marker: "COMMANDEM_PLUGIN"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restrictedBPrivateEnvironment(t)
			root := t.TempDir()
			cards := make(chan ChatEvent, 8)
			decisions := make(chan decisionLine, 2)
			if tc.nilChannel {
				decisions = nil
			}
			opts := ChatOpts{Project: "b-r4-agy", WorkingDir: root, Mode: "bypassPermissions", InteractiveApproval: tc.interactive, Unattended: tc.unattended, approvalConversation: "b-r4-agy-conversation", approvalDecisions: decisions}
			g, err := newAntigravityApprovalGate(opts, func(e ChatEvent) {
				if e.Event == "confirm" {
					cards <- e
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			if tc.copyChange {
				opts.InteractiveApproval = false
				opts.Unattended = true
			}
			cancelGate := bR4ServeOwned(t, g.ln, g.close, g.handle)
			if tc.marker != "" {
				t.Setenv(tc.marker, "1")
			}
			command := "printf b-r4-ordinary"
			before := bR4SeedLegacy(t, root, opts.Project, opts.approvalConversation, command, true)
			answer := bR4Observe(t, g.sock, cards, bR4Hook(root, command, false), tc.wantCards, func(card ChatEvent) {
				if !strings.Contains(strings.ToLower(card.PolicyAskNote), "matching saved permission") {
					t.Error("R4_AGY_IGNORED_REASON_MISSING")
				}
				if decisions == nil {
					t.Error("R4_AGY_UNANSWERABLE_CARD")
					cancelGate()
					return
				}
				decisions <- decisionLine{ConfirmID: card.ConfirmID, Decision: "deny", Reason: "declined by owned R4 control"}
			})
			if answer.Decision != "deny" {
				t.Errorf("R4_AGY_POSTURE_GRANTED: %+v", answer)
			}
			if tc.wantCards == 0 && !strings.Contains(strings.ToLower(answer.Reason), "matching saved permission") {
				t.Errorf("R4_AGY_REFUSAL_NOT_NAMED: %+v", answer)
			}
			if tc.unattended && !strings.Contains(answer.Reason, "unattended") {
				t.Errorf("R4_AGY_UNATTENDED_NOT_NAMED: %+v", answer)
			}
			bR4Unchanged(t, before)
		})
	}
}

func TestSharedGrantMemoryConsentAfterIgnoredRecord(t *testing.T) {
	for _, restriction := range []string{"healthy", "fresh_gate_without_memory", "owner_deny", "project_deny", "unsupported_narrow_repair"} {
		t.Run(restriction, func(t *testing.T) {
			f := bR4NewClaudeFixture(t, sharedApprovalPosture{interactive: true})
			command := "ssh fixture'host'"
			if _, floor := MatchFloorTool("Bash", command); !floor {
				t.Fatal("INSTRUMENT_INVALID: memory command is not floor")
			}
			first := bR4Observe(t, f.gate.sock, f.cards, bR4Hook(f.root, command, false), 1, func(card ChatEvent) { bR4ClaudeAnswer(t, f, card, "allow", "session") })
			if first.Decision != "allow" {
				t.Fatalf("INSTRUMENT_INVALID: real fresh Session consent failed: %+v", first)
			}
			f.gate.mu.Lock()
			validMemory := len(f.gate.sessionFloorAllows) == 1 && f.gate.sessionFloorAllows[0] == command && len(f.gate.sessionAllows) == 0
			f.gate.mu.Unlock()
			if !validMemory {
				t.Fatal("INSTRUMENT_INVALID: fresh Session did not create exact floor memory")
			}
			if doc, err := policy.ReadGrants(); err != nil || len(doc.Grants) != 0 {
				t.Fatalf("INSTRUMENT_INVALID: first Session persisted a grant: %v", err)
			}
			before := bR4SeedLegacy(t, f.root, f.project, f.conversation, command, false)
			if restriction == "fresh_gate_without_memory" {
				f = bR4ReopenWithoutMemory(t, f)
			}
			switch restriction {
			case "owner_deny":
				if err := os.WriteFile(f.ownerPath, []byte("deny = [\"ssh\"]\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "project_deny":
				if err := os.WriteFile(f.projectPath, []byte("[policy]\ndeny = [\"ssh\"]\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "unsupported_narrow_repair":
				if err := os.WriteFile(f.ownerPath, []byte(fmt.Sprintf("deny = [\"ssh\"]\nallow = [%q]\n", command)), 0600); err != nil {
					t.Fatal(err)
				}
				ownerProcess(t)
				postureguard.RecordOwnerEdit(f.ownerPath) // the owner's edit goes through the owner path (rebase)
			}
			policy.UnpinGlobal()
			if restriction == "unsupported_narrow_repair" {
				eff := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(f.root))
				if eff.NarrowExceptionReason(command) == "" {
					t.Fatal("INSTRUMENT_INVALID: actual owner repair reason absent")
				}
			}
			wantCards := 0
			if restriction == "unsupported_narrow_repair" || restriction == "fresh_gate_without_memory" {
				wantCards = 1
			}
			second := bR4Observe(t, f.gate.sock, f.cards, bR4Hook(f.root, command, false), wantCards, func(card ChatEvent) {
				if restriction == "unsupported_narrow_repair" && !strings.Contains(card.PolicyAskNote, "needs repair") {
					t.Error("R4_MEMORY_REPAIR_NOT_NAMED")
				}
				bR4ClaudeAnswer(t, f, card, "deny", "")
			})
			want := "deny"
			if restriction == "healthy" {
				want = "allow"
			}
			if second.Decision != want {
				t.Errorf("R4_MEMORY_PRIORITY_WRONG: %+v want=%s", second, want)
			}
			bR4Unchanged(t, before)
			if restriction == "healthy" {
				audit, err := os.ReadFile(support.Path("policy_audit.jsonl"))
				if err != nil || !bytes.Contains(audit, []byte("Live session floor consent; saved permission was not used")) {
					t.Errorf("R4_MEMORY_SOURCE_NOT_AUDITED: %v", err)
				}
			}
		})
	}
}
