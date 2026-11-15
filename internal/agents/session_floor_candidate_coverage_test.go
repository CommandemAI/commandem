package agents

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/registry"
)

// floorCandidateObserve sends another real hook request after a genuine
// first-session decision. The request has its own ID and exact expected action;
// it deliberately does not compare its action with the first request's action.
// An unexpected card is still declined and its handler/reader joined, so an
// over-restrictive treatment cannot turn a timeout into a healthy opposite.
func floorCandidateObserve(t *testing.T, f *pendingAuthorityFixture, command string, wantCards int) permDecision {
	t.Helper()
	c, err := net.DialTimeout("unix", f.gate.sock, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		c.Close()
		t.Fatal(err)
	}
	input, err := json.Marshal(map[string]string{"command": command})
	if err != nil {
		c.Close()
		t.Fatal(err)
	}
	id := "floor-candidate-" + randomNonce()
	if err := json.NewEncoder(c).Encode(hookPayload{Cwd: f.gate.workingDir, ToolName: "Bash", ToolUseID: id, ToolInput: input}); err != nil {
		c.Close()
		t.Fatal(err)
	}
	wantActions, err := policy.GrantCommand(f.gate.workingDir, f.gate.workingDir, command)
	if err != nil || len(wantActions) != 1 {
		c.Close()
		t.Fatalf("INSTRUMENT_INVALID: second request action: %v", err)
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
		terminal <- bR4Reply{answer: answer, trailing: len(rest), err: err}
	}()
	joined := false
	defer func() {
		if !joined {
			c.Close()
			select {
			case <-terminal:
			case <-time.After(5 * time.Second):
				t.Error("INSTRUMENT_INVALID: candidate hook reader did not join")
			}
		}
	}()
	cards := 0
	answerCard := func(card ChatEvent) {
		if card.Event != "confirm" || card.ConfirmID != id {
			return
		}
		cards++
		entry, found, err := approvals.Get(id)
		if err != nil || !found || entry.Socket != f.gate.sock || entry.Nonce == "" || entry.Pattern != card.Pattern {
			t.Fatalf("INSTRUMENT_INVALID: second request offer/card: %v", err)
		}
		f.gate.mu.Lock()
		o := f.gate.offers[id]
		valid := o != nil && o.phase == pendingOffered && o.gate == f.gate && o.nonce == entry.Nonce && o.rawPattern == command && reflect.DeepEqual(o.actions, wantActions)
		f.gate.mu.Unlock()
		if !valid {
			t.Fatal("INSTRUMENT_INVALID: second offer lost its own exact immutable action")
		}
		// This helper checks the real nonce-backed ACK, EOF and completed claim.
		bR4ClaudeAnswer(t, &bR4Fixture{gate: f.gate}, card, "deny", "")
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case event := <-f.events:
			answerCard(event)
		case got := <-terminal:
			joined = true
			if got.err != nil || got.trailing != 0 {
				t.Fatalf("INSTRUMENT_INVALID: candidate hook JSON/EOF: bytes=%d err=%v", got.trailing, got.err)
			}
			// A terminal decision is received only after the synchronous emit
			// and finalization. Drain any already emitted card before grading.
		drain:
			for {
				select {
				case event := <-f.events:
					answerCard(event)
				default:
					break drain
				}
			}
			if cards != wantCards {
				t.Errorf("FLOOR_SESSION_CANDIDATE_CARD_COUNT: got=%d want=%d decision=%q", cards, wantCards, got.answer.Decision)
			}
			t.Logf("FLOOR_SESSION_CANDIDATE_RESULT: cards=%d decision=%q", cards, got.answer.Decision)
			return got.answer
		case <-timer.C:
			t.Fatal("INSTRUMENT_INVALID: candidate hook exceeded its owned deadline")
		}
	}
}

func TestSessionFloorAllowanceRequiresEveryRequestedCandidate(t *testing.T) {
	for _, tc := range []struct {
		name, consent, request, deniedCandidate string
		wantCards                               int
		wantDecision                            string
		ownerDeny                               bool
	}{
		{name: "raw_appended_and", consent: "ssh fixture-host", request: "ssh fixture-host && ssh fixture-other", deniedCandidate: "ssh fixture-other", wantCards: 1, wantDecision: "deny"},
		{name: "raw_appended_ordinary", consent: "ssh fixture-host", request: "ssh fixture-host && printf synthetic", deniedCandidate: "printf synthetic", wantCards: 1, wantDecision: "deny"},
		{name: "raw_late_semicolon", consent: "ssh fixture-host", request: "ssh fixture-host ; ssh fixture-other", deniedCandidate: "ssh fixture-other", wantCards: 1, wantDecision: "deny"},
		{name: "wrapped_appended_and", consent: "sh -c 'ssh fixture-host'", request: "sh -c 'ssh fixture-host' && ssh fixture-other", deniedCandidate: "ssh fixture-other", wantCards: 1, wantDecision: "deny"},
		{name: "compound_appended_and", consent: "printf synthetic && ssh fixture-host", request: "printf synthetic && ssh fixture-host && ssh fixture-other", deniedCandidate: "ssh fixture-other", wantCards: 1, wantDecision: "deny"},
		{name: "exact_raw_reuse", consent: "ssh fixture-host", request: "ssh fixture-host", wantDecision: "allow"},
		{name: "ordinary_argument_extension", consent: "ssh fixture-host", request: "ssh fixture-host -v", wantDecision: "allow"},
		{name: "exact_wrapped_reuse", consent: "sh -c 'ssh fixture-host'", request: "sh -c 'ssh fixture-host'", wantDecision: "allow"},
		{name: "exact_compound_reuse", consent: "ssh fixture-host && printf synthetic", request: "ssh fixture-host && printf synthetic", wantDecision: "allow"},
		{name: "exact_quoted_data_reuse", consent: "scp 'x;ssh fixture-other #' fixture-safe:/tmp/destination", request: "scp 'x;ssh fixture-other #' fixture-safe:/tmp/destination", wantDecision: "allow"},
		{name: "quoted_data_does_not_authorize_appended_command", consent: "scp 'x;ssh fixture-other #' fixture-safe:/tmp/destination", request: "scp 'x;ssh fixture-other #' fixture-safe:/tmp/destination && ssh fixture-other #' fixture-safe:/tmp/destination", deniedCandidate: "ssh fixture-other #' fixture-safe:/tmp/destination", wantCards: 1, wantDecision: "deny"},
		{name: "compound_does_not_grant_partial", consent: "ssh fixture-host && printf synthetic", request: "ssh fixture-host", wantCards: 1, wantDecision: "deny"},
		{name: "token_boundary_miss", consent: "ssh fixture-host", request: "ssh fixture-host-other", wantCards: 1, wantDecision: "deny"},
		{name: "owner_deny_preempts_memory", consent: "ssh fixture-host", request: "ssh fixture-host && ssh fixture-other", deniedCandidate: "ssh fixture-other", ownerDeny: true, wantDecision: "deny"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.deniedCandidate != "" {
				found := false
				for _, candidate := range codexDenyCandidates(tc.request) {
					found = found || candidate == tc.deniedCandidate
				}
				if !found {
					t.Fatal("INSTRUMENT_INVALID: request lacks the intended recognized additional candidate")
				}
			}
			f := newRestrictedRouteAuthorityFixture(t, tc.consent, sharedApprovalPosture{interactive: true})
			if err := f.hook.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatal(err)
			}
			if ack := restrictedRouteDecisionWithEOF(t, f, "session"); ack.Decision != "ok" {
				t.Fatalf("INSTRUMENT_INVALID: genuine first Session consent failed: %+v", ack)
			}
			extraPendingTerminal(t, f, "allow")
			f.gate.mu.Lock()
			memory := append([]string(nil), f.gate.sessionFloorAllows...)
			ordinary := len(f.gate.sessionAllows)
			f.gate.mu.Unlock()
			if !reflect.DeepEqual(memory, []string{tc.consent}) || ordinary != 0 {
				t.Fatalf("INSTRUMENT_INVALID: genuine floor-only memory absent: floor=%q ordinary=%d", memory, ordinary)
			}
			if doc, err := policy.ReadGrants(); err != nil || len(doc.Grants) != 0 {
				t.Fatalf("INSTRUMENT_INVALID: first Session consent wrote an ordinary grant: %v", err)
			}
			if _, err := os.Stat(policy.GrantsPath()); !os.IsNotExist(err) {
				t.Fatalf("INSTRUMENT_INVALID: first Session consent unexpectedly created a grant file: %v", err)
			}
			if tc.ownerDeny {
				body := []byte("deny = [\"ssh fixture-other\"]\n")
				if err := os.WriteFile(policy.GlobalPath(), body, 0600); err != nil {
					t.Fatal(err)
				}
				f.files[policy.GlobalPath()] = body
				policy.UnpinGlobal()
				if !sharedDenied(f.gate.workingDir, []policy.GrantAction{{Kind: "command", Resource: tc.request}}) {
					t.Fatal("INSTRUMENT_INVALID: declared owner Deny did not reach the actual candidate query")
				}
			}
			got := floorCandidateObserve(t, f, tc.request, tc.wantCards)
			if got.Decision != tc.wantDecision {
				t.Errorf("FLOOR_SESSION_ADDITIONAL_CANDIDATE_AUTHORIZED: got=%q want=%q", got.Decision, tc.wantDecision)
			}
			if tc.ownerDeny && !strings.Contains(strings.ToLower(got.Reason), "deny") {
				t.Error("FLOOR_SESSION_OWNER_DENY_REASON_LOST")
			}
			if doc, err := policy.ReadGrants(); err != nil || len(doc.Grants) != 0 {
				t.Errorf("FLOOR_SESSION_QUERY_WROTE_ORDINARY_GRANT: %v", err)
			}
			if _, err := os.Stat(policy.GrantsPath()); !os.IsNotExist(err) {
				t.Errorf("FLOOR_SESSION_QUERY_CREATED_GRANT_FILE: %v", err)
			}
			for path, want := range f.files {
				if got, err := os.ReadFile(path); err != nil || string(got) != string(want) {
					t.Errorf("FLOOR_SESSION_QUERY_CHANGED_POLICY: %s err=%v", path, err)
				}
			}
		})
	}
}

// This is a forced-hook receiver control, not proof that an ordinary unattended
// producer launches the hook or can acquire prior live floor consent. No cache
// is seeded. The only posture is copied by the constructor before serving.
func TestSessionFloorUnattendedRequiresNamedDeny(t *testing.T) {
	for _, tc := range []struct{ name, command string }{
		{"raw", "ssh fixture-host"},
		{"wrapped", "sh -c 'ssh fixture-host'"},
		{"later_segment", "printf synthetic && ssh fixture-host"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restrictedBPrivateEnvironment(t)
			t.Setenv(permGateDiagSockEnv, "")
			root := t.TempDir()
			project := "floor-unattended-project"
			ownerPath := policy.GlobalPath()
			projectPath := filepath.Join(root, "commandem.toml")
			if err := os.MkdirAll(filepath.Dir(ownerPath), 0700); err != nil {
				t.Fatal(err)
			}
			files := map[string][]byte{
				ownerPath:   []byte("# synthetic readable owner policy\n"),
				projectPath: []byte("[policy]\n"),
			}
			for path, body := range files {
				if err := os.WriteFile(path, body, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := registry.Register(registry.ProjectConfig{Name: project, WorkingDir: root}); err != nil {
				t.Fatal(err)
			}
			events := make(chan ChatEvent, 32)
			gate, err := newPermGate(func(event ChatEvent) { events <- event }, project, false,
				sharedApprovalPosture{interactive: false, unattended: true})
			if err != nil {
				t.Fatal(err)
			}
			gate.workingDir, gate.conversation = root, "floor-unattended-conversation"
			gate.allowOverride, gate.tier = true, AutonomyStandard
			gate.policy = policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(root))
			if err := gate.policy.ReadError(); err != nil {
				gate.close()
				t.Fatalf("INSTRUMENT_INVALID: unattended policy source unavailable: %v", err)
			}
			if sharedCommandRestriction(tc.command) != "floor" {
				gate.close()
				t.Fatal("INSTRUMENT_INVALID: forced request is not a recognized floor action")
			}
			exe, err := os.Executable()
			if err != nil {
				gate.close()
				t.Fatal(err)
			}
			settings := gate.settingsJSON(exe, true)
			if !strings.Contains(settings, "__chat-permission-hook") || !strings.Contains(settings, gate.sock) {
				gate.close()
				t.Fatal("INSTRUMENT_INVALID: forced hook settings were not prepared before serve")
			}
			if !gate.approvalPostureBound || gate.approvalPosture.interactive || !gate.approvalPosture.unattended || len(gate.sessionFloorAllows) != 0 || len(gate.sessionAllows) != 0 {
				gate.close()
				t.Fatal("INSTRUMENT_INVALID: constructor posture or empty cache was not delivered")
			}
			bR4ServeOwned(t, gate.ln, gate.close, gate.handle)
			f := &pendingAuthorityFixture{gate: gate, events: events}
			got := floorCandidateObserve(t, f, tc.command, 0)
			if got.Decision != "deny" || !strings.Contains(strings.ToLower(got.Reason), "unattended") {
				t.Errorf("FLOOR_UNATTENDED_REFUSAL_NOT_NAMED: decision=%q reason=%q", got.Decision, got.Reason)
			}
			gate.mu.Lock()
			empty := len(gate.sessionFloorAllows) == 0 && len(gate.sessionAllows) == 0
			bound := gate.approvalPostureBound && !gate.approvalPosture.interactive && gate.approvalPosture.unattended
			gate.mu.Unlock()
			if !empty || !bound {
				t.Error("FLOOR_UNATTENDED_REQUEST_CHANGED_MEMORY_OR_POSTURE")
			}
			if doc, err := policy.ReadGrants(); err != nil || len(doc.Grants) != 0 {
				t.Errorf("FLOOR_UNATTENDED_REQUEST_WROTE_GRANT: %v", err)
			}
			for path, want := range files {
				if got, err := os.ReadFile(path); err != nil || string(got) != string(want) {
					t.Errorf("FLOOR_UNATTENDED_REQUEST_CHANGED_POLICY: %s err=%v", path, err)
				}
			}
		})
	}
}
