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

	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/registry"
)

// This fixture sends only synthetic hook payloads. No provider, shell or tool
// runs. Standard tier makes the real card reachable before its owner decides;
// changing to a bypass tier after the handler starts would be a fixture race.
func newRestrictedRouteAuthorityFixture(t *testing.T, command string) *pendingAuthorityFixture {
	t.Helper()
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	t.Setenv("COMMANDEM_PRIVACY_MODE", "standard")
	t.Setenv("COMMANDEM_CHAT_INCOGNITO", "")
	t.Setenv(permGateDiagSockEnv, "")
	policy.UnpinGlobal()
	t.Cleanup(policy.UnpinGlobal)
	owner, project := policy.GlobalPath(), filepath.Join(root, "commandem.toml")
	if err := os.MkdirAll(filepath.Dir(owner), 0700); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{owner: []byte("# synthetic readable owner policy\n"), project: []byte("[policy]\n")}
	for p, b := range files {
		if err := os.WriteFile(p, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "synthetic-project", WorkingDir: root}); err != nil {
		t.Fatal(err)
	}
	cards, events := make(chan ChatEvent, 1), make(chan ChatEvent, 32)
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	gate, err := newPermGate(func(e ChatEvent) {
		events <- e
		if e.Event == "confirm" {
			cards <- e
			<-release
		}
	}, "synthetic-project", false)
	if err != nil {
		t.Fatal(err)
	}
	gate.workingDir, gate.conversation = root, "restricted-route-conversation"
	gate.allowOverride, gate.tier = true, AutonomyStandard
	gate.policy = policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(root))
	exe, err := os.Executable()
	if err != nil {
		gate.close()
		t.Fatal(err)
	}
	settings := gate.settingsJSON(exe, true)
	if !strings.Contains(settings, "__chat-permission-hook") || !strings.Contains(settings, gate.sock) {
		gate.close()
		t.Fatal("INSTRUMENT_INVALID: real hook settings were not prepared before serving")
	}
	ctx, cancel := context.WithCancel(context.Background())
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
	f := &pendingAuthorityFixture{events: events, gate: gate, cancel: cancel, release: unblock, files: files}
	t.Cleanup(func() {
		unblock()
		cancel()
		gate.close()
		if f.hook != nil {
			_ = f.hook.Close()
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("INSTRUMENT_INVALID: owned route handlers did not join")
		}
		interactionevents.FlushApprovalJournal()
	})
	f.hook, err = net.DialTimeout("unix", gate.sock, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.hook.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	input, err := json.Marshal(map[string]string{"command": command})
	if err != nil {
		t.Fatal(err)
	}
	id := "restricted-route-" + randomNonce()
	if err := json.NewEncoder(f.hook).Encode(hookPayload{Cwd: root, ToolName: "Bash", ToolUseID: id, ToolInput: input}); err != nil {
		t.Fatal(err)
	}
	select {
	case f.card = <-cards:
	case <-time.After(2 * time.Second):
		t.Fatal("INSTRUMENT_INVALID: real route hook did not publish a card")
	}
	var found bool
	f.entry, found, err = approvals.Get(id)
	if err != nil || !found || f.entry.ID != id || f.card.ConfirmID != id || f.entry.Socket != gate.sock || f.entry.Nonce == "" || f.entry.Pattern != f.card.Pattern {
		t.Fatalf("INSTRUMENT_INVALID: real route offer/card mismatch: found=%v err=%v", found, err)
	}
	gate.mu.Lock()
	o := gate.offers[id]
	f.actions = append([]policy.GrantAction(nil), gate.sharedPending[id]...)
	valid := o != nil && o.phase == pendingOffered && o.nonce == f.entry.Nonce && o.rawPattern == command && o.pattern == f.card.Pattern && reflect.DeepEqual(o.actions, f.actions) && gate.pending[id] == o.ch
	gate.mu.Unlock()
	if !valid || len(f.actions) != 1 || f.actions[0].Kind != "command" || f.actions[0].Resource != command {
		t.Fatal("INSTRUMENT_INVALID: published offer lost its exact server command/action")
	}
	return f
}

func restrictedRouteDecisionWithEOF(t *testing.T, f *pendingAuthorityFixture, scope string) permDecision {
	t.Helper()
	conn, err := net.DialTimeout("unix", f.gate.sock, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := json.NewEncoder(conn).Encode(map[string]string{"type": "decision", "id": f.entry.ID, "nonce": f.entry.Nonce, "decision": "allow", "scope": scope, "pattern": f.entry.Pattern}); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	line, err := reader.ReadBytes('\n')
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: route ACK frame: %v", err)
	}
	var ack permDecision
	if err := json.Unmarshal(line, &ack); err != nil {
		t.Fatalf("INSTRUMENT_INVALID: route ACK JSON: %v", err)
	}
	rest, err := io.ReadAll(reader)
	if err != nil || len(rest) != 0 {
		t.Fatalf("INSTRUMENT_INVALID: route ACK did not close at EOF: bytes=%d err=%v", len(rest), err)
	}
	if ack.Decision != "ok" && ack.Decision != "deny" {
		t.Fatalf("INSTRUMENT_INVALID: unexpected route ACK: %+v", ack)
	}
	f.gate.mu.Lock()
	o := f.gate.offers[f.entry.ID]
	completed := o != nil && o.phase == pendingCompleted && o.finished && f.gate.pending[f.entry.ID] == nil
	f.gate.mu.Unlock()
	if !completed {
		t.Fatal("INSTRUMENT_INVALID: socket decision did not claim and complete the published offer")
	}
	select {
	case <-o.done:
	default:
		t.Fatal("INSTRUMENT_INVALID: claimed route finalizer has not completed")
	}
	return ack
}

func TestRestrictedActionPersistentSaveUsesRestrictedRoute(t *testing.T) {
	for _, scope := range []string{"project", "global"} {
		for _, tc := range []struct {
			name, command, inner string
			ordinary             bool
		}{
			{"raw_hard_floor", "ssh fixture-host", "ssh fixture-host", false},
			{"raw_elevated", "git push origin main", "git push origin main", false},
			{"ordinary_exact", "printf synthetic", "", true},
			{"recognized_wrapper_hard_floor", "sh -c 'ssh fixture-host'", "ssh fixture-host", false},
			{"late_segment_elevated", "printf synthetic && git push origin main", "git push origin main", false},
		} {
			t.Run(scope+"/"+tc.name, func(t *testing.T) {
				f := newRestrictedRouteAuthorityFixture(t, tc.command)
				if f.gate.tier != AutonomyStandard {
					t.Fatal("INSTRUMENT_INVALID: route fixture is not standard tier")
				}
				if tc.inner != "" {
					found := false
					for _, candidate := range codexDenyCandidates(tc.command) {
						found = found || candidate == tc.inner
					}
					_, hard := MatchFloorTool("Bash", tc.inner)
					_, elevated := MatchElevatedTool("Bash", tc.inner)
					if !found || !hard && !elevated {
						t.Fatal("INSTRUMENT_INVALID: existing candidate expansion did not recognize the restricted inner command")
					}
				}
				t.Logf("ROUTE_OBSERVATION: scope=%s raw_route=%s raw_restricted=%v inner=%q", scope, scopedAllowRoute(tc.command, scope), grantsRestricted(f.actions), tc.inner)
				seed, err := policy.GrantCommand(f.gate.workingDir, f.gate.workingDir, "printf preserved-seed")
				if err != nil || len(seed) != 1 {
					t.Fatalf("INSTRUMENT_INVALID: seed action: %v", err)
				}
				if err := policy.AddGrant(f.gate.project, f.gate.conversation, "claude", "project", seed); err != nil {
					t.Fatal(err)
				}
				before, err := os.ReadFile(policy.GrantsPath())
				if err != nil {
					t.Fatal(err)
				}
				beforeDoc, err := policy.ReadGrants()
				if err != nil || len(beforeDoc.Grants) != 1 {
					t.Fatalf("INSTRUMENT_INVALID: unrelated seed grant absent: %v", err)
				}
				ack := restrictedRouteDecisionWithEOF(t, f, scope)
				// The original hook is still at the publication barrier. Inspect actual
				// durable bytes at the ACK before allowing its terminal response.
				after, err := os.ReadFile(policy.GrantsPath())
				if err != nil {
					t.Fatal(err)
				}
				afterDoc, err := policy.ReadGrants()
				if err != nil {
					t.Fatal(err)
				}
				if len(afterDoc.Grants) < 1 || !reflect.DeepEqual(afterDoc.Grants[0], beforeDoc.Grants[0]) {
					t.Error("UNRELATED_GRANT_CHANGED_AT_SAVE_ACK")
				}
				wantTerminal := "deny"
				if ack.Decision == "ok" {
					wantTerminal = "allow"
				}
				if tc.ordinary {
					if ack.Decision != "ok" {
						t.Errorf("HEALTHY_ORDINARY_SAVE_REFUSED: %+v", ack)
					}
					if len(afterDoc.Grants) != 2 {
						t.Errorf("HEALTHY_ORDINARY_GRANT_NOT_SAVED: count=%d", len(afterDoc.Grants))
					} else {
						grant := afterDoc.Grants[1]
						wantProject := f.gate.project
						if scope == "global" {
							wantProject = ""
						}
						if grant.Scope != scope || grant.Project != wantProject || grant.Conversation != "" || grant.Provider != "claude" || !reflect.DeepEqual(grant.Actions, f.actions) {
							t.Errorf("ORDINARY_SAVE_CHANGED_FROZEN_ACTION_OR_SCOPE: %+v", grant)
						}
					}
				} else {
					if ack.Decision != "deny" || !strings.Contains(ack.Reason, "persistent approval temporarily unavailable") || !strings.Contains(ack.Reason, "Allow for this session") {
						t.Errorf("RESTRICTED_PERSISTENT_SAVE_NOT_NAMED_REFUSAL: decision=%q reason=%q", ack.Decision, ack.Reason)
					}
					if string(after) != string(before) {
						t.Error("RESTRICTED_PERSISTENT_SAVE_USED_ORDINARY_GRANT_STORE")
					}
				}
				for p, b := range f.files {
					if got, err := os.ReadFile(p); err != nil || string(got) != string(b) {
						t.Errorf("PERSISTENT_SAVE_CHANGED_OWNER_OR_PROJECT_POLICY: %s err=%v", p, err)
					}
				}
				f.gate.mu.Lock()
				ordinary, floor := len(f.gate.sessionAllows), len(f.gate.sessionFloorAllows)
				f.gate.mu.Unlock()
				if ordinary != 0 || floor != 0 {
					t.Errorf("PERSISTENT_SAVE_CHANGED_SESSION_AUTHORITY: ordinary=%d floor=%d", ordinary, floor)
				}
				extraPendingTerminal(t, f, wantTerminal)
			})
		}
	}
}

// Floor wins across all recognized candidates, including a later SSH action
// after an initially elevated git push. Elevated actions remain grants only
// for session scope; this table does not redefine that existing contract.
func TestRestrictedActionRouteUsesMostRestrictiveRecognizedCandidate(t *testing.T) {
	for _, tc := range []struct {
		name, command   string
		floor, elevated bool
	}{
		{"ordinary", "printf synthetic", false, false},
		{"raw_hard_floor", "ssh fixture-host", true, false},
		{"raw_elevated", "git push origin main", false, true},
		{"wrapped_hard_floor", "sh -c 'ssh fixture-host'", true, false},
		{"late_hard_floor", "printf synthetic && ssh fixture-host", true, false},
		{"wrapped_elevated", "sh -c 'git push origin main'", false, true},
		{"late_elevated", "printf synthetic && git push origin main", false, true},
		{"elevated_then_hard_floor", "git push origin main && ssh fixture-host", true, true},
		{"hard_floor_then_elevated", "ssh fixture-host && git push origin main", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, scope := range []string{"session", "project", "global"} {
				t.Run(scope, func(t *testing.T) {
					want := "grant"
					if tc.floor || tc.elevated && scope != "session" {
						want = "alwaysAllow"
					}
					if got := scopedAllowRoute(tc.command, scope); got != want {
						t.Errorf("RESTRICTED_ROUTE_MISCLASSIFIED: got=%s want=%s command=%q scope=%s", got, want, tc.command, scope)
					}
					got := grantsRestricted([]policy.GrantAction{{Kind: "command", Resource: tc.command, Directory: "."}})
					if got != (tc.floor || tc.elevated) {
						t.Errorf("RESTRICTED_GRANT_CLASSIFICATION_LOST: got=%v command=%q", got, tc.command)
					}
				})
			}
		})
	}
	t.Run("file_action_is_not_a_command", func(t *testing.T) {
		if grantsRestricted([]policy.GrantAction{{Kind: "file.write", Resource: "ssh fixture-host"}}) {
			t.Error("file action was reinterpreted as a shell command")
		}
	})
}

const restrictedSessionReuseResponseLimit = 5 * time.Second

// A terminal reply and its EOF, rather than an arbitrary sleep, delimit this
// second-hook observation. Every matching confirm event increments the counter;
// a surprising card is declined over its real nonce socket so the control joins.
func restrictedSessionObserveSecondHook(t *testing.T, f *pendingAuthorityFixture, command string) {
	t.Helper()
	conn, err := net.DialTimeout("unix", f.gate.sock, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.SetDeadline(time.Now().Add(restrictedSessionReuseResponseLimit)); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	input, err := json.Marshal(map[string]string{"command": command})
	if err != nil {
		conn.Close()
		t.Fatal(err)
	}
	id := "restricted-session-second-" + randomNonce()
	if err := json.NewEncoder(conn).Encode(hookPayload{Cwd: f.gate.workingDir, ToolName: "Bash", ToolUseID: id, ToolInput: input}); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	type outcome struct {
		answer   permDecision
		err      error
		trailing int
	}
	terminal := make(chan outcome, 1)
	go func() {
		r := bufio.NewReader(conn)
		line, err := r.ReadBytes('\n')
		var answer permDecision
		if err == nil {
			err = json.Unmarshal(line, &answer)
		}
		rest, eofErr := io.ReadAll(r)
		if err == nil {
			err = eofErr
		}
		conn.Close()
		terminal <- outcome{answer, err, len(rest)}
	}()
	joined := false
	defer func() {
		if !joined {
			f.release()
			f.cancel()
			f.gate.close()
			conn.Close()
			select {
			case <-terminal:
			case <-time.After(restrictedSessionReuseResponseLimit):
				t.Error("INSTRUMENT_INVALID: second-hook reader did not join")
			}
		}
	}()
	cardCount := 0
	decline := func(e ChatEvent) {
		cardCount++
		if cardCount > 1 {
			return
		}
		entry, found, err := approvals.Get(id)
		if err != nil || !found || entry.ID != id || entry.Socket != f.gate.sock || entry.Nonce == "" || entry.Pattern != e.Pattern {
			t.Fatalf("INSTRUMENT_INVALID: second-hook real card/nonce missing: %v", err)
		}
		f.gate.mu.Lock()
		o := f.gate.offers[id]
		valid := o != nil && o.phase == pendingOffered && o.nonce == entry.Nonce && reflect.DeepEqual(o.actions, f.actions)
		f.gate.mu.Unlock()
		if !valid {
			t.Fatal("INSTRUMENT_INVALID: second-hook card lacks its exact live offer")
		}
		decision, err := net.DialTimeout("unix", f.gate.sock, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if err := decision.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
			decision.Close()
			t.Fatal(err)
		}
		if err := json.NewEncoder(decision).Encode(map[string]string{"type": "decision", "id": id, "nonce": entry.Nonce, "decision": "deny", "reason": "declined unexpected second-hook card in owned session control"}); err != nil {
			decision.Close()
			t.Fatal(err)
		}
		reader := bufio.NewReader(decision)
		line, err := reader.ReadBytes('\n')
		var ack permDecision
		if err == nil {
			err = json.Unmarshal(line, &ack)
		}
		rest, eofErr := io.ReadAll(reader)
		decision.Close()
		if err != nil || eofErr != nil || len(rest) != 0 || ack.Decision != "ok" {
			t.Fatalf("INSTRUMENT_INVALID: second-hook decline ACK/EOF: ack=%+v bytes=%d err=%v eof=%v", ack, len(rest), err, eofErr)
		}
		f.gate.mu.Lock()
		completed := o.phase == pendingCompleted && o.finished
		f.gate.mu.Unlock()
		if !completed {
			t.Fatal("INSTRUMENT_INVALID: second-hook decline did not complete its claim")
		}
	}
	start := time.Now()
	deadline := time.NewTimer(restrictedSessionReuseResponseLimit)
	defer deadline.Stop()
	var got outcome
wait:
	for {
		select {
		case e := <-f.events:
			if e.Event == "confirm" && e.ConfirmID == id {
				decline(e)
			}
		case got = <-terminal:
			joined = true
			break wait
		case <-deadline.C:
			t.Fatal("INSTRUMENT_INVALID: second-hook response exceeded named observation limit")
		}
	}
drain:
	for {
		select {
		case e := <-f.events:
			if e.Event == "confirm" && e.ConfirmID == id {
				decline(e)
			}
		default:
			break drain
		}
	}
	if got.err != nil || got.trailing != 0 {
		t.Fatalf("INSTRUMENT_INVALID: second-hook terminal JSON/EOF: bytes=%d err=%v", got.trailing, got.err)
	}
	t.Logf("SESSION_SECOND_HOOK: observation_limit=%s elapsed=%s card_count=%d decision=%q reason=%q", restrictedSessionReuseResponseLimit, time.Since(start), cardCount, got.answer.Decision, got.answer.Reason)
	if cardCount != 0 || got.answer.Decision != "allow" {
		t.Errorf("SESSION_CHOICE_NOT_REUSED_BY_SECOND_HOOK: cards=%d decision=%q reason=%q", cardCount, got.answer.Decision, got.answer.Reason)
	}
}

// Session consent for an exact floor operation is memory-only and retains its
// floor disclosure; a recognized inner SSH cannot become an ordinary grant or
// the ordinary session cache merely because its raw text starts with a shell.
func TestRestrictedSessionSaveKeepsFloorAuthorityMemoryOnly(t *testing.T) {
	for _, tc := range []struct {
		name, command, inner string
		floor                bool
	}{
		{"raw_hard_floor", "ssh fixture-host", "ssh fixture-host", true},
		{"recognized_wrapper_hard_floor", "sh -c 'ssh fixture-host'", "ssh fixture-host", true},
		{"late_hard_floor", "printf synthetic && ssh fixture-host", "ssh fixture-host", true},
		{"elevated_then_hard_floor", "git push origin main && ssh fixture-host", "ssh fixture-host", true},
		{"raw_elevated", "git push origin main", "git push origin main", false},
		{"ordinary_exact", "printf synthetic", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRestrictedRouteAuthorityFixture(t, tc.command)
			if tc.inner != "" {
				found := false
				for _, c := range codexDenyCandidates(tc.command) {
					found = found || c == tc.inner
				}
				if !found {
					t.Fatal("INSTRUMENT_INVALID: existing candidate expansion lost the intended inner action")
				}
				if tc.floor {
					if _, ok := MatchFloorTool("Bash", tc.inner); !ok {
						t.Fatal("INSTRUMENT_INVALID: inner action is not a hard floor")
					}
				}
			}
			seed, err := policy.GrantCommand(f.gate.workingDir, f.gate.workingDir, "printf preserved-session-seed")
			if err != nil || len(seed) != 1 {
				t.Fatalf("INSTRUMENT_INVALID: seed action: %v", err)
			}
			if err := policy.AddGrant(f.gate.project, f.gate.conversation, "claude", "project", seed); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(policy.GrantsPath())
			if err != nil {
				t.Fatal(err)
			}
			beforeDoc, err := policy.ReadGrants()
			if err != nil || len(beforeDoc.Grants) != 1 {
				t.Fatalf("INSTRUMENT_INVALID: unrelated seed absent: %v", err)
			}
			ack := restrictedRouteDecisionWithEOF(t, f, "session")
			if ack.Decision != "ok" {
				t.Errorf("HEALTHY_SESSION_CONSENT_REFUSED: %+v", ack)
			}
			after, err := os.ReadFile(policy.GrantsPath())
			if err != nil {
				t.Fatal(err)
			}
			afterDoc, err := policy.ReadGrants()
			if err != nil {
				t.Fatal(err)
			}
			f.gate.mu.Lock()
			ordinary := append([]string(nil), f.gate.sessionAllows...)
			floor := append([]string(nil), f.gate.sessionFloorAllows...)
			f.gate.mu.Unlock()
			if tc.floor {
				if string(after) != string(before) {
					t.Error("FLOOR_SESSION_CONSENT_WROTE_ORDINARY_GRANT_STORE")
				}
				if len(ordinary) != 0 || !reflect.DeepEqual(floor, []string{tc.command}) {
					t.Errorf("FLOOR_SESSION_CONSENT_LOST_MEMORY_ONLY_CLASSIFICATION: ordinary=%q floor=%q", ordinary, floor)
				}
				floorDisclosure := false
			drain:
				for {
					select {
					case e := <-f.events:
						if e.Event == "message" && e.Role == "system" && strings.Contains(e.Text, tc.command) && strings.Contains(e.Text, "lifts a HARD guardrail; disclosed, session-only") {
							floorDisclosure = true
						}
					default:
						break drain
					}
				}
				// The joined finalizer emits this notice before writing the decision ACK.
				if !floorDisclosure {
					t.Error("FLOOR_SESSION_CONSENT_LOST_HARD_FLOOR_DISCLOSURE")
				}
			} else {
				if len(ordinary) != 0 || len(floor) != 0 {
					t.Errorf("ORDINARY_SESSION_CONSENT_CHANGED_FLOOR_CACHE: ordinary=%q floor=%q", ordinary, floor)
				}
				if len(afterDoc.Grants) != 2 {
					t.Errorf("HEALTHY_EXACT_SESSION_GRANT_NOT_SAVED: count=%d", len(afterDoc.Grants))
				} else {
					g := afterDoc.Grants[1]
					if g.Scope != "session" || g.Project != f.gate.project || g.Conversation != f.gate.conversation || !reflect.DeepEqual(g.Actions, f.actions) {
						t.Errorf("HEALTHY_SESSION_GRANT_CHANGED_EXACT_ACTION: %+v", g)
					}
				}
			}
			if len(afterDoc.Grants) < 1 || !reflect.DeepEqual(beforeDoc.Grants[0], afterDoc.Grants[0]) {
				t.Error("UNRELATED_SESSION_SEED_GRANT_CHANGED")
			}
			for path, want := range f.files {
				if got, err := os.ReadFile(path); err != nil || string(got) != string(want) {
					t.Errorf("SESSION_CHOICE_CHANGED_OWNER_OR_REPOSITORY_POLICY: %s err=%v", path, err)
				}
			}
			wantTerminal := "allow"
			if ack.Decision == "deny" {
				wantTerminal = "deny"
			}
			extraPendingTerminal(t, f, wantTerminal)
			if ack.Decision == "ok" {
				restrictedSessionObserveSecondHook(t, f, tc.command)
				if tc.floor {
					finalBytes, err := os.ReadFile(policy.GrantsPath())
					if err != nil || string(finalBytes) != string(before) {
						t.Errorf("FLOOR_SESSION_SECOND_HOOK_TOUCHED_ORDINARY_GRANT_STORE: %v", err)
					}
				}
			}
		})
	}
}
