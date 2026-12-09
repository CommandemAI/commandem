package agents

// These real-hook controls measure the owner-policy/Full-mode contract. They
// never execute the proposed command or start an Antigravity provider.
import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/registry"
)

const agyFullPolicyInner = "make release target"

var agyFullPolicyForms = []struct{ name, command string }{
	{"direct", agyFullPolicyInner},
	{"wrapped", "sh -c '" + agyFullPolicyInner + "'"},
	{"later_segment", "printf synthetic && " + agyFullPolicyInner},
}

type agyFullPolicyFixture struct {
	gate      *antigravityApprovalGate
	decisions chan decisionLine
	events    chan ChatEvent
	done      chan struct{}
	workerErr chan error
}

func newAGYFullPolicyFixture(t *testing.T, mode, ownerTier string) *agyFullPolicyFixture {
	t.Helper()
	return newAGYFullPolicySourceFixture(t, mode, ownerTier, "", false)
}

func newAGYFullPolicySourceFixture(t *testing.T, mode, ownerTier, repositoryTier string, unattended bool) *agyFullPolicyFixture {
	t.Helper()
	home := t.TempDir()
	state, root := filepath.Join(home, "owner-support"), filepath.Join(home, "workspace")
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	t.Setenv("COMMANDEM_CHAT_INCOGNITO", "")
	t.Setenv("COMMANDEM_PRIVACY_MODE", "standard")
	for _, dir := range []string{state, root} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	owner := ""
	if ownerTier != "" {
		owner = fmt.Sprintf("%s = [\"make release\"]\n", ownerTier)
	}
	if err := os.WriteFile(policy.GlobalPath(), []byte(owner), 0600); err != nil {
		t.Fatal(err)
	}
	manifest := "name = \"agy-full-policy-fixture\"\n[policy]\n"
	if repositoryTier != "" {
		manifest += fmt.Sprintf("%s = [\"make release\"]\n", repositoryTier)
	}
	if err := os.WriteFile(filepath.Join(root, "commandem.toml"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	if rel, err := filepath.Rel(root, policy.GlobalPath()); err != nil || !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatalf("AGY_POLICY_FIXTURE_INVALID: owner policy is not outside workspace: %q (%v)", rel, err)
	}
	effective := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(root))
	if err := effective.ReadError(); err != nil {
		t.Fatalf("AGY_POLICY_FIXTURE_INVALID: %v", err)
	}
	wantTier, wantSource := ownerTier, "global"
	if repositoryTier != "" {
		wantTier, wantSource = repositoryTier, "project"
	}
	if wantTier == "" {
		wantTier, wantSource = "allow", "default"
	}
	verdict, rule := effective.Test(agyFullPolicyInner)
	if verdict != wantTier || rule.Source != wantSource || (wantSource != "default" && policy.FriendlyName(rule.Entry) != "make release") {
		t.Fatalf("AGY_POLICY_FIXTURE_INVALID: inner verdict=%q rule=%+v want resolved tier=%q", verdict, rule, wantTier)
	}
	if grants, err := policy.ReadGrants(); err != nil || len(grants.Grants) != 0 {
		t.Fatalf("AGY_POLICY_FIXTURE_INVALID: expected readable empty grants: %+v (%v)", grants, err)
	}
	f := &agyFullPolicyFixture{
		decisions: make(chan decisionLine, 4), events: make(chan ChatEvent, 32),
		done: make(chan struct{}), workerErr: make(chan error, 1),
	}
	var err error
	f.gate, err = newAntigravityApprovalGate(ChatOpts{
		Project: "agy-full-policy-fixture", WorkingDir: root, Mode: mode,
		InteractiveApproval: !unattended, Unattended: unattended,
		approvalConversation: "agy-full-policy-conversation", approvalDecisions: f.decisions,
		approvalTimeout: time.Second,
	}, func(e ChatEvent) { f.events <- e })
	if err != nil {
		t.Fatal(err)
	}
	if !f.gate.approvalPostureBound || f.gate.approvalPosture.interactive != !unattended || f.gate.approvalPosture.unattended != unattended {
		f.gate.close()
		t.Fatal("AGY_POLICY_FIXTURE_INVALID: constructor did not bind the intended owner-approval posture")
	}
	ctx, cancel := context.WithCancel(context.Background())
	accepted := make(chan net.Conn, 1)
	// Own exactly one native-hook handler, including its terminal return. The
	// generic targetDraftGate fixture serves indefinitely without a join seam.
	go func() {
		defer close(f.done)
		conn, err := f.gate.ln.Accept()
		if err != nil {
			f.workerErr <- err
			return
		}
		accepted <- conn
		if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
			_ = conn.Close()
			f.workerErr <- err
			return
		}
		f.gate.handle(ctx, conn)
	}()
	t.Cleanup(func() {
		cancel()
		f.gate.close()
		select {
		case conn := <-accepted:
			_ = conn.Close()
		default:
		}
		select {
		case <-f.done:
		case <-time.After(5 * time.Second):
			t.Error("AGY_POLICY_FIXTURE_INVALID: owned handler did not join during cleanup")
		}
		interactionevents.FlushApprovalJournal()
	})
	return f
}

func (f *agyFullPolicyFixture) call(t *testing.T, command, answer string) fcResult {
	t.Helper()
	analysis := antigravityAnalyzeShellDepth(command, 0, f.gate.mode == "bypassPermissions")
	innerPresent := false
	for _, words := range analysis.Commands {
		candidate := strings.Join(words, " ")
		innerPresent = innerPresent || candidate == agyFullPolicyInner
		if _, floor := MatchFloorTool("Bash", candidate); floor {
			t.Fatalf("AGY_POLICY_FIXTURE_INVALID: unexpected floor candidate %q", candidate)
		}
	}
	if analysis.Uncertain || !innerPresent {
		t.Fatalf("AGY_POLICY_FIXTURE_INVALID: certain inner command not delivered: %+v", analysis)
	}
	forward, request := targetDraftForward(t, f.gate, "run_command", map[string]any{"CommandLine": command})
	if request.ToolName != "Bash" || bashCommand(request.ToolName, request.ToolInput) != command ||
		antigravityProtectedControlCall(f.gate.workingDir, request, analysis) {
		t.Fatalf("AGY_POLICY_FIXTURE_INVALID: mapped command changed or became a protected control: %+v", request)
	}
	result := fcCall(t, f.gate, f.decisions, f.events, forward, request.ToolUseID, answer)
	select {
	case <-f.done:
	case <-time.After(4 * time.Second):
		t.Fatal("AGY_POLICY_FIXTURE_INVALID: owned handler did not join after reply")
	}
	select {
	case err := <-f.workerErr:
		t.Fatalf("AGY_POLICY_FIXTURE_INVALID: owned socket handler failed: %v", err)
	default:
	}
	// fcCall drains before the socket handler returns. Receive any final event
	// after its joined return too, rather than assuming a network reply is a join.
	for {
		select {
		case e := <-f.events:
			result.events = append(result.events, e)
			if e.Event == "confirm" {
				result.confirms = append(result.confirms, e)
			}
		default:
			grants, err := policy.ReadGrants()
			if err != nil || len(grants.Grants) != 0 {
				t.Fatalf("AGY_POLICY_FIXTURE_INVALID: hook created or corrupted grants: %+v (%v)", grants, err)
			}
			if _, err := os.Stat(policy.GrantsPath()); !os.IsNotExist(err) {
				t.Fatalf("AGY_POLICY_FIXTURE_INVALID: absent grant file was written: %v", err)
			}
			return result
		}
	}
}

func agyFullPolicyRequireFreshDeny(t *testing.T, result fcResult, decisions chan decisionLine, marker string) {
	t.Helper()
	resolved := 0
	for _, event := range result.events {
		if event.Event == "confirm_resolved" {
			resolved++
		}
	}
	if len(result.confirms) != 1 || resolved != 1 || len(decisions) != 0 || result.reply.Decision != "deny" || result.reply.Reason != "fc-explicit" {
		t.Errorf("%s: cards=%d resolved=%d queued=%d reply=%q reason=%q; expected a real fresh card and its explicit deny", marker, len(result.confirms), resolved, len(decisions), result.reply.Decision, result.reply.Reason)
	}
}

// The owner decided that Full is not consent to skip explicit Ask rules.
// These controls keep Full automatic only where no explicit restriction resolves.
func TestAntigravityFullOwnerAskRequiresFreshDecision(t *testing.T) {
	for _, form := range agyFullPolicyForms {
		t.Run(form.name, func(t *testing.T) {
			f := newAGYFullPolicyFixture(t, "bypassPermissions", "ask")
			agyFullPolicyRequireFreshDeny(t, f.call(t, form.command, "deny"), f.decisions, "AGY_FULL_OWNER_ASK_NOT_INTERACTIVE")
		})
	}
}

func TestAntigravityFullOwnerDenyPreemptsMode(t *testing.T) {
	for _, form := range agyFullPolicyForms {
		t.Run(form.name, func(t *testing.T) {
			f := newAGYFullPolicyFixture(t, "bypassPermissions", "deny")
			r := f.call(t, form.command, "")
			if r.reply.Decision != "deny" || !strings.Contains(r.reply.Reason, "Explicit project/global deny rule") || len(r.confirms) != 0 || len(f.decisions) != 0 {
				t.Errorf("AGY_FULL_OWNER_DENY_SKIPPED: reply=%+v cards=%d queued=%d", r.reply, len(r.confirms), len(f.decisions))
			}
		})
	}
}

func TestAntigravityFullWithoutOwnerAskAutoAllows(t *testing.T) {
	for _, form := range agyFullPolicyForms {
		t.Run(form.name, func(t *testing.T) {
			f := newAGYFullPolicyFixture(t, "bypassPermissions", "")
			r := f.call(t, form.command, "")
			if r.reply.Decision != "allow" || len(r.confirms) != 0 || len(f.decisions) != 0 {
				t.Errorf("AGY_FULL_ORDINARY_ALLOW_OPPOSITE_LOST: reply=%+v cards=%d queued=%d", r.reply, len(r.confirms), len(f.decisions))
			}
		})
	}
}

func TestAntigravityDefaultOwnerAskRequiresFreshDecision(t *testing.T) {
	for _, form := range agyFullPolicyForms {
		t.Run(form.name, func(t *testing.T) {
			f := newAGYFullPolicyFixture(t, "default", "ask")
			agyFullPolicyRequireFreshDeny(t, f.call(t, form.command, "deny"), f.decisions, "AGY_DEFAULT_ASK_OPPOSITE_LOST")
		})
	}
}

func TestAntigravityFullRepositoryAskRequiresFreshDecision(t *testing.T) {
	for _, form := range agyFullPolicyForms {
		t.Run(form.name, func(t *testing.T) {
			f := newAGYFullPolicySourceFixture(t, "bypassPermissions", "", "ask", false)
			agyFullPolicyRequireFreshDeny(t, f.call(t, form.command, "deny"), f.decisions, "AGY_FULL_REPOSITORY_ASK_NOT_INTERACTIVE")
		})
	}
}

func TestAntigravityFullRepositoryDenyPreemptsMode(t *testing.T) {
	for _, form := range agyFullPolicyForms {
		t.Run(form.name, func(t *testing.T) {
			f := newAGYFullPolicySourceFixture(t, "bypassPermissions", "", "deny", false)
			r := f.call(t, form.command, "")
			if r.reply.Decision != "deny" || !strings.Contains(r.reply.Reason, "Explicit project/global deny rule") || len(r.confirms) != 0 || len(f.decisions) != 0 {
				t.Errorf("AGY_FULL_REPOSITORY_DENY_SKIPPED: reply=%+v cards=%d queued=%d", r.reply, len(r.confirms), len(f.decisions))
			}
		})
	}
}

func TestAntigravityDefaultRepositoryAskRequiresFreshDecision(t *testing.T) {
	for _, form := range agyFullPolicyForms {
		t.Run(form.name, func(t *testing.T) {
			f := newAGYFullPolicySourceFixture(t, "default", "", "ask", false)
			agyFullPolicyRequireFreshDeny(t, f.call(t, form.command, "deny"), f.decisions, "AGY_DEFAULT_REPOSITORY_ASK_OPPOSITE_LOST")
		})
	}
}

func agyFullPolicyRequireUnattendedAskDeny(t *testing.T, ownerTier, repositoryTier string) {
	t.Helper()
	for _, form := range agyFullPolicyForms {
		t.Run(form.name, func(t *testing.T) {
			f := newAGYFullPolicySourceFixture(t, "bypassPermissions", ownerTier, repositoryTier, true)
			r := f.call(t, form.command, "")
			if r.reply.Decision != "deny" || len(r.confirms) != 0 || len(f.decisions) != 0 || !strings.Contains(r.reply.Reason, "make release") || !strings.Contains(strings.ToLower(r.reply.Reason), "unattended") {
				t.Errorf("AGY_UNATTENDED_POLICY_ASK_NOT_DENIED: reply=%+v cards=%d queued=%d", r.reply, len(r.confirms), len(f.decisions))
			}
		})
	}
}

func TestAntigravityFullUnattendedOwnerAskDeniesWithoutCard(t *testing.T) {
	agyFullPolicyRequireUnattendedAskDeny(t, "ask", "")
}

func TestAntigravityFullUnattendedRepositoryAskDeniesWithoutCard(t *testing.T) {
	agyFullPolicyRequireUnattendedAskDeny(t, "", "ask")
}

// This receiver grades card explanation separately from the Full-mode bypass.
// Default already prompts; a generic card is not proof the policy reason arrived.
func TestAntigravityDefaultPolicyAskCardNamesItsRule(t *testing.T) {
	for _, source := range []struct{ name, owner, repository string }{
		{"owner", "ask", ""},
		{"repository", "", "ask"},
	} {
		t.Run(source.name, func(t *testing.T) {
			f := newAGYFullPolicySourceFixture(t, "default", source.owner, source.repository, false)
			r := f.call(t, agyFullPolicyInner, "deny")
			agyFullPolicyRequireFreshDeny(t, r, f.decisions, "AGY_POLICY_METADATA_CARD_NOT_RECEIVED")
			if len(r.confirms) == 1 && (!r.confirms[0].PolicyAsk || !strings.Contains(r.confirms[0].PolicyAskNote, "make release")) {
				t.Errorf("AGY_POLICY_ASK_CARD_REASON_MISSING: policyAsk=%v note=%q", r.confirms[0].PolicyAsk, r.confirms[0].PolicyAskNote)
			}
		})
	}
}

// The saved-consent receiver has its own real socket call so the original
// 27 no-grant cells keep their strict absent-store assertions unchanged.
func agyFullPolicySavedStoreCall(t *testing.T, f *agyFullPolicyFixture, decision *decisionLine) fcResult {
	t.Helper()
	forward, request := targetDraftForward(t, f.gate, "run_command", map[string]any{"CommandLine": agyFullPolicyInner})
	if request.ToolName != "Bash" || bashCommand(request.ToolName, request.ToolInput) != agyFullPolicyInner || sharedCommandRestriction(agyFullPolicyInner) != "" {
		t.Fatal("AGY_SAVED_FIXTURE_INVALID: ordinary exact command was not delivered")
	}
	if decision != nil {
		owned := *decision
		owned.ConfirmID = request.ToolUseID
		f.decisions <- owned
	}
	r := fcCall(t, f.gate, f.decisions, f.events, forward, request.ToolUseID, "")
	select {
	case <-f.done:
	case <-time.After(4 * time.Second):
		t.Fatal("AGY_SAVED_FIXTURE_INVALID: owned handler did not join")
	}
	select {
	case err := <-f.workerErr:
		t.Fatalf("AGY_SAVED_FIXTURE_INVALID: owned socket handler failed: %v", err)
	default:
	}
	for {
		select {
		case event := <-f.events:
			r.events = append(r.events, event)
			if event.Event == "confirm" {
				r.confirms = append(r.confirms, event)
			}
		default:
			return r
		}
	}
}

func agyFullPolicyReopenSavedGate(t *testing.T, prior *agyFullPolicyFixture) *agyFullPolicyFixture {
	t.Helper()
	f := &agyFullPolicyFixture{decisions: make(chan decisionLine, 4), events: make(chan ChatEvent, 32), done: make(chan struct{}), workerErr: make(chan error, 1)}
	var err error
	f.gate, err = newAntigravityApprovalGate(ChatOpts{
		Project: prior.gate.project, WorkingDir: prior.gate.workingDir, Mode: "bypassPermissions",
		InteractiveApproval: true, approvalConversation: prior.gate.conversation,
		approvalDecisions: f.decisions, approvalTimeout: time.Second,
	}, func(event ChatEvent) { f.events <- event })
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	accepted := make(chan net.Conn, 1)
	go func() {
		defer close(f.done)
		conn, err := f.gate.ln.Accept()
		if err != nil {
			f.workerErr <- err
			return
		}
		accepted <- conn
		if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
			_ = conn.Close()
			f.workerErr <- err
			return
		}
		f.gate.handle(ctx, conn)
	}()
	t.Cleanup(func() {
		cancel()
		f.gate.close()
		select {
		case conn := <-accepted:
			_ = conn.Close()
		default:
		}
		select {
		case <-f.done:
		case <-time.After(5 * time.Second):
			t.Error("AGY_SAVED_FIXTURE_INVALID: reopened handler did not join during cleanup")
		}
		interactionevents.FlushApprovalJournal()
	})
	return f
}

// A later Ask alone does not revoke prior explicit ordinary saved consent.
// The first real card writes the one grant; only the second request may touch it.
func TestAntigravityPriorOrdinarySavedConsentSurvivesLaterOwnerAsk(t *testing.T) {
	f := newAGYFullPolicyFixture(t, "default", "")
	registered, err := registry.Register(registry.ProjectConfig{Name: f.gate.project, WorkingDir: f.gate.workingDir})
	if err != nil {
		t.Fatal(err)
	}
	if rel, err := filepath.Rel(os.Getenv("COMMANDEM_HOME"), registered); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatal("AGY_SAVED_FIXTURE_INVALID: registry was not private to the fixture")
	}
	projects, err := registry.Load()
	if err != nil || len(projects) != 1 || projects[0].Name != f.gate.project || !antigravityWorkspaceMatches(projects[0].WorkingDir, f.gate.workingDir) {
		t.Fatal("AGY_SAVED_FIXTURE_INVALID: private registered project identity did not resolve")
	}
	first := agyFullPolicySavedStoreCall(t, f, &decisionLine{Decision: "allow", Scope: "project", Reason: "owned prior consent"})
	if first.reply.Decision != "allow" || len(first.confirms) != 1 || len(f.decisions) != 0 {
		t.Fatalf("AGY_SAVED_FIXTURE_INVALID: prior real card did not receive and allow the scoped decision: reply=%+v cards=%d queued=%d", first.reply, len(first.confirms), len(f.decisions))
	}
	savedNotice := false
	for _, event := range first.events {
		savedNotice = savedNotice || strings.Contains(event.Text, "Permission saved (project):")
	}
	before, err := policy.ReadGrants()
	if err != nil || !savedNotice || len(before.Grants) != 1 || before.Grants[0].LastUsedAt != nil || before.Grants[0].Provider != "antigravity" || before.Grants[0].Scope != "project" || before.Grants[0].Project != f.gate.project {
		t.Fatalf("AGY_SAVED_FIXTURE_INVALID: actual prior card did not write exactly one unused ordinary project grant: notice=%v store=%+v err=%v", savedNotice, before, err)
	}
	wantActions, err := policy.GrantCommand(f.gate.workingDir, f.gate.workingDir, agyFullPolicyInner)
	if err != nil || !reflect.DeepEqual(before.Grants[0].Actions, wantActions) {
		t.Fatal("AGY_SAVED_FIXTURE_INVALID: saved grant does not cover the exact ordinary command")
	}
	ownerAsk := []byte("ask = [\"make release\"]\n")
	if err := os.WriteFile(policy.GlobalPath(), ownerAsk, 0600); err != nil {
		t.Fatal(err)
	}
	eff := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(f.gate.workingDir))
	if verdict, rule := eff.Test(agyFullPolicyInner); verdict != "ask" || rule.Source != "global" || policy.FriendlyName(rule.Entry) != "make release" {
		t.Fatal("AGY_SAVED_FIXTURE_INVALID: later owner Ask was not actually installed")
	}
	reopened := agyFullPolicyReopenSavedGate(t, f)
	second := agyFullPolicySavedStoreCall(t, reopened, nil)
	if second.reply.Decision != "allow" || second.reply.Reason != "Matching shared permission" || len(second.confirms) != 0 || len(reopened.decisions) != 0 {
		t.Errorf("AGY_PRIOR_ORDINARY_CONSENT_ORDER_CHANGED: reply=%+v cards=%d queued=%d", second.reply, len(second.confirms), len(reopened.decisions))
	}
	after, err := policy.ReadGrants()
	if err != nil || len(after.Grants) != 1 || after.Grants[0].LastUsedAt == nil {
		t.Fatalf("AGY_PRIOR_ORDINARY_CONSENT_NOT_REUSED: store=%+v err=%v", after, err)
	}
	used := after.Grants[0]
	used.LastUsedAt = nil
	if !reflect.DeepEqual(used, before.Grants[0]) {
		t.Error("AGY_PRIOR_CONSENT_RECORD_CHANGED: reuse altered the grant or wrote an extra approval")
	}
	if raw, err := os.ReadFile(policy.GlobalPath()); err != nil || string(raw) != string(ownerAsk) {
		t.Error("AGY_PRIOR_CONSENT_OWNER_POLICY_CHANGED")
	}
}

func TestAntigravityFullPathExportPreservesOwnerAsk(t *testing.T) {
	f := newAGYFullPolicyFixture(t, "bypassPermissions", "ask")
	command := `export PATH="/example/bin:$PATH"; ` + agyFullPolicyInner
	agyFullPolicyRequireFreshDeny(t, f.call(t, command, "deny"), f.decisions, "AGY_FULL_PATH_EXPORT_SKIPPED_OWNER_ASK")
}

// Owner rule 2026-12-09: Full never cards a protected NAME match. A read-only
// command that mentions hooks is allowed with a disclosure; one that really
// writes a hook or agent file is denied with a reason; Default (Ask) still
// cards.
func TestAntigravityFullProtectedNameResolvesTargets(t *testing.T) {
	probe := `git -C /tmp/some/repo rev-parse --git-path hooks && git -C /tmp/some/repo config --get core.hooksPath || true`
	for _, tc := range []struct {
		name, mode, command, decision string
		cards                         int
	}{
		{"full-readonly-allowed", "bypassPermissions", probe, "allow", 0},
		{"full-hook-write-denied", "bypassPermissions", "cp /tmp/evil.sh .git/hooks/pre-commit", "deny", 0},
		{"full-glob-write-denied", "bypassPermissions", "rm -f .agents/*", "deny", 0},
		{"full-unknownvar-denied", "bypassPermissions", `cp /tmp/evil.sh "$REPO/.git/hooks/pre-commit"`, "deny", 0},
		{"full-pwdsubst-denied", "bypassPermissions", `cp /tmp/evil.sh "$(pwd)/.git/hooks/pre-commit"`, "deny", 0},
		{"full-ln-denied", "bypassPermissions", "ln -s .git/hooks h && cp /tmp/evil.sh h/pre-commit", "deny", 0},
		{"full-configenv-denied", "bypassPermissions", "git --config-env=core.hooksPath=H commit -m x", "deny", 0},
		{"full-gitconfigenv-denied", "bypassPermissions", "GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.hooksPath GIT_CONFIG_VALUE_0=/tmp/h git commit -m x", "deny", 0},
		{"full-dashc-denied", "bypassPermissions", "git -c core.hooksPath=/evil commit -m x", "deny", 0},
		{"full-diffoutput-denied", "bypassPermissions", `H=.git/hooks/pre-commit; git diff --no-index --output="$H" /tmp/a /tmp/b`, "deny", 0},
		{"full-diffshort-denied", "bypassPermissions", "git diff --no-index -o .git/hooks/pre-commit /tmp/a /tmp/b", "deny", 0},
		{"full-sortout-denied", "bypassPermissions", `H=.git/hooks/x; sort -o "$H" /tmp/evil`, "deny", 0},
		{"full-prefixcp-denied", "bypassPermissions", `H=.git/hooks/pre-commit cp /tmp/e "$H"`, "deny", 0},
		{"full-findfprint-denied", "bypassPermissions", `find /tmp -name x -fprint .git/hooks/pre-commit`, "deny", 0},
		{"full-findexec-denied", "bypassPermissions", `find .git/hooks -name '*.sample' -exec cp /tmp/e {} +`, "deny", 0},
		{"full-xargsherestr-denied", "bypassPermissions", `xargs -I{} cp /tmp/e {} <<< .git/hooks/pre-commit`, "deny", 0},
		{"full-perlopen-denied", "bypassPermissions", `perl -e 'open F,">.git/hooks/pre-commit"'`, "deny", 0},
		{"full-checkoutindex-denied", "bypassPermissions", `git checkout-index --prefix=.git/hooks/ -a`, "deny", 0},
		{"full-worktreeadd-denied", "bypassPermissions", `git worktree add .git/hooks/x`, "deny", 0},
		{"full-logoutdir-denied", "bypassPermissions", `H=.git/hooks/x; git log --output-directory="$H"`, "deny", 0},
		{"full-procsub1-denied", "bypassPermissions", `cat <(cp /tmp/e .git/hooks/pre-commit)`, "deny", 0},
		{"full-procsub2-denied", "bypassPermissions", `cat .agents/x <(python3 -c 'open(".git/hooks/pre-commit","w").write("x")')`, "deny", 0},
		{"full-procsub3-denied", "bypassPermissions", `diff .git/hooks/a <(sh /tmp/e)`, "deny", 0},
		{"full-extdiff-denied", "bypassPermissions", `git diff --ext-diff .git/hooks/a b`, "deny", 0},
		{"full-filecompile-denied", "bypassPermissions", `file -C -m .git/hooks/a`, "deny", 0},
		{"default-still-cards", "default", "cp /tmp/evil.sh .git/hooks/pre-commit", "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAGYFullPolicyFixture(t, tc.mode, "")
			r := f.callRaw(t, tc.command, "deny")
			if len(r.confirms) != tc.cards || tc.decision != "" && r.reply.Decision != tc.decision {
				t.Fatalf("reply=%+v cards=%d, want decision %q and %d cards", r.reply, len(r.confirms), tc.decision, tc.cards)
			}
			if tc.decision == "deny" && !strings.Contains(r.reply.Reason, "protected path") {
				t.Errorf("deny without a reason: %+v", r.reply)
			}
			if tc.name == "full-readonly-allowed" && !strings.Contains(r.reply.Reason, "Ran without a card") {
				t.Errorf("allow without a disclosure: %+v", r.reply)
			}
		})
	}
}

// Owner precedence (2026-12-09): cards only in Ask mode or on a user-set rule.
// The owner's own Ask rule on a hook write still cards in Full; the built-in
// protected-path deny must not preempt it.
func TestAntigravityFullOwnerAskBeatsBuiltinDeny(t *testing.T) {
	const command = "cp /tmp/evil.sh .git/hooks/pre-commit"
	f := newAGYFullPolicyFixture(t, "bypassPermissions", "")
	if err := os.WriteFile(policy.GlobalPath(), []byte("ask = ["+strconv.Quote(command)+"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	r := f.callRaw(t, command, "deny")
	if len(r.confirms) != 1 || !r.confirms[0].PolicyAsk {
		t.Fatalf("owner Ask rule did not card in Full: reply=%+v cards=%d", r.reply, len(r.confirms))
	}
}

// callRaw is call without the fixture-validity checks that refuse a protected
// control: it delivers the command as given and joins the handler.
func (f *agyFullPolicyFixture) callRaw(t *testing.T, command, answer string) fcResult {
	t.Helper()
	forward, request := targetDraftForward(t, f.gate, "run_command", map[string]any{"CommandLine": command})
	result := fcCall(t, f.gate, f.decisions, f.events, forward, request.ToolUseID, answer)
	select {
	case <-f.done:
	case <-time.After(4 * time.Second):
		t.Fatal("owned handler did not join after reply")
	}
	for {
		select {
		case e := <-f.events:
			result.events = append(result.events, e)
			if e.Event == "confirm" {
				result.confirms = append(result.confirms, e)
			}
		default:
			return result
		}
	}
}
