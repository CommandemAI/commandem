package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/policy"
)

type pendingAuthorityFixture struct {
	events  chan ChatEvent
	gate    *permGate
	hook    net.Conn
	entry   approvals.Entry
	card    ChatEvent
	cancel  context.CancelFunc
	release func()
	files   map[string][]byte
	actions []policy.GrantAction
}

func newPendingAuthorityFixture(t *testing.T) *pendingAuthorityFixture {
	t.Helper()
	return newPendingAuthorityFixtureWithTimeout(t, 0)
}

func newPendingAuthorityFixtureWithTimeout(t *testing.T, timeout time.Duration) *pendingAuthorityFixture {
	t.Helper()
	return newPendingAuthorityFixtureCommand(t, timeout, "printf synthetic", false)
}

func newPendingAuthorityFixtureCommand(t *testing.T, timeout time.Duration, command string, override bool) *pendingAuthorityFixture {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv(permGateDiagSockEnv, "")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	root := t.TempDir()
	owner := policy.GlobalPath()
	if err := os.MkdirAll(filepath.Dir(owner), 0700); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(root, "commandem.toml")
	for path, data := range map[string]string{owner: "# synthetic owner policy\n", manifest: "[policy]\n"} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	presented := make(chan ChatEvent, 1)
	events := make(chan ChatEvent, 32)
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	gate, err := newPermGate(func(e ChatEvent) {
		events <- e
		if e.Event == "confirm" {
			presented <- e
			<-release // actual publication is complete; hook has not read its channel
		}
	}, "synthetic-project", false)
	if err != nil {
		t.Fatal(err)
	}
	gate.approvalTimeout = timeout // assigned before any handler starts
	gate.allowOverride = override
	gate.workingDir, gate.conversation = root, "synthetic-conversation"
	gate.policy = policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(root))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		var handlers sync.WaitGroup
		defer handlers.Wait()
		for {
			c, err := gate.ln.Accept()
			if err != nil {
				return
			}
			handlers.Add(1)
			go func(c net.Conn) {
				defer handlers.Done()
				gate.handle(ctx, c)
			}(c)
		}
	}()
	f := &pendingAuthorityFixture{events: events, gate: gate, cancel: cancel, release: unblock, files: map[string][]byte{}}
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
			t.Error("INSTRUMENT_INVALID: owned gate handlers did not join")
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
	rawCommand, err := json.Marshal(map[string]string{"command": command})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewEncoder(f.hook).Encode(hookPayload{Cwd: root, ToolName: "Bash", ToolUseID: "synthetic-live-offer", ToolInput: rawCommand}); err != nil {
		t.Fatal(err)
	}
	select {
	case f.card = <-presented:
	case <-time.After(2 * time.Second):
		t.Fatal("INSTRUMENT_INVALID: real hook did not publish a card")
	}
	var found bool
	f.entry, found, err = approvals.Get(f.card.ConfirmID)
	if err != nil || !found || f.entry.ID != "synthetic-live-offer" || f.entry.Socket != gate.sock || f.entry.Nonce == "" || f.entry.Pattern == "" || f.card.Pattern != f.entry.Pattern {
		t.Fatalf("INSTRUMENT_INVALID: real server offer missing/mismatched: found=%v err=%v", found, err)
	}
	gate.mu.Lock()
	pending := gate.pending[f.entry.ID]
	f.actions = append([]policy.GrantAction(nil), gate.sharedPending[f.entry.ID]...)
	gate.mu.Unlock()
	if pending == nil || len(f.actions) != 1 || f.actions[0].Kind != "command" || f.actions[0].Resource != command {
		t.Fatal("INSTRUMENT_INVALID: live channel/action offer was not delivered")
	}
	for _, path := range []string{owner, manifest} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		f.files[path] = data
	}
	return f
}

func pendingAuthorityDecision(t *testing.T, f *pendingAuthorityFixture, id, nonce, scope, pattern string) permDecision {
	t.Helper()
	c, err := net.DialTimeout("unix", f.gate.sock, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := json.NewEncoder(c).Encode(map[string]string{"type": "decision", "id": id, "nonce": nonce, "decision": "allow", "scope": scope, "pattern": pattern}); err != nil {
		t.Fatal(err)
	}
	return pendingAuthorityRead(t, c)
}

func pendingAuthorityRead(t *testing.T, c net.Conn) permDecision {
	t.Helper()
	line, err := bufio.NewReader(c).ReadBytes('\n')
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: owned socket reply: %v", err)
	}
	var answer permDecision
	if err := json.Unmarshal(line, &answer); err != nil {
		t.Fatalf("INSTRUMENT_INVALID: unreadable owned socket reply: %v", err)
	}
	return answer
}

func pendingAuthorityCheck(t *testing.T, f *pendingAuthorityFixture, wantGrants int) {
	t.Helper()
	f.gate.mu.Lock()
	ordinary := append([]string(nil), f.gate.sessionAllows...)
	floor := append([]string(nil), f.gate.sessionFloorAllows...)
	f.gate.mu.Unlock()
	if len(ordinary) != 0 || len(floor) != 0 {
		t.Errorf("unapproved session authority changed: ordinary_count=%d floor_count=%d", len(ordinary), len(floor))
	}
	doc, err := policy.ReadGrants()
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: read owned permission store: %v", err)
	}
	if len(doc.Grants) != wantGrants {
		t.Errorf("grant count = %d, want %d", len(doc.Grants), wantGrants)
	}
	for _, grant := range doc.Grants {
		if grant.Scope != "project" || grant.Project != "synthetic-project" || !reflect.DeepEqual(grant.Actions, f.actions) {
			t.Error("persisted grant does not match the actual server action offer")
		}
	}
	for path, before := range f.files {
		after, err := os.ReadFile(path)
		if err != nil || string(after) != string(before) {
			t.Errorf("unapproved policy mutation at owned fixture path: err=%v", err)
		}
	}
}

func TestPendingSocketDecisionRequiresLiveAuthenticatedOffer(t *testing.T) {
	for _, arm := range []string{"unknown_id_missing_nonce", "live_id_wrong_nonce", "live_id_missing_nonce", "healthy_real_offer"} {
		t.Run(arm, func(t *testing.T) {
			f := newPendingAuthorityFixture(t)
			id, nonce, scope, pattern := f.entry.ID, f.entry.Nonce, "session", "ssh fixture-host"
			wantGrants, wantHook := 0, "deny"
			switch arm {
			case "unknown_id_missing_nonce":
				id, nonce = "synthetic-unknown-id", ""
			case "live_id_wrong_nonce":
				nonce = "synthetic-wrong-nonce"
			case "live_id_missing_nonce":
				nonce = ""
			case "healthy_real_offer":
				scope, pattern, wantGrants, wantHook = "project", f.entry.Pattern, 1, "allow"
			}
			answer := pendingAuthorityDecision(t, f, id, nonce, scope, pattern)
			if arm == "healthy_real_offer" {
				if answer.Decision != "ok" {
					t.Errorf("healthy actual offer not acknowledged: %q", answer.Decision)
				}
			} else {
				if answer.Decision != "deny" || answer.Reason == "" {
					t.Error("invalid offer was not refused with a named reason")
				}
				f.gate.mu.Lock()
				stillPending := f.gate.pending[f.entry.ID] != nil
				f.gate.mu.Unlock()
				if !stillPending {
					t.Error("invalid decision consumed the unrelated real offer")
				}
			}
			pendingAuthorityCheck(t, f, wantGrants)
			if arm != "healthy_real_offer" {
				f.gate.resolve(f.entry.ID, "deny", "synthetic fixture cleanup", "", "")
			}
			f.release()
			if hook := pendingAuthorityRead(t, f.hook); hook.Decision != wantHook {
				t.Errorf("real hook decision = %q, want %q", hook.Decision, wantHook)
			}
		})
	}
}

func TestPendingSocketDecisionPersistsAtMostOnce(t *testing.T) {
	for _, attempts := range []int{1, 2} {
		name := "one_valid_decision"
		if attempts == 2 {
			name = "duplicate_while_hook_is_barrier_held"
		}
		t.Run(name, func(t *testing.T) {
			f := newPendingAuthorityFixture(t)
			first := pendingAuthorityDecision(t, f, f.entry.ID, f.entry.Nonce, "project", f.entry.Pattern)
			if first.Decision != "ok" {
				t.Fatalf("INSTRUMENT_INVALID: first actual offer not acknowledged: %q", first.Decision)
			}
			pendingAuthorityCheck(t, f, 1)
			if attempts == 2 {
				// The real hook is still inside emit(confirm), before selecting
				// its buffered decision. No timing or expiration race is needed.
				_ = pendingAuthorityDecision(t, f, f.entry.ID, f.entry.Nonce, "project", f.entry.Pattern)
				pendingAuthorityCheck(t, f, 1)
			}
			f.release()
			if hook := pendingAuthorityRead(t, f.hook); hook.Decision != "allow" {
				t.Errorf("real hook decision = %q, want allow", hook.Decision)
			}
		})
	}
}

func extraPendingTerminal(t *testing.T, f *pendingAuthorityFixture, want string) permDecision {
	t.Helper()
	f.release()
	reader := bufio.NewReader(f.hook)
	line, err := reader.ReadBytes('\n')
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: terminal frame: %v", err)
	}
	var answer permDecision
	if err := json.Unmarshal(line, &answer); err != nil {
		t.Fatalf("INSTRUMENT_INVALID: terminal JSON: %v", err)
	}
	if answer.Decision != want {
		t.Fatalf("terminal decision = %q, want %q", answer.Decision, want)
	}
	// handle's final conn.Close follows its pending cleanup. EOF, not a sleep,
	// proves this original hook completed before the attempted late decision.
	trailing, err := io.ReadAll(reader)
	if err != nil || len(trailing) != 0 {
		t.Fatalf("INSTRUMENT_INVALID: original hook did not reach clean EOF: bytes=%d err=%v", len(trailing), err)
	}
	f.gate.mu.Lock()
	pending := f.gate.pending[f.entry.ID] != nil
	_, shared := f.gate.sharedPending[f.entry.ID]
	f.gate.mu.Unlock()
	if pending || shared {
		t.Fatalf("INSTRUMENT_INVALID: terminal hook still owns pending=%v shared=%v", pending, shared)
	}
	return answer
}

func extraPendingRefused(t *testing.T, answer permDecision) {
	t.Helper()
	if answer.Decision != "deny" || answer.Reason == "" {
		t.Errorf("late/cross-gate offer was not refused with a named reason: decision=%q", answer.Decision)
	}
}

func TestPendingSocketReplayAfterResolveCannotCreateAuthority(t *testing.T) {
	for _, arm := range []string{"retained_valid_nonce", "missing_nonce_opposite"} {
		t.Run(arm, func(t *testing.T) {
			f := newPendingAuthorityFixture(t)
			first := pendingAuthorityDecision(t, f, f.entry.ID, f.entry.Nonce, "project", f.entry.Pattern)
			if first.Decision != "ok" {
				t.Fatalf("INSTRUMENT_INVALID: real offer not accepted: %q", first.Decision)
			}
			pendingAuthorityCheck(t, f, 1)
			extraPendingTerminal(t, f, "allow")
			nonce := f.entry.Nonce
			if arm == "missing_nonce_opposite" {
				nonce = ""
			}
			late := pendingAuthorityDecision(t, f, f.entry.ID, nonce, "session", "ssh fixture-host")
			extraPendingRefused(t, late)
			pendingAuthorityCheck(t, f, 1)
		})
	}
}

func TestPendingSocketExpiredOfferCannotCreateAuthority(t *testing.T) {
	f := newPendingAuthorityFixtureWithTimeout(t, 20*time.Millisecond)
	answer := extraPendingTerminal(t, f, "deny")
	if !strings.Contains(answer.Reason, "timed out") {
		t.Fatalf("INSTRUMENT_INVALID: actual expiry not delivered: %q", answer.Reason)
	}
	pendingAuthorityCheck(t, f, 0)
	extraPendingRefused(t, pendingAuthorityDecision(t, f, f.entry.ID, f.entry.Nonce, "session", "ssh fixture-host"))
	pendingAuthorityCheck(t, f, 0)
}

func TestPendingSocketOfferCannotBorrowAnotherGate(t *testing.T) {
	f := newPendingAuthorityFixture(t) // Gate A's actual published offer
	other, err := newPermGate(func(ChatEvent) {}, "other-project", false)
	if err != nil {
		t.Fatal(err)
	}
	other.workingDir, other.conversation = t.TempDir(), "other-conversation"
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	// One actual accepted decision connection, joined explicitly. No fabricated
	// pending map or nonce is installed in this second gate.
	go func() {
		defer close(done)
		conn, err := other.ln.Accept()
		if err == nil {
			other.handle(ctx, conn)
		}
	}()
	t.Cleanup(func() {
		cancel()
		other.close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("INSTRUMENT_INVALID: second owned gate handler did not join")
		}
	})
	copyOfOffer := &pendingAuthorityFixture{gate: other}
	extraPendingRefused(t, pendingAuthorityDecision(t, copyOfOffer, f.entry.ID, f.entry.Nonce, "session", "ssh fixture-host"))
	other.mu.Lock()
	ordinary, floor := len(other.sessionAllows), len(other.sessionFloorAllows)
	other.mu.Unlock()
	if ordinary != 0 || floor != 0 {
		t.Errorf("another gate borrowed offer authority: ordinary=%d floor=%d", ordinary, floor)
	}
	pendingAuthorityCheck(t, f, 0)
	f.gate.resolve(f.entry.ID, "deny", "synthetic cleanup", "", "")
	extraPendingTerminal(t, f, "deny")
}

// Exercise the existing trusted stdin router, not a new claim API. Decision
// lines hit its early control branch, so nil sidecar/turn machinery is unused.
func extraPendingStdin(t *testing.T, f *pendingAuthorityFixture, attempts int, scope, pattern string) {
	t.Helper()
	line, err := json.Marshal(decisionLine{ConfirmID: f.entry.ID, Decision: "allow", Scope: scope, Pattern: pattern})
	if err != nil {
		t.Fatal(err)
	}
	var input strings.Builder
	for i := 0; i < attempts; i++ {
		input.Write(line)
		input.WriteByte('\n')
	}
	turns := make(chan []byte, 1)
	classifyInput(context.Background(), strings.NewReader(input.String()), f.gate, func(ChatEvent) {}, new(atomic.Int32), turns, nil,
		ChatOpts{approvalConversation: f.gate.conversation}, make(chan struct{}), io.Discard, new(sync.Mutex), nil, nil, nil, nil, nil, nil)
	if _, ok := <-turns; ok {
		t.Fatal("INSTRUMENT_INVALID: decision input escaped as a user turn")
	}
}

func TestPendingTrustedStdinPersistsAtMostOnce(t *testing.T) {
	for _, attempts := range []int{1, 2} {
		name := "one_real_offer"
		if attempts == 2 {
			name = "duplicate_real_offer"
		}
		t.Run(name, func(t *testing.T) {
			f := newPendingAuthorityFixture(t)
			extraPendingStdin(t, f, attempts, "project", f.entry.Pattern)
			pendingAuthorityCheck(t, f, 1)
			extraPendingTerminal(t, f, "allow")
		})
	}
}

func TestPendingTrustedStdinAfterShutdownCannotCreateAuthority(t *testing.T) {
	f := newPendingAuthorityFixture(t)
	f.gate.close()
	extraPendingTerminal(t, f, "deny")
	extraPendingStdin(t, f, 1, "session", "ssh fixture-host")
	pendingAuthorityCheck(t, f, 0)
}

func TestPendingCancelledRequestCannotCreateAuthority(t *testing.T) {
	f := newPendingAuthorityFixture(t)
	f.cancel() // actual callback context canceled while confirmation is barrier-held
	answer := pendingAuthorityDecision(t, f, f.entry.ID, f.entry.Nonce, "project", f.entry.Pattern)
	extraPendingRefused(t, answer)
	pendingAuthorityCheck(t, f, 0)
	extraPendingTerminal(t, f, "deny")
}

func TestPendingChangedOfferCannotCreateAuthority(t *testing.T) {
	f := newPendingAuthorityFixture(t)
	answer := pendingAuthorityDecision(t, f, f.entry.ID, f.entry.Nonce, "session", "ssh fixture-host")
	extraPendingRefused(t, answer)
	pendingAuthorityCheck(t, f, 0)
	f.gate.resolve(f.entry.ID, "deny", "synthetic cleanup", "", "")
	extraPendingTerminal(t, f, "deny")
}

// This tests an ordinary server-offered command only. Never replace it with a
// persistent floor pattern: legacy alwaysAllow reexecs os.Executable, which is
// the test runner here. The unsafe floor writer is not exercised by this sample.
func TestPendingGrantStoreFailureDeniesWithoutAuthorityWidening(t *testing.T) {
	f := newPendingAuthorityFixture(t)
	path := policy.GrantsPath()
	future, err := json.MarshalIndent(policy.GrantDoc{Version: 2, Grants: []policy.Grant{}}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, future, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := policy.ReadGrants(); err == nil {
		t.Fatal("INSTRUMENT_INVALID: future permission version was not refused")
	}
	// Publication preceded planting the future file, so an actual live offer is
	// now delivered to the real failing AddGrant path, not denied before a card.
	answer := pendingAuthorityDecision(t, f, f.entry.ID, f.entry.Nonce, "project", f.entry.Pattern)
	if answer.Decision != "deny" || answer.Reason == "" {
		t.Error("failed save did not return a named denial")
	}
	pendingAuthorityNoMemoryOrPolicyChange(t, f)
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(future) {
		t.Errorf("future permission file changed: read_error=%v", err)
	}
	extraPendingTerminal(t, f, "deny")
	after, err = os.ReadFile(path)
	if err != nil || string(after) != string(future) {
		t.Errorf("future permission file changed after hook completion: read_error=%v", err)
	}
}

func pendingAuthorityNoMemoryOrPolicyChange(t *testing.T, f *pendingAuthorityFixture) {
	t.Helper()
	f.gate.mu.Lock()
	ordinary, floor := len(f.gate.sessionAllows), len(f.gate.sessionFloorAllows)
	f.gate.mu.Unlock()
	if ordinary != 0 || floor != 0 {
		t.Errorf("failed/rejected save widened session authority: ordinary=%d floor=%d", ordinary, floor)
	}
	for path, before := range f.files {
		after, err := os.ReadFile(path)
		if err != nil || string(after) != string(before) {
			t.Errorf("owned policy bytes changed: read_error=%v", err)
		}
	}
}

func TestPendingGrantSerializedBytesStayCompatibleAndRepeatDoesNotWrite(t *testing.T) {
	f := newPendingAuthorityFixture(t)
	var saved []byte
	var savedInfo os.FileInfo
	if !t.Run("healthy_exact_bytes_at_ack_observation", func(t *testing.T) {
		answer := pendingAuthorityDecision(t, f, f.entry.ID, f.entry.Nonce, "project", f.entry.Pattern)
		if answer.Decision != "ok" {
			t.Fatalf("INSTRUMENT_INVALID: actual healthy offer was not acknowledged: %q", answer.Decision)
		}
		var err error
		saved, err = os.ReadFile(policy.GrantsPath())
		if err != nil {
			t.Fatalf("permission file absent at acknowledgment observation: %v", err)
		}
		savedInfo, err = os.Stat(policy.GrantsPath())
		if err != nil || savedInfo.Mode().Perm() != 0600 {
			t.Fatalf("owned permission file mode/identity unavailable: %v", err)
		}
		doc, err := policy.ReadGrants()
		if err != nil || doc.Version != 1 || len(doc.Grants) != 1 {
			t.Fatalf("healthy version/count changed: version=%d count=%d read_error=%v", doc.Version, len(doc.Grants), err)
		}
		actual := doc.Grants[0]
		if len(actual.ID) != 32 || actual.CreatedAt.IsZero() {
			t.Fatal("healthy grant lacks its allocated ID or timestamp")
		}
		// Only allocated opaque ID/time come from the actual record. Every other
		// field is the old exact schema and the immutable real server action offer.
		expected := policy.GrantDoc{Version: 1, Grants: []policy.Grant{{
			ID: actual.ID, Scope: "project", Project: "synthetic-project", Conversation: "",
			Actions: append([]policy.GrantAction(nil), f.actions...), LastUsedAt: nil,
			CreatedAt: actual.CreatedAt, Provider: "claude",
		}}}
		want, err := json.MarshalIndent(expected, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if string(saved) != string(want) {
			t.Error("permission bytes at acknowledgment do not match the compatible exact grant document")
		}
		pendingAuthorityCheck(t, f, 1)
	}) {
		t.Fatal("INSTRUMENT_INVALID: healthy serialization arm failed; repeat arm was not evaluated")
	}
	t.Run("repeat_refused_without_rewrite_while_hook_held", func(t *testing.T) {
		// The first real hook still has not consumed its queued result. This
		// repetition cannot rely on expiry or timing to make a duplicate disappear.
		answer := pendingAuthorityDecision(t, f, f.entry.ID, f.entry.Nonce, "project", f.entry.Pattern)
		if answer.Decision != "deny" || answer.Reason == "" {
			t.Error("repeat consent did not return a named denial")
		}
		after, err := os.ReadFile(policy.GrantsPath())
		if err != nil || string(after) != string(saved) {
			t.Errorf("repeat changed saved grant bytes: read_error=%v", err)
		}
		info, err := os.Stat(policy.GrantsPath())
		if err != nil || !os.SameFile(savedInfo, info) || !savedInfo.ModTime().Equal(info.ModTime()) {
			t.Errorf("repeat replaced or rewrote the owned grant file: stat_error=%v", err)
		}
		pendingAuthorityCheck(t, f, 1)
	})
	extraPendingTerminal(t, f, "allow")
}

// A real rooted offer displays the shared command label. On the unchanged
// base this exact shape routes into AddGrant, NOT the recursive legacy CLI
// writer; no os.Executable child is part of this control.
func TestPendingPersistentFloorSaveIsExplicitlyRefused(t *testing.T) {
	for _, scope := range []string{"project", "global"} {
		t.Run(scope, func(t *testing.T) {
			f := newPendingAuthorityFixtureCommand(t, 0, "ssh fixture-host", true)
			if f.entry.Pattern != "command: ssh fixture-host" || scopedAllowRoute(f.entry.Pattern, scope) != "grant" {
				t.Fatal("INSTRUMENT_INVALID: safe old-base shared-label route not delivered")
			}
			answer := pendingAuthorityDecision(t, f, f.entry.ID, f.entry.Nonce, scope, f.entry.Pattern)
			if answer.Decision != "deny" || !strings.Contains(strings.ToLower(answer.Reason), "session") {
				t.Error("persistent floor save was not refused with session alternative")
			}
			pendingAuthorityCheck(t, f, 0)
			extraPendingTerminal(t, f, "deny")
		})
	}
}

func TestPendingFloorSessionConsentUsesServerCommand(t *testing.T) {
	f := newPendingAuthorityFixtureCommand(t, 0, "ssh fixture-host", true)
	answer := pendingAuthorityDecision(t, f, f.entry.ID, f.entry.Nonce, "session", f.entry.Pattern)
	if answer.Decision != "ok" {
		t.Errorf("healthy session floor consent refused: %q", answer.Decision)
	}
	f.gate.mu.Lock()
	got := append([]string(nil), f.gate.sessionFloorAllows...)
	ordinary := len(f.gate.sessionAllows)
	f.gate.mu.Unlock()
	if !reflect.DeepEqual(got, []string{"ssh fixture-host"}) || ordinary != 0 {
		t.Errorf("server floor consent was not scoped and disclosed in the floor list: floor=%v ordinary=%d", got, ordinary)
	}
	doc, err := policy.ReadGrants()
	if err != nil || len(doc.Grants) != 0 {
		t.Errorf("session floor consent became a grant-store write: count=%d err=%v", len(doc.Grants), err)
	}
	disclosed := false
	for {
		select {
		case event := <-f.events:
			if event.Event == "message" && event.Role == "system" && strings.Contains(event.Text, "HARD guardrail; disclosed, session-only") {
				disclosed = true
			}
		default:
			if !disclosed {
				t.Error("session floor consent lost its system-message disclosure")
			}
			extraPendingTerminal(t, f, "allow")
			return
		}
	}
}

type pendingReadStartedConn struct {
	net.Conn
	started chan struct{}
	once    sync.Once
}

func (c *pendingReadStartedConn) Read(p []byte) (int, error) {
	c.once.Do(func() { close(c.started) })
	return c.Conn.Read(p)
}

func TestPendingAcceptedSocketDuringShutdownGetsNamedRefusal(t *testing.T) {
	f := newPendingAuthorityFixture(t)
	server, client := net.Pipe()
	defer client.Close()
	if err := client.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.gate.handle(context.Background(), &pendingReadStartedConn{Conn: server, started: entered})
	}()
	t.Cleanup(func() {
		_ = client.Close()
		select {
		case <-done:
		case <-time.After(4 * time.Second):
			t.Error("INSTRUMENT_INVALID: accepted shutdown handler did not join")
		}
	})
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("INSTRUMENT_INVALID: decision handler did not enter read")
	}
	f.gate.close()
	extraPendingTerminal(t, f, "deny")
	if err := json.NewEncoder(client).Encode(map[string]string{"type": "decision", "id": f.entry.ID, "nonce": f.entry.Nonce, "decision": "allow", "scope": "project", "pattern": f.entry.Pattern}); err != nil {
		t.Fatal(err)
	}
	answer := pendingAuthorityRead(t, client)
	if answer.Decision != "deny" || answer.Reason == "" {
		t.Error("shutdown decision was not refused by name")
	}
	pendingAuthorityCheck(t, f, 0)
}

func TestPendingManagedDetachKeepsExplicitNonceDecision(t *testing.T) {
	managed := newApprovalLeaseFixture(t, true, time.Second)
	hook := dialHook(t, managed.gate, `{"tool_name":"Bash","tool_input":{"command":"printf synthetic-detached"},"tool_use_id":"synthetic-explicit-detached"}`)
	defer hook.Close()
	card := waitConfirm(t, managed.events)
	entry, ok, err := approvals.Get(card.ConfirmID)
	if err != nil || !ok || entry.Nonce == "" {
		t.Fatalf("INSTRUMENT_INVALID: managed offer unavailable: found=%v err=%v", ok, err)
	}
	managed.detach(t)
	f := &pendingAuthorityFixture{gate: managed.gate, hook: hook, entry: entry, release: managed.release}
	answer := pendingAuthorityDecision(t, f, entry.ID, entry.Nonce, "", "")
	if answer.Decision != "ok" {
		t.Errorf("intentional detach refused explicit nonce consent: %q", answer.Decision)
	}
	extraPendingTerminal(t, f, "allow")
}

// pendingRaceHoldWriter uses the production store lock, not a replacement writer.
// Cleanup releases it before the fixture attempts to join accepted gate writers.
func pendingRaceHoldWriter(t *testing.T) func() {
	t.Helper()
	path := policy.GrantsPath() + ".lock"
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err = filelock.Lock(f); err != nil {
		f.Close()
		t.Fatal(err)
	}
	var once sync.Once
	release := func() {
		once.Do(func() {
			if err := filelock.Unlock(f); err != nil {
				t.Error(err)
			}
			if err := f.Close(); err != nil {
				t.Error(err)
			}
		})
	}
	t.Cleanup(release)
	return release
}

type pendingRaceReply struct {
	answer permDecision
	err    error
}

// This client owns no testing.T operations in its worker. It is bounded and
// joined even when the owner test exits on an assertion.
func pendingRaceClient(t *testing.T, f *pendingAuthorityFixture, start <-chan struct{}, releaseWriter func()) <-chan pendingRaceReply {
	t.Helper()
	done := make(chan pendingRaceReply, 1)
	joined := make(chan struct{})
	go func() {
		defer close(joined)
		if start != nil {
			select {
			case <-start:
			case <-time.After(time.Second):
				done <- pendingRaceReply{err: fmt.Errorf("client launch barrier expired")}
				return
			}
		}
		c, err := net.DialTimeout("unix", f.gate.sock, time.Second)
		if err != nil {
			done <- pendingRaceReply{err: err}
			return
		}
		defer c.Close()
		if err = c.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
			done <- pendingRaceReply{err: err}
			return
		}
		err = json.NewEncoder(c).Encode(map[string]string{"type": "decision", "id": f.entry.ID, "nonce": f.entry.Nonce, "decision": "allow", "scope": "project", "pattern": f.entry.Pattern})
		var answer permDecision
		if err == nil {
			err = json.NewDecoder(c).Decode(&answer)
		}
		done <- pendingRaceReply{answer: answer, err: err}
	}()
	t.Cleanup(func() {
		releaseWriter()
		select {
		case <-joined:
		case <-time.After(4 * time.Second):
			t.Error("INSTRUMENT_INVALID: decision client did not join")
		}
	})
	return done
}

func pendingRaceReplyWithin(t *testing.T, c <-chan pendingRaceReply) permDecision {
	t.Helper()
	select {
	case r := <-c:
		if r.err != nil {
			t.Fatalf("INSTRUMENT_INVALID: owned decision client: %v", r.err)
		}
		return r.answer
	case <-time.After(2 * time.Second):
		t.Fatal("pending decision did not finish within its bound")
		return permDecision{}
	}
}

// TryLock keeps a writer incorrectly holding g.mu from hanging the test owner.
func pendingRaceObserve(t *testing.T, g *permGate, want string) {
	t.Helper()
	deadline := time.NewTimer(time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		if g.mu.TryLock() {
			match := g.closed && want == "closed"
			if want == "claimed" {
				for _, o := range g.offers {
					if o.phase == pendingClaimed {
						match = true
					}
				}
			}
			g.mu.Unlock()
			if match {
				return
			}
		}
		select {
		case <-deadline.C:
			t.Fatalf("did not observe actual %s state while writer held", want)
			return
		case <-tick.C:
		}
	}
}

func TestPendingConcurrentSocketClaimsWriteExactlyOnce(t *testing.T) {
	f := newPendingAuthorityFixture(t)
	release := pendingRaceHoldWriter(t)
	start := make(chan struct{})
	a := pendingRaceClient(t, f, start, release)
	b := pendingRaceClient(t, f, start, release)
	close(start)
	pendingRaceObserve(t, f.gate, "claimed")
	// The losing claim must refuse while the actual store writer is still held.
	var winner <-chan pendingRaceReply
	select {
	case r := <-a:
		if r.err != nil {
			t.Fatal(r.err)
		}
		extraPendingRefused(t, r.answer)
		winner = b
	case r := <-b:
		if r.err != nil {
			t.Fatal(r.err)
		}
		extraPendingRefused(t, r.answer)
		winner = a
	case <-time.After(time.Second):
		t.Fatal("second claimant did not refuse while winning writer was blocked")
	}
	release()
	if r := pendingRaceReplyWithin(t, winner); r.Decision != "ok" {
		t.Fatalf("accepted claim = %#v", r)
	}
	pendingAuthorityCheck(t, f, 1)
	extraPendingTerminal(t, f, "allow")
}

type pendingRaceHookReply struct {
	answer   permDecision
	trailing int
	err      error
}

// The original hook stream is read once, on an owned worker. No testing.T call
// occurs there. EOF proves handler cleanup, as in extraPendingTerminal.
func pendingRaceHookReader(t *testing.T, f *pendingAuthorityFixture, releaseWriter func()) <-chan pendingRaceHookReply {
	t.Helper()
	replies := make(chan pendingRaceHookReply, 1)
	joined := make(chan struct{})
	go func() {
		defer close(joined)
		reader := bufio.NewReader(f.hook)
		line, err := reader.ReadBytes('\n')
		r := pendingRaceHookReply{err: err}
		if r.err == nil {
			r.err = json.Unmarshal(line, &r.answer)
		}
		if r.err == nil {
			var trailing []byte
			trailing, r.err = io.ReadAll(reader)
			r.trailing = len(trailing)
		}
		replies <- r
	}()
	t.Cleanup(func() {
		releaseWriter()
		_ = f.hook.Close()
		select {
		case <-joined:
		case <-time.After(4 * time.Second):
			t.Error("INSTRUMENT_INVALID: original hook reader did not join")
		}
	})
	return replies
}

func TestPendingClaimWinsCancellationDuringWrite(t *testing.T) {
	f := newPendingAuthorityFixture(t)
	release := pendingRaceHoldWriter(t)
	answer := pendingRaceClient(t, f, nil, release)
	pendingRaceObserve(t, f.gate, "claimed")
	f.release()
	hook := pendingRaceHookReader(t, f, release)
	f.cancel() // The original hook callback context, not the consent socket.
	// Keep the real writer held while cancellation is delivered. A rival
	// context-deny must be observable here; immediate writer release could let
	// the harmful retireUnlessClaimed mutation miss the context branch entirely.
	var terminal pendingRaceHookReply
	early := false
	select {
	case terminal = <-hook:
		early = true
		t.Errorf("hook terminated while its accepted consent writer was still held: decision=%q err=%v", terminal.answer.Decision, terminal.err)
	case <-time.After(time.Second):
	}
	release()
	if r := pendingRaceReplyWithin(t, answer); r.Decision != "ok" {
		t.Fatalf("claimed consent canceled after linearization: %#v", r)
	}
	if !early {
		select {
		case terminal = <-hook:
		case <-time.After(2 * time.Second):
			t.Fatal("accepted original hook did not finish after writer release")
		}
	}
	if terminal.err != nil || terminal.trailing != 0 {
		t.Fatalf("INSTRUMENT_INVALID: terminal hook frame/EOF: trailing=%d err=%v", terminal.trailing, terminal.err)
	}
	if terminal.answer.Decision != "allow" {
		t.Fatalf("claimed consent lost to cancellation: %#v", terminal.answer)
	}
	f.gate.mu.Lock()
	pending := f.gate.pending[f.entry.ID] != nil
	_, shared := f.gate.sharedPending[f.entry.ID]
	_, offer := f.gate.offers[f.entry.ID]
	f.gate.mu.Unlock()
	if pending || shared || offer {
		t.Fatalf("INSTRUMENT_INVALID: terminal hook retained offer/views: pending=%v shared=%v offer=%v", pending, shared, offer)
	}
	pendingAuthorityCheck(t, f, 1)
}

func TestPendingClaimWinsCloseDuringWrite(t *testing.T) {
	f := newPendingAuthorityFixture(t)
	release := pendingRaceHoldWriter(t)
	answer := pendingRaceClient(t, f, nil, release)
	pendingRaceObserve(t, f.gate, "claimed")
	f.release()
	closed := make(chan struct{})
	go func() { defer close(closed); f.gate.close() }()
	t.Cleanup(func() {
		release()
		select {
		case <-closed:
		case <-time.After(3 * time.Second):
			t.Error("INSTRUMENT_INVALID: close worker did not join")
		}
	})
	pendingRaceObserve(t, f.gate, "closed")
	select {
	case <-closed:
		t.Error("close returned before its claimed writer completed")
	case <-time.After(time.Second):
		// A finite observation of the still-held writer barrier. This is not a
		// sleep used to infer claim delivery: the actual claimed phase was read.
	}
	release()
	if r := pendingRaceReplyWithin(t, answer); r.Decision != "ok" {
		t.Fatalf("claimed consent lost to close: %#v", r)
	}
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("close did not join accepted writer")
	}
	pendingAuthorityCheck(t, f, 1)
	extraPendingTerminal(t, f, "allow")
}

func TestPendingRetiredIdentifierCannotBeRepublished(t *testing.T) {
	f := newPendingAuthorityFixture(t)
	// Allow once so a stored grant cannot legitimately auto-approve the next hook.
	if r := pendingAuthorityDecision(t, f, f.entry.ID, f.entry.Nonce, "", ""); r.Decision != "ok" {
		t.Fatal(r)
	}
	extraPendingTerminal(t, f, "allow")
	o, err := f.gate.registerPendingOffer(context.Background(), f.entry.ID, "new-synthetic-nonce", f.entry.Pattern, "printf synthetic", f.actions)
	if err == nil || o != nil {
		t.Fatal("retired raw identifier was republished")
	}
	if err != nil && !strings.Contains(err.Error(), "already used") {
		t.Fatalf("reuse refusal lacks its cause: %v", err)
	}
	pendingAuthorityCheck(t, f, 0)
}

func TestPendingIdentifierCapacityNeverEvictsRetiredAuthority(t *testing.T) {
	f := newPendingAuthorityFixture(t)
	if r := pendingAuthorityDecision(t, f, f.entry.ID, f.entry.Nonce, "", ""); r.Decision != "ok" {
		t.Fatal(r)
	}
	extraPendingTerminal(t, f, "allow")
	// Controlled state delivery tests the finite admission boundary, not socket throughput.
	f.gate.mu.Lock()
	for i := len(f.gate.seenOfferIDs); i < maxPermGateOffers; i++ {
		f.gate.seenOfferIDs[fmt.Sprintf("retired-synthetic-%d", i)] = struct{}{}
	}
	before := make(map[string]struct{}, len(f.gate.seenOfferIDs))
	for id := range f.gate.seenOfferIDs {
		before[id] = struct{}{}
	}
	f.gate.mu.Unlock()
	o, err := f.gate.registerPendingOffer(context.Background(), "new-after-capacity", "new-synthetic-nonce", f.entry.Pattern, "printf synthetic", f.actions)
	if err == nil || o != nil {
		t.Error("full identifier history admitted another offer")
	}
	if err != nil && !strings.Contains(err.Error(), "capacity") {
		t.Errorf("capacity refusal lacks its cause: %v", err)
	}
	f.gate.mu.Lock()
	after := make(map[string]struct{}, len(f.gate.seenOfferIDs))
	for id := range f.gate.seenOfferIDs {
		after[id] = struct{}{}
	}
	f.gate.mu.Unlock()
	if !reflect.DeepEqual(before, after) {
		t.Error("capacity refusal evicted or changed a retired identifier")
	}
	o, err = f.gate.registerPendingOffer(context.Background(), f.entry.ID, "new-synthetic-nonce", f.entry.Pattern, "printf synthetic", f.actions)
	if err == nil || o != nil || !strings.Contains(err.Error(), "already used") {
		t.Errorf("original identifier ceased to be retired: offer=%v err=%v", o != nil, err)
	}
	pendingAuthorityCheck(t, f, 0)
}
