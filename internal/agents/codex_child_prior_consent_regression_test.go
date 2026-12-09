package agents

// Draft-regression controls, not a claimed RED on shipped main. Both phases
// use the real watched handler and owned fake; no grant is seeded via AddGrant.
import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/registry"
)

type codexPriorConsentObservation struct {
	cards  int
	events []ChatEvent
	text   string
}

func codexPriorConsentTurn(t *testing.T, root string, child, save, unattended bool, phase string) codexPriorConsentObservation {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_PARITY_ENGINE", "codex")
	t.Setenv("COMMANDEM_PARITY_COMMAND", parityInner)
	t.Setenv("COMMANDEM_PARITY_ROOT", root)
	childValue := ""
	if child {
		childValue = "1"
	}
	t.Setenv("COMMANDEM_PARITY_CODEX_CHILD_THREAD", childValue)
	decisions := make(chan decisionLine, 2)
	opts := ChatOpts{Project: "prior-child-consent", WorkingDir: root, Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true, Unattended: unattended, approvalConversation: "prior-consent-" + phase, approvalDecisions: decisions, approvalTimeout: 100 * time.Millisecond}
	if unattended {
		opts.approvalDecisions = nil
	}
	// Since 2026-12-09 an unattended launch never selects the watched
	// transport (CodexApprovalEnabled refuses it); the turn is still driven
	// directly so the handler's own no-owner fence stays covered.
	if CodexApprovalEnabled(opts) == unattended || !codexWatchedTransport(opts) || !codexFullAuto(opts) {
		t.Fatal("PRIOR_CHILD_INVALID: actual watched Full producer projection missing")
	}
	witness := filepath.Join(os.Getenv("HOME"), "prior-consent-argv-"+phase)
	wrapper := filepath.Join(os.Getenv("HOME"), "prior-consent-codex-"+phase)
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	body := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + quote(witness) + "\nexec " + quote(exe) + " -test.run=^TestPermissiveFamilyPolicyProviderChild$\n"
	if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", wrapper)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var observed codexPriorConsentObservation
	sid, runErr := runCodexApprovalTurn(ctx, opts, "", "owned", func(e ChatEvent) {
		observed.events = append(observed.events, e)
		if e.Event == "confirm" {
			observed.cards++
			if save {
				decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "allow", Scope: "project", Reason: "owned actual prior scoped consent"}
			}
		}
	})
	if runErr != nil || sid != "parity-thread" {
		t.Fatalf("PRIOR_CHILD_INVALID: actual owned protocol failed: sid=%q err=%v", sid, runErr)
	}
	raw, readErr := os.ReadFile(witness)
	if readErr != nil || string(raw) != "app-server\n--listen\nstdio://\n" {
		t.Fatalf("PRIOR_CHILD_INVALID: actual argv missing: %q err=%v", raw, readErr)
	}
	var transcript strings.Builder
	for _, event := range observed.events {
		transcript.WriteString(event.Text)
		transcript.WriteByte('\n')
	}
	observed.text = transcript.String()
	if child {
		for _, proof := range []string{"APPROVAL_THREAD=parity-child-thread", "APPROVAL_TURN=parity-child-turn", "APPROVAL_ITEM=parity-child-item"} {
			if !strings.Contains(observed.text, proof) {
				t.Fatalf("PRIOR_CHILD_INVALID: child request identity absent: %s transcript=%s", proof, observed.text)
			}
		}
	}
	return observed
}

func requireCodexPriorConsentSurvivesLaterAsk(t *testing.T, child bool, finalSource string) {
	t.Helper()
	root := parityFamilyPrivate(t)
	files := parityFamilyPolicy(t, root, paritySources[0], parityInner)
	registered, err := registry.Register(registry.ProjectConfig{Name: "prior-child-consent", WorkingDir: root})
	if err != nil {
		t.Fatal(err)
	}
	if rel, err := filepath.Rel(os.Getenv("COMMANDEM_HOME"), registered); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatal("PRIOR_CHILD_INVALID: registry is not private to this fixture")
	}
	projects, err := registry.Load()
	if err != nil || len(projects) != 1 || projects[0].Name != "prior-child-consent" {
		t.Fatalf("PRIOR_CHILD_INVALID: project identity unresolved: %v", err)
	}
	first := codexPriorConsentTurn(t, root, child, true, false, "save")
	if first.cards != 1 || !strings.Contains(first.text, "PARITY_DECISION=accept COMMAND="+parityInner) || !strings.Contains(first.text, "Permission saved (project):") {
		t.Fatalf("PRIOR_CHILD_SEED_INVALID: genuine first card did not save and join: cards=%d transcript=%s", first.cards, first.text)
	}
	before, err := policy.ReadGrants()
	if err != nil || len(before.Grants) != 1 || before.Grants[0].Provider != "codex" || before.Grants[0].Scope != "project" || before.Grants[0].Project != "prior-child-consent" || before.Grants[0].Conversation != "" || before.Grants[0].LastUsedAt != nil {
		t.Fatalf("PRIOR_CHILD_SEED_INVALID: actual card did not write one unused project grant: store=%+v err=%v", before, err)
	}
	wantActions, err := policy.GrantCommand(root, root, parityInner)
	if err != nil || !reflect.DeepEqual(before.Grants[0].Actions, wantActions) {
		t.Fatal("PRIOR_CHILD_SEED_INVALID: saved actions are not this exact ordinary request")
	}
	owner, project := policy.GlobalPath(), filepath.Join(root, "commandem.toml")
	files[owner], files[project] = []byte("# no owner restriction\n"), []byte("name = \"permissive-parity\"\n[policy]\n")
	wantRuleSource := "global"
	if finalSource == "owner" {
		files[owner] = []byte("ask = [\"make release target\"]\n")
	} else if finalSource == "repository" {
		files[project] = []byte("name = \"permissive-parity\"\n[policy]\nask = [\"make release target\"]\n")
		wantRuleSource = "project"
	} else {
		t.Fatalf("PRIOR_CHILD_INVALID: unexpected final source %q", finalSource)
	}
	for path, body := range files {
		if err := os.WriteFile(path, body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	eff := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(root))
	if verdict, rule := eff.Test(parityInner); verdict != "ask" || rule.Source != wantRuleSource || policy.FriendlyName(rule.Entry) != parityInner {
		t.Fatalf("PRIOR_CHILD_INVALID: later new Ask not installed: verdict=%q source=%q entry=%q", verdict, rule.Source, rule.Entry)
	}
	second := codexPriorConsentTurn(t, root, child, false, true, "reuse")
	if second.cards != 0 || !strings.Contains(second.text, "PARITY_DECISION=accept COMMAND="+parityInner) || !strings.Contains(second.text, "Allowed by shared permission:") {
		t.Errorf("PRIOR_CHILD_CONSENT_ORDER_CHANGED: child=%v source=%s cards=%d transcript=%s", child, finalSource, second.cards, second.text)
	}
	after, err := policy.ReadGrants()
	if err != nil || len(after.Grants) != 1 || after.Grants[0].LastUsedAt == nil {
		t.Fatalf("PRIOR_CHILD_CONSENT_NOT_REUSED: child=%v store=%+v err=%v", child, after, err)
	}
	used := after.Grants[0]
	used.LastUsedAt = nil
	if !reflect.DeepEqual(used, before.Grants[0]) {
		t.Error("PRIOR_CHILD_CONSENT_RECORD_CHANGED: reuse must alter only LastUsedAt")
	}
	for path, want := range files {
		if got, readErr := os.ReadFile(path); readErr != nil || string(got) != string(want) {
			t.Errorf("PRIOR_CHILD_POLICY_CHANGED: %s err=%v", path, readErr)
		}
	}
}

func TestCodexChildPriorOrdinaryConsentSurvivesLaterAskWithoutOwner(t *testing.T) {
	for _, source := range []string{"owner", "repository"} {
		t.Run(source, func(t *testing.T) {
			requireCodexPriorConsentSurvivesLaterAsk(t, true, source)
		})
	}
}

func TestCodexParentPriorOrdinaryConsentSurvivesLaterAskWithoutOwner(t *testing.T) {
	for _, source := range []string{"owner", "repository"} {
		t.Run(source, func(t *testing.T) {
			requireCodexPriorConsentSurvivesLaterAsk(t, false, source)
		})
	}
}
