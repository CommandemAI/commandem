package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/policy"
)

type restrictedBStoreSnapshot struct {
	raw []byte
	row policy.Grant
}

func restrictedBPrivateEnvironment(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	t.Setenv("COMMANDEM_PRIVACY_MODE", "standard")
	t.Setenv("COMMANDEM_CHAT_INCOGNITO", "")
	policy.UnpinGlobal()
	t.Cleanup(policy.UnpinGlobal)
	t.Cleanup(interactionevents.FlushApprovalJournal)
}

// The negative is an actual saved SESSION record containing the requested
// ordinary action plus a legacy floor action. The ordinary query reaches each
// adapter's matcher even when that adapter rejects direct SSH before lookup.
// No fixture ever executes SSH; command strings remain provider proposals.
func restrictedBSeedSession(t *testing.T, project, conversation, root string, query []policy.GrantAction, mixedFloor bool) restrictedBStoreSnapshot {
	t.Helper()
	if len(query) == 0 || grantsRestricted(query) {
		t.Fatal("INSTRUMENT_INVALID: executor query must be concrete and ordinary")
	}
	actions := append([]policy.GrantAction(nil), query...)
	if mixedFloor {
		floor, err := policy.GrantCommand(root, root, "ssh synthetic-legacy.invalid")
		if err != nil || len(floor) != 1 {
			t.Fatalf("INSTRUMENT_INVALID: floor action: %v", err)
		}
		if _, ok := MatchFloorTool("Bash", floor[0].Resource); !ok {
			t.Fatal("INSTRUMENT_INVALID: seed is not a real floor action")
		}
		actions = append(actions, floor...)
	}
	if err := policy.AddGrant(project, conversation, "claude", "session", actions); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(policy.GrantsPath())
	if err != nil {
		t.Fatal(err)
	}
	doc, err := policy.ReadGrants()
	if err != nil || len(doc.Grants) != 1 || doc.Grants[0].Scope != "session" || doc.Grants[0].Project != strings.ToLower(project) || doc.Grants[0].Conversation != conversation || !reflect.DeepEqual(doc.Grants[0].Actions, actions) || doc.Grants[0].LastUsedAt != nil {
		t.Fatalf("INSTRUMENT_INVALID: exact unused session seed not delivered: %v", err)
	}
	return restrictedBStoreSnapshot{raw: raw, row: doc.Grants[0]}
}

func restrictedBCheckStore(t *testing.T, before restrictedBStoreSnapshot, mixedFloor bool) {
	t.Helper()
	raw, err := os.ReadFile(policy.GrantsPath())
	if err != nil {
		t.Fatal(err)
	}
	doc, err := policy.ReadGrants()
	if err != nil || len(doc.Grants) != 1 || doc.Grants[0].ID != before.row.ID || !reflect.DeepEqual(doc.Grants[0].Actions, before.row.Actions) {
		t.Fatalf("INSTRUMENT_INVALID: seed record/action changed: %v", err)
	}
	if mixedFloor {
		if string(raw) != string(before.raw) || doc.Grants[0].LastUsedAt != nil {
			t.Error("LEGACY_FLOOR_RECORD_TOUCHED_OR_REUSED")
		}
	} else if doc.Grants[0].LastUsedAt == nil {
		t.Error("HEALTHY_ORDINARY_RECORD_DID_NOT_REACH_MATCHER")
	}
}

func restrictedBEventEvidence(t *testing.T, events []ChatEvent, mixedFloor bool) (int, string) {
	t.Helper()
	cards := 0
	var text strings.Builder
	for _, e := range events {
		if e.Event == "confirm" {
			cards++
		}
		text.WriteString(e.Text)
		text.WriteString("\n")
		text.WriteString(e.PolicyAskNote)
		text.WriteString("\n")
	}
	if mixedFloor {
		if cards != 1 {
			t.Errorf("LEGACY_FLOOR_RECORD_BYPASSED_REAL_CARD: cards=%d", cards)
		}
		message := strings.ToLower(text.String())
		if !strings.Contains(message, "matching saved permission") || !strings.Contains(message, "guardrail") || !strings.Contains(message, "fresh approval") {
			t.Error("INACTIVE_SAVED_PERMISSION_NOT_EXPLAINED")
		}
	} else if cards != 0 {
		t.Errorf("HEALTHY_ORDINARY_RECORD_PROMPTED: cards=%d", cards)
	}
	return cards, text.String()
}

func TestRestrictedSavedGrantCodexBoundary(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		name := "ordinary_positive"
		if mixed {
			name = "legacy_floor_record"
		}
		t.Run(name, func(t *testing.T) {
			restrictedBPrivateEnvironment(t)
			codexApprovalFixture(t)
			t.Setenv("CODEX_HOME", filepath.Join(os.Getenv("HOME"), "codex-home"))
			t.Setenv("COMMANDEM_TEST_EXPECT_FULL_ACCESS", "")
			t.Setenv("COMMANDEM_TEST_EXPECT_EFFORT", "")
			root := t.TempDir()
			t.Setenv("COMMANDEM_SHARED_FIXTURE_ROOT", root)
			actions, err := policy.GrantCommand(root, root, "go test ./...")
			if err != nil {
				t.Fatal(err)
			}
			before := restrictedBSeedSession(t, "fixture", "b-codex-conversation", root, actions, mixed)
			decisions := make(chan decisionLine, 2)
			opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "bypassPermissions", Autonomy: AutonomyGuarded, InteractiveApproval: true, approvalConversation: "b-codex-conversation", approvalDecisions: decisions}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var events []ChatEvent
			sid, err := runCodexApprovalTurn(ctx, opts, "owned-thread", "local", func(e ChatEvent) {
				events = append(events, e)
				if e.Event == "confirm" {
					decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny", Reason: "owned B executor decline"}
				}
			})
			if err != nil || sid != "owned-thread" {
				t.Fatalf("INSTRUMENT_INVALID: owned Codex protocol did not complete: sid=%q err=%v", sid, err)
			}
			_, text := restrictedBEventEvidence(t, events, mixed)
			want := "decision=accept"
			if mixed {
				want = "decision=decline"
			}
			if !strings.Contains(text, want) {
				t.Errorf("CODEX_SAVED_GRANT_DECISION_WRONG: want=%s text=%s", want, text)
			}
			restrictedBCheckStore(t, before, mixed)
		})
	}
}

func TestRestrictedSavedGrantACPBoundary(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		name := "ordinary_positive"
		if mixed {
			name = "legacy_floor_record"
		}
		t.Run(name, func(t *testing.T) {
			restrictedBPrivateEnvironment(t)
			geminiACPFixture(t)
			t.Setenv("GEMINI_CLI_HOME", filepath.Join(os.Getenv("HOME"), "gemini-home"))
			t.Setenv("COMMANDEM_GEMINI_ACP_MODE", "")
			t.Setenv("COMMANDEM_GEMINI_ACP_SILENT", "")
			root := t.TempDir()
			actions, err := policy.GrantCommand(root, root, "go test ./...")
			if err != nil {
				t.Fatal(err)
			}
			before := restrictedBSeedSession(t, "fixture", "b-acp-conversation", root, actions, mixed)
			decisions := make(chan decisionLine, 2)
			opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "default", InteractiveApproval: true, approvalConversation: "b-acp-conversation", approvalDecisions: decisions}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var events []ChatEvent
			sid, err := runGeminiApprovalTurn(ctx, opts, "", "new", func(e ChatEvent) {
				events = append(events, e)
				if e.Event == "confirm" {
					decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny", Reason: "owned B executor decline"}
				}
			})
			if err != nil || sid != "gemini-owned" {
				t.Fatalf("INSTRUMENT_INVALID: owned ACP protocol did not complete: sid=%q err=%v", sid, err)
			}
			_, text := restrictedBEventEvidence(t, events, mixed)
			accepted := strings.Contains(text, "decision=proceed_once")
			denied := false
			for _, e := range events {
				denied = denied || e.Event == "tool_result" && e.ToolError && strings.Contains(strings.ToLower(e.Text), "denied")
			}
			if mixed && (accepted || !denied) || !mixed && !accepted {
				t.Errorf("ACP_SAVED_GRANT_DECISION_WRONG: accepted=%v denied=%v text=%s", accepted, denied, text)
			}
			restrictedBCheckStore(t, before, mixed)
		})
	}
}

func TestRestrictedSavedGrantAntigravityBoundary(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		name := "ordinary_positive"
		if mixed {
			name = "legacy_floor_record"
		}
		t.Run(name, func(t *testing.T) {
			restrictedBPrivateEnvironment(t)
			root := t.TempDir()
			decisions := make(chan decisionLine, 2)
			events := make(chan ChatEvent, 32)
			opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "bypassPermissions", InteractiveApproval: true, approvalConversation: "b-agy-conversation", approvalDecisions: decisions, approvalTimeout: 2 * time.Second}
			gate, err := newAntigravityApprovalGate(opts, func(e ChatEvent) {
				events <- e
				if e.Event == "confirm" {
					decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny", Reason: "owned B executor decline"}
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan struct{})
			go func() {
				defer close(done)
				var handlers sync.WaitGroup
				defer handlers.Wait()
				for {
					conn, err := gate.ln.Accept()
					if err != nil {
						return
					}
					handlers.Add(1)
					go func(c net.Conn) { defer handlers.Done(); gate.handle(ctx, c) }(conn)
				}
			}()
			t.Cleanup(func() {
				cancel()
				gate.close()
				select {
				case <-done:
				case <-time.After(5 * time.Second):
					t.Error("INSTRUMENT_INVALID: owned Antigravity handlers did not join")
				}
			})
			forward, p, ok := reviewAGYForward(t, gate, "run_command", map[string]any{"CommandLine": "echo b-owned-proposal"}, 1)
			if !ok {
				t.Fatal("INSTRUMENT_INVALID: native Antigravity payload did not map")
			}
			actions := sharedActions(root, p)
			before := restrictedBSeedSession(t, gate.project, gate.conversation, root, actions, mixed)
			conn, err := net.DialTimeout("unix", gate.sock, 2*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatal(err)
			}
			if _, err := conn.Write(append(append([]byte(nil), forward...), '\n')); err != nil {
				t.Fatal(err)
			}
			reader := bufio.NewReader(conn)
			line, err := reader.ReadBytes('\n')
			if err != nil {
				t.Fatalf("INSTRUMENT_INVALID: Antigravity decision frame: %v", err)
			}
			var answer permDecision
			if err := json.Unmarshal(line, &answer); err != nil {
				t.Fatal(err)
			}
			rest, err := io.ReadAll(reader)
			if err != nil || len(rest) != 0 {
				t.Fatalf("INSTRUMENT_INVALID: Antigravity decision EOF: bytes=%d err=%v", len(rest), err)
			}
			var observed []ChatEvent
		drain:
			for {
				select {
				case e := <-events:
					observed = append(observed, e)
				default:
					break drain
				}
			}
			restrictedBEventEvidence(t, observed, mixed)
			want := "allow"
			if mixed {
				want = "deny"
			}
			if answer.Decision != want || mixed && answer.Reason != "owned B executor decline" {
				t.Errorf("ANTIGRAVITY_SAVED_GRANT_DECISION_WRONG: %+v", answer)
			}
			restrictedBCheckStore(t, before, mixed)
		})
	}
}

func TestRestrictedSavedGrantLocalBoundary(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		name := "ordinary_positive"
		if mixed {
			name = "legacy_floor_record"
		}
		t.Run(name, func(t *testing.T) {
			restrictedBPrivateEnvironment(t)
			root := t.TempDir()
			path := filepath.Join(root, "owned.txt")
			if err := os.WriteFile(path, []byte("before"), 0600); err != nil {
				t.Fatal(err)
			}
			actions, err := policy.GrantFiles(root, []string{"owned.txt"})
			if err != nil {
				t.Fatal(err)
			}
			before := restrictedBSeedSession(t, "fixture", "b-local-conversation", root, actions, mixed)
			decisions := make(chan decisionLine, 2)
			opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "acceptEdits", InteractiveApproval: true, approvalConversation: "b-local-conversation", approvalDecisions: decisions}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var events []ChatEvent
			result := handleLocalTool(ctx, opts, localchat.ToolCall{ID: "b-owned-edit", Name: "edit_file", Arguments: `{"path":"owned.txt","old_text":"before","new_text":"after"}`}, func(e ChatEvent) {
				events = append(events, e)
				if e.Event == "confirm" {
					decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny", Reason: "owned B executor decline"}
				}
			})
			restrictedBEventEvidence(t, events, mixed)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			want := "after"
			if mixed {
				want = "before"
			}
			if string(raw) != want || result.IsError != mixed {
				t.Errorf("LOCAL_SAVED_GRANT_EXECUTION_WRONG: file=%q want=%q result=%+v", raw, want, result)
			}
			restrictedBCheckStore(t, before, mixed)
		})
	}
}

func TestRestrictedSavedGrantMuseBoundary(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		name := "ordinary_positive"
		if mixed {
			name = "legacy_floor_record"
		}
		t.Run(name, func(t *testing.T) {
			restrictedBPrivateEnvironment(t)
			var before restrictedBStoreSnapshot
			run := runMuseFixture(t, museRunSpec{scenario: "approval-shell", opts: func(opts *ChatOpts) {
				// Registered after the fixture chooses its nested HOME/support, so
				// approval evidence joins before that fixture TempDir is removed.
				t.Cleanup(interactionevents.FlushApprovalJournal)
				actions, err := policy.GrantCommand(opts.WorkingDir, opts.WorkingDir, "touch effect.txt")
				if err != nil {
					t.Fatal(err)
				}
				before = restrictedBSeedSession(t, opts.Project, opts.approvalConversation, opts.WorkingDir, actions, mixed)
			}})
			if run.err != nil {
				t.Fatalf("INSTRUMENT_INVALID: fake Muse protocol did not complete: %v", run.err)
			}
			restrictedBEventEvidence(t, run.events, mixed)
			choices := run.find("decided")
			want := "allow-once"
			if mixed {
				want = "deny-once"
			}
			if len(choices) != 1 || choices[0]["choice"] != want || run.effect() == mixed {
				t.Errorf("MUSE_SAVED_GRANT_DECISION_WRONG: decisions=%v effect=%v want=%s", choices, run.effect(), want)
			}
			restrictedBCheckStore(t, before, mixed)
		})
	}
}
