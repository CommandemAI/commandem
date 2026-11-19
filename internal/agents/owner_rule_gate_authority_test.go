package agents

import (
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
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/policy"
)

// Observe the real serve entry's accepted connections without replacing handle.
// Only the server's deferred Close completes a handler; cleanup closes the
// underlying connection first, so it cannot falsely count its own Close as a join.
type ownerRuleTrackedListener struct {
	net.Listener
	mu      sync.Mutex
	active  map[*ownerRuleTrackedConn]struct{}
	workers sync.WaitGroup
}

type ownerRuleTrackedConn struct {
	*net.UnixConn
	parent *ownerRuleTrackedListener
	once   sync.Once
}

func (l *ownerRuleTrackedListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	tracked := &ownerRuleTrackedConn{UnixConn: conn.(*net.UnixConn), parent: l}
	l.workers.Add(1)
	l.mu.Lock()
	l.active[tracked] = struct{}{}
	l.mu.Unlock()
	return tracked, nil
}

func (c *ownerRuleTrackedConn) Close() error {
	err := c.UnixConn.Close()
	c.once.Do(func() {
		c.parent.mu.Lock()
		delete(c.parent.active, c)
		c.parent.mu.Unlock()
		c.parent.workers.Done()
	})
	return err
}

func (l *ownerRuleTrackedListener) closeUnderlyingAccepted() {
	l.mu.Lock()
	owned := make([]net.Conn, 0, len(l.active))
	for c := range l.active {
		owned = append(owned, c.UnixConn)
	}
	l.mu.Unlock()
	for _, conn := range owned {
		_ = conn.Close()
	}
}

type ownerRuleGateFixture struct {
	gate            *permGate
	global, project policy.Policy
	effective       policy.Effective
	root            string
	files           map[string][]byte
	events          chan ChatEvent
	overflow        *atomic.Bool
	cancel          context.CancelFunc
	settings        string
}

func newOwnerRuleGateFixture(t *testing.T, owner, repository string, tier AutonomyTier, autoDefault bool) *ownerRuleGateFixture {
	t.Helper()
	home, err := os.MkdirTemp("", "owner-rule-gate-")
	if err != nil {
		t.Fatal(err)
	}
	safeToRemove := true
	t.Cleanup(func() {
		if !safeToRemove {
			t.Errorf("INSTRUMENT_INVALID: retained private state because owned gate closure is unknown: %s", home)
			return
		}
		if err := os.RemoveAll(home); err != nil {
			t.Errorf("remove joined private fixture: %v", err)
		}
	})
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv(permGateDiagSockEnv, "")
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	policy.UnpinGlobal()
	t.Cleanup(policy.UnpinGlobal)
	root := filepath.Join(home, "project")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	ownerPath := policy.GlobalPath()
	manifest := filepath.Join(root, "commandem.toml")
	if err := os.MkdirAll(filepath.Dir(ownerPath), 0700); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{ownerPath: []byte(owner + "\n"), manifest: []byte("[policy]\n" + repository + "\n")}
	for path, raw := range files {
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	// These production reads and the actual merge precede even gate creation.
	global, project := policy.LoadGlobal(), policy.LoadProject(root)
	effective := policy.EffectiveMerge(global, project)
	if err := effective.ReadError(); err != nil {
		t.Fatalf("INSTRUMENT_INVALID: valid source fixture: %v", err)
	}
	events := make(chan ChatEvent, 64)
	overflow := new(atomic.Bool)
	gate, err := newPermGate(func(event ChatEvent) {
		select {
		case events <- event:
		default:
			overflow.Store(true)
		}
	}, "owner-rule-fixture", false)
	if err != nil {
		t.Fatal(err)
	}
	tracked := &ownerRuleTrackedListener{Listener: gate.ln, active: map[*ownerRuleTrackedConn]struct{}{}}
	gate.ln = tracked
	gate.workingDir, gate.conversation = root, "owner-rule-conversation"
	gate.policy, gate.tier, gate.autoApproveDefault = effective, tier, autoDefault
	gate.approvalTimeout = 3 * time.Second
	ctx, cancel := context.WithCancel(context.Background())
	serveDone := make(chan struct{})
	started := false
	f := &ownerRuleGateFixture{gate: gate, global: global, project: project, effective: effective,
		root: root, files: files, events: events, overflow: overflow, cancel: cancel}
	t.Cleanup(func() {
		cancel()
		gate.close()
		serveJoined := !started
		if started {
			select {
			case <-serveDone:
				serveJoined = true
			case <-time.After(2 * time.Second):
				t.Error("INSTRUMENT_INVALID: real serve entry did not join")
			}
		}
		tracked.closeUnderlyingAccepted()
		if serveJoined {
			workersDone := make(chan struct{})
			go func() { tracked.workers.Wait(); close(workersDone) }()
			select {
			case <-workersDone:
				safeToRemove = true
			case <-time.After(2 * time.Second):
				t.Error("INSTRUMENT_INVALID: owned gate handlers did not join")
			}
		}
		interactionevents.FlushApprovalJournal()
		if _, err := os.Lstat(gate.dir); !os.IsNotExist(err) {
			t.Errorf("owned socket directory remains after close: %v", err)
		}
	})
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// Build real production hook settings, but never execute the test binary
	// as a provider or an always-allow writer. Payload delivery below uses Unix.
	settings := gate.settingsJSON(exe, true)
	f.settings = settings
	if !strings.Contains(settings, "__chat-permission-hook") || !strings.Contains(settings, gate.sock) || !strings.Contains(settings, "Bash") {
		t.Fatal("INSTRUMENT_INVALID: hook settings/path was not delivered before serve")
	}
	safeToRemove, started = false, true
	go func() { defer close(serveDone); gate.serve(ctx) }()
	return f
}

func ownerRuleReadReply(conn net.Conn) (permDecision, error) {
	const capBytes = 64 * 1024
	raw, err := io.ReadAll(io.LimitReader(conn, capBytes))
	if err != nil {
		return permDecision{}, err
	}
	if len(raw) == capBytes {
		return permDecision{}, fmt.Errorf("reply exceeded owned byte bound")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	var decision permDecision
	if err := decoder.Decode(&decision); err != nil {
		return permDecision{}, err
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); err != io.EOF {
		return permDecision{}, fmt.Errorf("expected exactly one decision followed by EOF: %v", err)
	}
	return decision, nil
}

func ownerRuleObserveRequest(t *testing.T, f *ownerRuleGateFixture, command, want string) {
	t.Helper()
	ownerRuleObserveToolRequest(t, f, "Bash", map[string]string{"command": command}, want)
}

func ownerRuleRequireHookMatcher(t *testing.T, f *ownerRuleGateFixture, tool string) {
	t.Helper()
	var config struct {
		Hooks struct {
			PreToolUse []struct {
				Matcher string `json:"matcher"`
			} `json:"PreToolUse"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(f.settings), &config); err != nil {
		t.Fatalf("INSTRUMENT_INVALID: actual settings JSON: %v", err)
	}
	matched := false
	for _, hook := range config.Hooks.PreToolUse {
		for _, candidate := range strings.Split(hook.Matcher, "|") {
			matched = matched || candidate == tool
		}
	}
	if !matched {
		t.Fatalf("INSTRUMENT_INVALID: actual settings did not deliver %s matcher", tool)
	}
}

func ownerRuleObserveToolRequest(t *testing.T, f *ownerRuleGateFixture, tool string, toolInput map[string]string, want string) {
	t.Helper()
	ownerRuleRequireHookMatcher(t, f, tool)
	conn, err := net.DialTimeout("unix", f.gate.sock, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	id := "owner-rule-" + randomNonce()
	input, err := json.Marshal(toolInput)
	if err != nil {
		conn.Close()
		t.Fatal(err)
	}
	if err := json.NewEncoder(conn).Encode(hookPayload{Cwd: f.root, ToolName: tool, ToolUseID: id, ToolInput: input}); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	type result struct {
		decision permDecision
		err      error
	}
	terminal := make(chan result, 1)
	go func() { answer, err := ownerRuleReadReply(conn); conn.Close(); terminal <- result{answer, err} }()
	joined := false
	defer func() {
		if !joined {
			f.cancel()
			f.gate.close()
			conn.Close()
			select {
			case <-terminal:
			case <-time.After(2 * time.Second):
				t.Error("INSTRUMENT_INVALID: owned hook reader did not join")
			}
		}
	}()
	seenCard, seenAsk := false, false
	deadline := time.NewTimer(6 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case event := <-f.events:
			if event.Event != "confirm" || event.ConfirmID != id {
				continue
			}
			if seenCard {
				t.Error("INSTRUMENT_INVALID: duplicate native card publication")
			}
			seenCard, seenAsk = true, event.PolicyAsk
			if want != "ask" && want != "prompt" {
				t.Errorf("OWNER_RULE_UNEXPECTED_CARD: want=%s policy_ask=%v", want, event.PolicyAsk)
			}
			entry, found, err := approvals.Get(id)
			if err != nil || !found || entry.Socket != f.gate.sock || entry.Nonce == "" || entry.Pattern != event.Pattern {
				t.Fatalf("INSTRUMENT_INVALID: actual published card/nonce mismatch: found=%v error=%v", found, err)
			}
			answer, err := net.DialTimeout("unix", f.gate.sock, 2*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			if err := answer.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
				answer.Close()
				t.Fatal(err)
			}
			err = json.NewEncoder(answer).Encode(map[string]string{"type": "decision", "id": id, "nonce": entry.Nonce, "decision": "deny", "reason": "declined by owned owner-rule control"})
			if err != nil {
				answer.Close()
				t.Fatal(err)
			}
			ack, err := ownerRuleReadReply(answer)
			answer.Close()
			if err != nil || ack.Decision != "ok" {
				t.Fatalf("INSTRUMENT_INVALID: actual deny delivery was not accepted: decision=%q error=%v", ack.Decision, err)
			}
		case got := <-terminal:
			joined = true
			if got.err != nil {
				t.Fatalf("INSTRUMENT_INVALID: actual hook terminal/EOF: %v", got.err)
			}
		drain:
			for {
				select {
				case event := <-f.events:
					if event.Event == "confirm" && event.ConfirmID == id {
						seenCard, seenAsk = true, event.PolicyAsk
					}
				default:
					break drain
				}
			}
			if want == "ask" {
				if !seenCard || !seenAsk || got.decision.Decision != "deny" {
					t.Errorf("OWNER_ASK_WAS_AUTO_ALLOWED: card=%v policy_ask=%v terminal=%q reason=%q", seenCard, seenAsk, got.decision.Decision, got.decision.Reason)
				}
			} else if want == "prompt" {
				if !seenCard || seenAsk || got.decision.Decision != "deny" {
					t.Errorf("REVOKED_CONFIGURED_ALLOW_WAS_REUSED: card=%v policy_ask=%v terminal=%q reason=%q", seenCard, seenAsk, got.decision.Decision, got.decision.Reason)
				}
			} else if want == "deny" {
				if seenCard || got.decision.Decision != "deny" || got.decision.Reason == "" {
					t.Errorf("OWNER_DENY_WAS_NOT_AUTHORITATIVE: card=%v terminal=%q reason=%q", seenCard, got.decision.Decision, got.decision.Reason)
				}
			} else if seenCard || got.decision.Decision != "allow" {
				t.Errorf("healthy configured authority did not allow: card=%v terminal=%q reason=%q", seenCard, got.decision.Decision, got.decision.Reason)
			}
			if f.overflow.Load() {
				t.Error("INSTRUMENT_INVALID: event channel overflowed")
			}
			for path, before := range f.files {
				after, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(before, after) {
					t.Errorf("gate request changed source %s: %v", path, err)
				}
			}
			f.gate.mu.Lock()
			ordinary, floor := len(f.gate.sessionAllows), len(f.gate.sessionFloorAllows)
			f.gate.mu.Unlock()
			if ordinary != 0 || floor != 0 {
				t.Errorf("one-off control widened session authority: ordinary=%d floor=%d", ordinary, floor)
			}
			if _, err := os.Stat(policy.GrantsPath()); !os.IsNotExist(err) {
				t.Errorf("one-off control wrote grant store: %v", err)
			}
			return
		case <-deadline.C:
			t.Fatal("INSTRUMENT_INVALID: real gate produced no completed request within fixture bound")
		}
	}
}

func ownerRuleHas(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestOwnerRuleGuardedWebAskCurlRequiresRealCard(t *testing.T) {
	f := newOwnerRuleGateFixture(t, `ask = ["curl"]`, "", AutonomyGuardedWeb, false)
	if !ownerRuleHas(f.global.Ask, "curl") {
		t.Fatal("INSTRUMENT_INVALID: owner Ask did not reach LoadGlobal")
	}
	ownerRuleObserveRequest(t, f, "curl https://owner-rule.invalid/resource", "ask")
}

func TestOwnerRuleGuardedWebDenyCurlIsTerminal(t *testing.T) {
	f := newOwnerRuleGateFixture(t, `deny = ["curl"]`, "", AutonomyGuardedWeb, false)
	if !ownerRuleHas(f.global.Deny, "curl") {
		t.Fatal("INSTRUMENT_INVALID: owner Deny did not reach LoadGlobal")
	}
	ownerRuleObserveRequest(t, f, "curl https://owner-rule.invalid/resource", "deny")
}

func TestOwnerRuleEqualDenyBeatsConfiguredAllowGitPush(t *testing.T) {
	f := newOwnerRuleGateFixture(t, "deny = [\"git push\"]\nallow = [\"git push\"]", "", AutonomyGuarded, false)
	if !ownerRuleHas(f.global.Deny, "git push") || !ownerRuleHas(f.global.Allow, "git push") {
		t.Fatal("INSTRUMENT_INVALID: both owner rows did not reach LoadGlobal")
	}
	ownerRuleObserveRequest(t, f, "git push origin fixture-branch", "deny")
}

func TestOwnerRuleGateHealthyAuthorityOpposites(t *testing.T) {
	for _, tc := range []struct {
		name, owner, repository, command, want, lift string
		tier                                         AutonomyTier
		autoDefault                                  bool
	}{
		{name: "guarded_web_floor_only", command: "curl https://owner-rule.invalid/resource", want: "allow", tier: AutonomyGuardedWeb},
		{name: "owner_configured_allow", owner: `allow = ["git push"]`, command: "git push origin fixture-branch", want: "allow", tier: AutonomyGuarded},
		{name: "owner_real_unsafe_allow_lift", owner: `unsafe_allow = ["git push"]`, command: "git push origin fixture-branch", want: "allow", lift: "git push", tier: AutonomyStandard, autoDefault: true},
		{name: "repository_ask_still_narrows_real_owner_lift", owner: `unsafe_allow = ["curl"]`, repository: `ask = ["curl"]`, command: "curl https://owner-rule.invalid/resource", want: "ask", lift: "curl", tier: AutonomyGuardedWeb},
		{name: "repository_deny_same_floor", repository: `deny = ["curl"]`, command: "curl https://owner-rule.invalid/resource", want: "deny", tier: AutonomyGuardedWeb},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newOwnerRuleGateFixture(t, tc.owner, tc.repository, tc.tier, tc.autoDefault)
			if tc.lift != "" {
				lifted := false
				for _, rule := range f.effective.Lifts {
					lifted = lifted || policy.FriendlyName(rule.Entry) == tc.lift
				}
				if !ownerRuleHas(f.global.UnsafeAllow, tc.lift) || !lifted {
					t.Fatal("INSTRUMENT_INVALID: owner unsafe_allow was not a real effective lift")
				}
			}
			if strings.HasPrefix(tc.name, "repository_ask") && !ownerRuleHas(f.project.Ask, "curl") {
				t.Fatal("INSTRUMENT_INVALID: repository Ask was not read")
			}
			if strings.HasPrefix(tc.name, "repository_deny") && !ownerRuleHas(f.project.Deny, "curl") {
				t.Fatal("INSTRUMENT_INVALID: repository Deny was not read")
			}
			ownerRuleObserveRequest(t, f, tc.command, tc.want)
		})
	}
}

func TestOwnerRuleGuardedWebAskWebFetchRequiresRealCard(t *testing.T) {
	f := newOwnerRuleGateFixture(t, `ask = ["WebFetch"]`, "", AutonomyGuardedWeb, false)
	if !ownerRuleHas(f.global.Ask, "WebFetch") {
		t.Fatal("INSTRUMENT_INVALID: non-Bash owner Ask was not read")
	}
	ownerRuleObserveToolRequest(t, f, "WebFetch", map[string]string{"url": "https://owner-rule.invalid/resource", "prompt": "read synthetic fixture only"}, "ask")
}

func TestRepositoryRuleGuardedWebAskWebFetchRequiresRealCard(t *testing.T) {
	f := newOwnerRuleGateFixture(t, "", `ask = ["WebFetch"]`, AutonomyGuardedWeb, false)
	if !ownerRuleHas(f.project.Ask, "WebFetch") {
		t.Fatal("INSTRUMENT_INVALID: non-Bash repository Ask was not read")
	}
	ownerRuleObserveToolRequest(t, f, "WebFetch", map[string]string{"url": "https://owner-rule.invalid/resource", "prompt": "read synthetic fixture only"}, "ask")
}

func TestRepositoryRuleGuardedWebUnliftedAskCurlRequiresRealCard(t *testing.T) {
	f := newOwnerRuleGateFixture(t, "", `ask = ["curl"]`, AutonomyGuardedWeb, false)
	if !ownerRuleHas(f.project.Ask, "curl") || len(f.global.UnsafeAllow) != 0 {
		t.Fatal("INSTRUMENT_INVALID: repository Ask must be tested without an owner floor lift")
	}
	ownerRuleObserveRequest(t, f, "curl https://owner-rule.invalid/resource", "ask")
}

func TestOwnerRuleGuardedWebDenyWebFetchIsTerminal(t *testing.T) {
	f := newOwnerRuleGateFixture(t, `deny = ["WebFetch"]`, "", AutonomyGuardedWeb, false)
	if !ownerRuleHas(f.global.Deny, "WebFetch") {
		t.Fatal("INSTRUMENT_INVALID: non-Bash owner Deny was not read")
	}
	ownerRuleRequireHookMatcher(t, f, "WebFetch")
	// Exercise actual provider argv construction, not merely the direct socket.
	// On the frozen shipped baseline this lost owner Deny is absent from the
	// native wall as well. A future fix may restore that wall; the direct gate
	// still independently needs to refuse the owner-denied action.
	argv := chatArgs(f.effective, "bypassPermissions", "", false, "", "", f.settings, false, false, AutonomyGuardedWeb)
	walled := false
	for i, arg := range argv {
		if arg == "--disallowedTools" && i+1 < len(argv) {
			for _, entry := range strings.Fields(argv[i+1]) {
				walled = walled || entry == "WebFetch"
			}
		}
	}
	t.Logf("OWNER_WEBFETCH_NATIVE_WALL: WebFetch=%v", walled)
	ownerRuleObserveToolRequest(t, f, "WebFetch", map[string]string{"url": "https://owner-rule.invalid/resource", "prompt": "read synthetic fixture only"}, "deny")
}

func TestOwnerRuleLateSpecificAskIsReadBeforeTierAllowance(t *testing.T) {
	const command = "curl https://owner-rule.invalid/resource"
	f := newOwnerRuleGateFixture(t, "", "", AutonomyGuardedWeb, false)
	if verdict, _ := f.gate.policy.Test(command); verdict == "ask" {
		t.Fatal("INSTRUMENT_INVALID: initial cached policy already asks")
	}
	before := []byte("ask = [\"curl https://owner-rule.invalid/resource\"]\n")
	if err := os.WriteFile(policy.GlobalPath(), before, 0600); err != nil {
		t.Fatal(err)
	}
	f.files[policy.GlobalPath()] = before
	fresh := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(f.root))
	if err := fresh.ReadError(); err != nil {
		t.Fatalf("INSTRUMENT_INVALID: late valid policy: %v", err)
	}
	if verdict, rule := fresh.Test(command); verdict != "ask" || rule.Source != "global" {
		t.Fatalf("INSTRUMENT_INVALID: more-specific fresh Ask did not resolve: %s/%s", verdict, rule.Source)
	}
	ownerRuleObserveRequest(t, f, command, "ask")
}

func TestOwnerRuleLateConfiguredAllowRemovalRequiresPrompt(t *testing.T) {
	const command = "git push origin fixture-branch"
	f := newOwnerRuleGateFixture(t, `allow = ["git push"]`, "", AutonomyGuarded, false)
	if _, allowed := policyAllowMatch(f.gate.policy, "Bash", command); !allowed {
		t.Fatal("INSTRUMENT_INVALID: initial configured Allow was not delivered")
	}
	before := []byte("# owner revoked configured Allow before this request\n")
	if err := os.WriteFile(policy.GlobalPath(), before, 0600); err != nil {
		t.Fatal(err)
	}
	f.files[policy.GlobalPath()] = before
	fresh := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(f.root))
	if err := fresh.ReadError(); err != nil {
		t.Fatalf("INSTRUMENT_INVALID: valid revocation: %v", err)
	}
	if _, allowed := policyAllowMatch(fresh, "Bash", command); allowed {
		t.Fatal("INSTRUMENT_INVALID: fresh policy still has configured Allow")
	}
	ownerRuleObserveRequest(t, f, command, "prompt")
}
