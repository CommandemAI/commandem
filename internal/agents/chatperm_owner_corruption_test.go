package agents

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/policy"
)

func assertCorruptOwnerCause(t *testing.T, reason string) {
	t.Helper()
	for _, fragment := range []string{policy.GlobalPath(), "invalid TOML", "repair"} {
		if !strings.Contains(reason, fragment) {
			t.Errorf("OWNER_CORRUPTION_CAUSE_MISSING: reason %q lacks %q", reason, fragment)
		}
	}
}

func corruptPendingOwner(t *testing.T, f *pendingAuthorityFixture) {
	t.Helper()
	bad := []byte("allow = [\"unterminated\n")
	if err := os.WriteFile(policy.GlobalPath(), bad, 0600); err != nil {
		t.Fatal(err)
	}
	f.files[policy.GlobalPath()] = bad
}

func declineCorruptOwnerCard(t *testing.T, f *pendingAuthorityFixture, card ChatEvent) {
	t.Helper()
	entry, found, err := approvals.Get(card.ConfirmID)
	if err != nil || !found || entry.ID != card.ConfirmID || entry.Socket != f.gate.sock || entry.Nonce == "" || entry.Pattern != card.Pattern {
		t.Fatalf("INSTRUMENT_INVALID: repair card has no matching live server registry entry: %v", err)
	}
	conn, err := net.DialTimeout("unix", entry.Socket, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := json.NewEncoder(conn).Encode(map[string]string{"type": "decision", "id": entry.ID, "nonce": entry.Nonce, "decision": "deny", "reason": "fixture owner declined repair-needed request"}); err != nil {
		t.Fatal(err)
	}
	if ack := pendingAuthorityRead(t, conn); ack.Decision != "ok" {
		t.Errorf("INSTRUMENT_INVALID: actual socket Deny was not accepted: %+v", ack)
	}
}

func TestCorruptOwnerPolicyPreemptsSharedGrantAtActualHook(t *testing.T) {
	for _, mode := range []string{"armed_interactive", "unattended", "plugin"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("COMMANDEM_PLUGIN", "")
			f := newPendingAuthorityFixture(t)
			f.release()
			f.gate.resolve(f.entry.ID, "deny", "setup complete", "", "")
			if d := pendingAuthorityRead(t, f.hook); d.Decision != "deny" {
				t.Fatal("INSTRUMENT_INVALID: setup request did not finish")
			}
			_ = f.hook.Close()
			f.hook = nil
			if err := policy.AddGrant(f.gate.project, f.gate.conversation, "claude", "project", f.actions); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(policy.GrantsPath())
			if err != nil {
				t.Fatal(err)
			}
			corruptPendingOwner(t, f)
			f.gate.allowOverride = true
			f.gate.tier = AutonomyGuarded
			t.Setenv("COMMANDEM_PLUGIN", "")
			if mode == "unattended" {
				t.Setenv("COMMANDEM_AGENT_RUN", "1")
			}
			if mode == "plugin" {
				t.Setenv("COMMANDEM_PLUGIN", "1")
			}
			for {
				select {
				case <-f.events:
					continue
				default:
					goto drained
				}
			}
		drained:
			conn, err := net.DialTimeout("unix", f.gate.sock, 2*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatal(err)
			}
			if err := json.NewEncoder(conn).Encode(hookPayload{Cwd: f.gate.workingDir, ToolName: "Bash", ToolUseID: "corrupt-owner-reuse", ToolInput: json.RawMessage(`{"command":"printf synthetic"}`)}); err != nil {
				t.Fatal(err)
			}
			type reply struct {
				d   permDecision
				err error
				eof error
			}
			terminal := make(chan reply, 1)
			go func() {
				r := bufio.NewReader(conn)
				var d permDecision
				line, err := r.ReadBytes('\n')
				if err == nil {
					err = json.Unmarshal(line, &d)
				}
				_, eof := r.ReadByte()
				terminal <- reply{d, err, eof}
			}()
			receivedTerminal := false
			defer func() {
				_ = conn.Close()
				if !receivedTerminal {
					select {
					case <-terminal:
					case <-time.After(2 * time.Second):
						t.Error("INSTRUMENT_INVALID: owned hook reader did not join after close")
					}
				}
			}()
			decided, sawAsk := false, false
			timer := time.NewTimer(3 * time.Second)
			defer timer.Stop()
			for !decided {
				select {
				case e := <-f.events:
					if e.Event != "confirm" || e.ConfirmID != "corrupt-owner-reuse" {
						continue
					}
					sawAsk = true
					if mode != "armed_interactive" {
						t.Errorf("OWNER_CORRUPTION_ASKED_WITHOUT_HUMAN: %s", mode)
					}
					if !e.PolicyAsk {
						t.Error("OWNER_CORRUPTION_NOT_ASK: existing invalid owner file was a generic/default prompt")
					}
					assertCorruptOwnerCause(t, e.PolicyAskNote)
					declineCorruptOwnerCard(t, f, e)
				case got := <-terminal:
					receivedTerminal = true
					if got.err != nil || got.eof != io.EOF {
						t.Fatalf("INSTRUMENT_INVALID: owned hook framing err=%v eof=%v", got.err, got.eof)
					}
					if mode == "armed_interactive" && !sawAsk {
						t.Error("OWNER_CORRUPTION_ARMED_DID_NOT_ASK: no repair-needed card was published")
					}
					if got.d.Decision != "deny" {
						t.Errorf("OWNER_CORRUPTION_GRANT_REUSED: %s decision=%q", mode, got.d.Decision)
					}
					if mode != "armed_interactive" {
						assertCorruptOwnerCause(t, got.d.Reason)
					}
					decided = true
				case <-timer.C:
					_ = conn.Close()
					f.cancel()
					f.gate.close()
					select {
					case <-terminal:
						receivedTerminal = true
					case <-time.After(2 * time.Second):
						t.Error("INSTRUMENT_INVALID: closed hook reader did not join within cleanup bound")
					}
					t.Fatal("INSTRUMENT_INVALID: owned corruption hook did not finish")
				}
			}
			// Hook EOF follows all its event emissions. Do not let select's
			// scheduling hide a forbidden card queued before a terminal denial.
			if mode != "armed_interactive" {
				for {
					select {
					case e := <-f.events:
						if e.Event == "confirm" && e.ConfirmID == "corrupt-owner-reuse" {
							t.Errorf("OWNER_CORRUPTION_ASKED_WITHOUT_HUMAN: queued confirm for %s", mode)
						}
					default:
						goto eventsDrained
					}
				}
			}
		eventsDrained:
			after, err := os.ReadFile(policy.GrantsPath())
			if err != nil || string(after) != string(before) {
				t.Errorf("OWNER_CORRUPTION_GRANT_TOUCHED: error=%v", err)
			}
			pendingAuthorityCheck(t, f, 1)
		})
	}
}

func TestCorruptOwnerPolicyCannotSavePublishedScopedDecision(t *testing.T) {
	f := newPendingAuthorityFixture(t)
	corruptPendingOwner(t, f)
	reply := pendingAuthorityDecision(t, f, f.entry.ID, f.entry.Nonce, "project", f.entry.Pattern)
	if reply.Decision != "deny" {
		t.Errorf("OWNER_CORRUPTION_SAVE_ACCEPTED: decision=%q", reply.Decision)
	}
	assertCorruptOwnerCause(t, reply.Reason)
	extraPendingTerminal(t, f, "deny")
	pendingAuthorityCheck(t, f, 0)
}

func corruptionSourcePath(f *pendingAuthorityFixture, source string) string {
	if source == "owner" {
		return policy.GlobalPath()
	}
	return filepath.Join(f.gate.workingDir, "commandem.toml")
}

func corruptPendingSource(t *testing.T, f *pendingAuthorityFixture, source string) string {
	t.Helper()
	path := corruptionSourcePath(f, source)
	bad := []byte("allow = [\"unterminated\n")
	if err := os.WriteFile(path, bad, 0600); err != nil {
		t.Fatal(err)
	}
	f.files[path] = bad
	return path
}

func assertCorruptSourceCause(t *testing.T, reason, path string) {
	t.Helper()
	for _, fragment := range []string{path, "invalid TOML", "repair"} {
		if !strings.Contains(reason, fragment) {
			t.Errorf("SOURCE_CORRUPTION_CAUSE_MISSING: reason %q lacks %q", reason, fragment)
		}
	}
}

// Finish the fixture's first real offer before replacing its single-use
// publication barrier with a reusable event collector. Hook EOF proves the old
// callback/handler finished; every later request still traverses the real socket.
func reusableCorruptionGate(t *testing.T) *pendingAuthorityFixture {
	t.Helper()
	t.Setenv("COMMANDEM_PLUGIN", "")
	f := newPendingAuthorityFixture(t)
	declineCorruptOwnerCard(t, f, f.card)
	extraPendingTerminal(t, f, "deny")
	_ = f.hook.Close()
	f.hook = nil
	f.gate.emit = func(e ChatEvent) { f.events <- e }
	for {
		select {
		case <-f.events:
		default:
			return f
		}
	}
}

func answerCorruptionCardOnce(t *testing.T, f *pendingAuthorityFixture, card ChatEvent, decision string) {
	t.Helper()
	entry, found, err := approvals.Get(card.ConfirmID)
	if err != nil || !found || entry.Socket != f.gate.sock || entry.Nonce == "" || entry.Pattern != card.Pattern {
		t.Fatalf("INSTRUMENT_INVALID: no matching nonce-bearing offer: %v", err)
	}
	f.card, f.entry = card, entry
	f.gate.mu.Lock()
	f.actions = append([]policy.GrantAction(nil), f.gate.sharedPending[entry.ID]...)
	f.gate.mu.Unlock()
	if len(f.actions) != 1 || sharedPattern(f.actions) != card.Pattern {
		t.Fatal("INSTRUMENT_INVALID: card did not retain one exact server action")
	}
	conn, err := net.DialTimeout("unix", entry.Socket, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	// No scope or pattern: this authorizes only this actual pending request.
	if err := json.NewEncoder(conn).Encode(map[string]string{"type": "decision", "id": entry.ID, "nonce": entry.Nonce, "decision": decision}); err != nil {
		t.Fatal(err)
	}
	if ack := pendingAuthorityRead(t, conn); ack.Decision != "ok" {
		t.Errorf("INSTRUMENT_INVALID: live one-time %s was not accepted: %+v", decision, ack)
	}
}

func corruptionPayload(t *testing.T, f *pendingAuthorityFixture, kind, id, command string) hookPayload {
	t.Helper()
	p := hookPayload{Cwd: f.gate.workingDir, ToolUseID: id, ToolName: "Bash"}
	input := map[string]string{"command": command}
	if kind == "file" {
		p.ToolName = "Write"
		input = map[string]string{"file_path": filepath.Join(f.gate.workingDir, "synthetic.txt"), "content": "synthetic fixture"}
	}
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	p.ToolInput = data
	return p
}

// The collector checks frame+EOF and joins its one owned reader on every path.
// Event draining after EOF prevents a ready terminal from concealing a card.
func corruptionHook(t *testing.T, f *pendingAuthorityFixture, p hookPayload, onCard func(ChatEvent)) (permDecision, []ChatEvent) {
	t.Helper()
	conn, err := net.DialTimeout("unix", f.gate.sock, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		_ = conn.Close()
		t.Fatal(err)
	}
	if err := json.NewEncoder(conn).Encode(p); err != nil {
		_ = conn.Close()
		t.Fatal(err)
	}
	type response struct {
		d   permDecision
		err error
		eof error
	}
	terminal := make(chan response, 1)
	go func() {
		r := bufio.NewReader(conn)
		line, err := r.ReadBytes('\n')
		var d permDecision
		if err == nil {
			err = json.Unmarshal(line, &d)
		}
		_, eof := r.ReadByte()
		terminal <- response{d, err, eof}
	}()
	joined := false
	defer func() {
		_ = conn.Close()
		if !joined {
			select {
			case <-terminal:
			case <-time.After(2 * time.Second):
				t.Error("INSTRUMENT_INVALID: owned corruption reader did not join")
			}
		}
	}()
	var events []ChatEvent
	receive := func(e ChatEvent) {
		events = append(events, e)
		if e.Event == "confirm" && e.ConfirmID == p.ToolUseID {
			onCard(e)
		}
	}
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for {
		select {
		case e := <-f.events:
			receive(e)
		case got := <-terminal:
			joined = true
			if got.err != nil || got.eof != io.EOF {
				t.Fatalf("INSTRUMENT_INVALID: corruption reply err=%v eof=%v", got.err, got.eof)
			}
			for {
				select {
				case e := <-f.events:
					events = append(events, e)
					if e.Event == "confirm" && e.ConfirmID == p.ToolUseID {
						// A terminal already arrived without the test answering
						// this card. Flag it; never replay into a retired offer.
						t.Error("SOURCE_UNAVAILABLE_CARD_WITHOUT_LIVE_DECISION")
					}
				default:
					return got.d, events
				}
			}
		case <-timer.C:
			_ = conn.Close()
			f.cancel()
			f.gate.close()
			t.Fatal("INSTRUMENT_INVALID: corruption hook missed its owned deadline")
		}
	}
}

func TestUnavailablePolicySourcePreemptsCommandAndFileGrants(t *testing.T) {
	for _, source := range []string{"owner", "project"} {
		for _, kind := range []string{"command", "file"} {
			for _, mode := range []string{"armed_interactive", "unattended", "plugin"} {
				t.Run(source+"/"+kind+"/"+mode, func(t *testing.T) {
					f := reusableCorruptionGate(t)
					seed := corruptionPayload(t, f, kind, "source-healthy-seed", "printf synthetic")
					seedCards := 0
					seedReply, _ := corruptionHook(t, f, seed, func(e ChatEvent) {
						seedCards++
						answerCorruptionCardOnce(t, f, e, "deny")
					})
					wantActionKind := kind
					if kind == "file" {
						wantActionKind = "file.write"
					}
					if seedReply.Decision != "deny" || seedCards != 1 || f.actions[0].Kind != wantActionKind {
						t.Fatalf("INSTRUMENT_INVALID: healthy %s offer not delivered", kind)
					}
					if err := policy.AddGrant(f.gate.project, f.gate.conversation, "claude", "project", f.actions); err != nil {
						t.Fatal(err)
					}
					before, err := os.ReadFile(policy.GrantsPath())
					if err != nil {
						t.Fatal(err)
					}
					path := corruptPendingSource(t, f, source)
					f.gate.allowOverride, f.gate.tier = true, AutonomyGuarded
					if mode == "unattended" {
						t.Setenv("COMMANDEM_AGENT_RUN", "1")
					}
					if mode == "plugin" {
						t.Setenv("COMMANDEM_PLUGIN", "1")
					}
					p := corruptionPayload(t, f, kind, "source-corrupt-reuse", "printf synthetic")
					cards := 0
					reply, _ := corruptionHook(t, f, p, func(e ChatEvent) {
						cards++
						if mode != "armed_interactive" {
							t.Errorf("SOURCE_UNAVAILABLE_ASK_WITHOUT_HUMAN: %s", mode)
						}
						if !e.PolicyAsk {
							t.Error("SOURCE_UNAVAILABLE_NOT_REPAIR_ASK")
						}
						assertCorruptSourceCause(t, e.PolicyAskNote, path)
						answerCorruptionCardOnce(t, f, e, "deny")
					})
					if reply.Decision != "deny" {
						t.Errorf("SOURCE_UNAVAILABLE_GRANT_REUSED: %s %s %s = %q", source, kind, mode, reply.Decision)
					}
					if mode == "armed_interactive" && cards != 1 {
						t.Errorf("SOURCE_UNAVAILABLE_NO_REPAIR_CARD: count=%d", cards)
					}
					if mode != "armed_interactive" {
						assertCorruptSourceCause(t, reply.Reason, path)
					}
					after, err := os.ReadFile(policy.GrantsPath())
					if err != nil || string(after) != string(before) {
						t.Errorf("SOURCE_UNAVAILABLE_GRANT_CONSUMED_OR_WRITTEN: %v", err)
					}
					pendingAuthorityCheck(t, f, 1)
				})
			}
		}
	}
}

func TestUnavailablePolicyRepairCardAllowsOnlyExplicitNonceOnce(t *testing.T) {
	for _, source := range []string{"owner", "project"} {
		for _, kind := range []string{"command", "file"} {
			t.Run(source+"/"+kind, func(t *testing.T) {
				f := reusableCorruptionGate(t)
				path := corruptPendingSource(t, f, source)
				f.gate.allowOverride, f.gate.tier = true, AutonomyGuarded
				cards := 0
				p := corruptionPayload(t, f, kind, "source-repair-once", "printf synthetic")
				reply, events := corruptionHook(t, f, p, func(e ChatEvent) {
					cards++
					if !e.PolicyAsk {
						t.Error("SOURCE_UNAVAILABLE_ONCE_NOT_REPAIR_ASK")
					}
					assertCorruptSourceCause(t, e.PolicyAskNote, path)
					answerCorruptionCardOnce(t, f, e, "allow")
				})
				if cards != 1 || reply.Decision != "allow" {
					t.Errorf("SOURCE_UNAVAILABLE_EXPLICIT_ONCE: cards=%d decision=%q", cards, reply.Decision)
				}
				for _, e := range events {
					if strings.Contains(e.Text, "Permission saved") || strings.Contains(e.Text, "always allowing") {
						t.Error("SOURCE_UNAVAILABLE_ONCE_EMITTED_SAVE_NOTICE")
					}
				}
				if _, err := os.Stat(policy.GrantsPath()); !os.IsNotExist(err) {
					t.Errorf("SOURCE_UNAVAILABLE_ONCE_WROTE_GRANT_STORE: %v", err)
				}
				pendingAuthorityCheck(t, f, 0)
			})
		}
	}
}

func TestUnavailablePolicyLateDispositionCannotUseStaleSafeClassification(t *testing.T) {
	for _, source := range []string{"owner", "project", "healthy"} {
		for _, disposition := range []string{"timeout", "callback_cancel"} {
			t.Run(source+"/"+disposition, func(t *testing.T) {
				t.Setenv("COMMANDEM_PLUGIN", "")
				f := newPendingAuthorityFixtureWithTimeout(t, 100*time.Millisecond)
				path := ""
				if source != "healthy" {
					path = corruptPendingSource(t, f, source)
				}
				// The initial real card was classified while policy was healthy.
				// The clock starts only after its publication barrier is released.
				f.gate.tier = AutonomyGuarded
				f.release()
				if disposition == "callback_cancel" {
					f.cancel()
				}
				want := "deny"
				if source == "healthy" {
					want = "allow" // Preserve the existing unmanaged safe-bypass rule.
				}
				reply := extraPendingTerminal(t, f, want)
				if source != "healthy" {
					assertCorruptSourceCause(t, reply.Reason, path)
				}
				pendingAuthorityCheck(t, f, 0)
			})
		}
	}
}

func TestUnavailablePolicyRetainsLoadedDenyAndUnarmedFloorAtHook(t *testing.T) {
	for _, source := range []string{"owner", "project"} {
		for _, restriction := range []string{"loaded_deny", "unarmed_floor"} {
			t.Run(source+"/"+restriction, func(t *testing.T) {
				f := reusableCorruptionGate(t)
				command := "ssh fixture-host"
				if restriction == "loaded_deny" {
					command = "printf forbidden"
					valid := []byte("deny = [\"Bash(printf forbidden:*)\"]\n")
					if source == "project" {
						valid = append([]byte("[policy]\n"), valid...)
					}
					path := corruptionSourcePath(f, source)
					if err := os.WriteFile(path, valid, 0600); err != nil {
						t.Fatal(err)
					}
					f.files[path] = valid
					f.gate.policy = policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(f.gate.workingDir))
				}
				if verdict, _ := f.gate.policy.Test(command); verdict != "deny" {
					t.Fatalf("INSTRUMENT_INVALID: restriction was not loaded: %q", verdict)
				}
				corruptPendingSource(t, f, source)
				// No floor override is armed. A source error cannot turn an
				// already-denied operation into a repair-card approval hatch.
				cards := 0
				p := corruptionPayload(t, f, "command", "source-retained-deny", command)
				reply, _ := corruptionHook(t, f, p, func(e ChatEvent) {
					cards++
					answerCorruptionCardOnce(t, f, e, "deny")
				})
				if reply.Decision != "deny" || cards != 0 {
					t.Errorf("SOURCE_UNAVAILABLE_WEAKENED_DENY: %s %s decision=%q cards=%d", source, restriction, reply.Decision, cards)
				}
				pendingAuthorityCheck(t, f, 0)
			})
		}
	}
}

func TestCorruptProjectPolicyCannotSavePublishedScopedDecision(t *testing.T) {
	t.Setenv("COMMANDEM_PLUGIN", "")
	f := newPendingAuthorityFixture(t)
	path := corruptPendingSource(t, f, "project")
	reply := pendingAuthorityDecision(t, f, f.entry.ID, f.entry.Nonce, "project", f.entry.Pattern)
	if reply.Decision != "deny" {
		t.Errorf("PROJECT_CORRUPTION_SAVE_ACCEPTED: decision=%q", reply.Decision)
	}
	assertCorruptSourceCause(t, reply.Reason, path)
	extraPendingTerminal(t, f, "deny")
	pendingAuthorityCheck(t, f, 0)
}
