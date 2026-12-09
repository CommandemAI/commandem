package agents

// Third-review candidate forms. The actual watched handler receives the
// existing owned child-thread provider; no grant is seeded via AddGrant.
import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/registry"
)

type thirdCandidateConsentObservation struct {
	cards  int
	events []ChatEvent
	text   string
}

func thirdCandidateConsentTurn(t *testing.T, root string, child, save, unattended bool, phase, command string) thirdCandidateConsentObservation {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_PARITY_ENGINE", "codex")
	t.Setenv("COMMANDEM_PARITY_COMMAND", command)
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
	var observed thirdCandidateConsentObservation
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
	receipt, marshalErr := json.Marshal(map[string]any{"command": command, "child": child, "save": save, "unattended": unattended, "phase": phase, "cards": observed.cards, "transcript": observed.text})
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	t.Logf("THIRD_CANDIDATE_ACTUAL_RPC_JSON %s", receipt)
	if child {
		for _, proof := range []string{"APPROVAL_THREAD=parity-child-thread", "APPROVAL_TURN=parity-child-turn", "APPROVAL_ITEM=parity-child-item"} {
			if !strings.Contains(observed.text, proof) {
				t.Fatalf("PRIOR_CHILD_INVALID: child request identity absent: %s transcript=%s", proof, observed.text)
			}
		}
	}
	return observed
}

func requireThirdCandidateConsentSurvivesLaterAsk(t *testing.T, child bool, finalSource, command string) {
	t.Helper()
	root := parityFamilyPrivate(t)
	files := parityFamilyPolicy(t, root, paritySources[0], command)
	parityCandidateProof(t, command)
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
	first := thirdCandidateConsentTurn(t, root, child, true, false, "save", command)
	if first.cards != 1 || !strings.Contains(first.text, "PARITY_DECISION=accept COMMAND="+command) || !strings.Contains(first.text, "Permission saved (project):") {
		t.Fatalf("PRIOR_CHILD_SEED_INVALID: genuine first card did not save and join: cards=%d transcript=%s", first.cards, first.text)
	}
	before, err := policy.ReadGrants()
	if err != nil || len(before.Grants) != 1 || before.Grants[0].Provider != "codex" || before.Grants[0].Scope != "project" || before.Grants[0].Project != "prior-child-consent" || before.Grants[0].Conversation != "" || before.Grants[0].LastUsedAt != nil {
		t.Fatalf("PRIOR_CHILD_SEED_INVALID: actual card did not write one unused project grant: store=%+v err=%v", before, err)
	}
	wantActions, err := policy.GrantCommand(root, root, command)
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
	if note, ask := policyAskMatch(eff, "Bash", command); !ask || !strings.Contains(note, parityInner) {
		t.Fatalf("THIRD_CANDIDATE_INVALID: later Ask did not resolve on the real recognized proposal: ask=%v note=%q", ask, note)
	}
	second := thirdCandidateConsentTurn(t, root, child, false, true, "reuse", command)
	if second.cards != 0 || !strings.Contains(second.text, "PARITY_DECISION=accept COMMAND="+command) || !strings.Contains(second.text, "Allowed by shared permission:") {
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

// Three-case sample: the policy and request arrive on the actual child RPC.
// A blanket allow or blanket decline cannot satisfy all three controls.
func TestThirdReviewCodexChildCandidateSample(t *testing.T) {
	for _, source := range []paritySource{paritySources[0], paritySources[2], paritySources[4]} {
		t.Run(source.name, func(t *testing.T) {
			parityFamilyRPCThread(t, "codex", source, parityForms[1].command, true)
		})
	}
}

func TestThirdReviewCodexChildCandidateMatrix(t *testing.T) {
	for _, form := range parityForms[1:] {
		t.Run(form.name, func(t *testing.T) {
			for _, source := range paritySources {
				t.Run(source.name, func(t *testing.T) {
					parityFamilyRPCThread(t, "codex", source, form.command, true)
				})
			}
		})
	}
}

func TestThirdReviewCodexChildCandidateWithoutOwner(t *testing.T) {
	for _, form := range parityForms[1:] {
		t.Run(form.name, func(t *testing.T) {
			for _, source := range []paritySource{paritySources[0], paritySources[1], paritySources[4]} {
				t.Run(source.name, func(t *testing.T) {
					root := parityFamilyPrivate(t)
					files := parityFamilyPolicy(t, root, source, form.command)
					parityCandidateProof(t, form.command)
					actual := thirdCandidateConsentTurn(t, root, true, false, true, "fresh-no-owner", form.command)
					decision := "decline"
					if source.verdict == "allow" {
						decision = "accept"
					}
					if actual.cards != 0 || !strings.Contains(actual.text, "PARITY_DECISION="+decision+" COMMAND="+form.command) {
						t.Errorf("THIRD_CHILD_NO_OWNER_POLICY_WRONG: source=%s cards=%d transcript=%s", source.name, actual.cards, actual.text)
					}
					if source.verdict == "ask" && (!strings.Contains(actual.text, "Sub-agent policy Ask") || !strings.Contains(actual.text, "make release") || !strings.Contains(actual.text, "unattended")) {
						t.Errorf("THIRD_CHILD_NO_OWNER_REFUSAL_UNNAMED: transcript=%s", actual.text)
					}
					parityUntouched(t, files)
				})
			}
		})
	}
}

func TestThirdReviewCodexChildCandidateSavedConsent(t *testing.T) {
	for _, form := range parityForms[1:] {
		t.Run(form.name, func(t *testing.T) {
			for _, source := range []string{"owner", "repository"} {
				t.Run(source, func(t *testing.T) {
					requireThirdCandidateConsentSurvivesLaterAsk(t, true, source, form.command)
				})
			}
		})
	}
}

func TestThirdReviewCodexParentCandidateSavedConsent(t *testing.T) {
	for _, form := range parityForms[1:] {
		t.Run(form.name, func(t *testing.T) {
			for _, source := range []string{"owner", "repository"} {
				t.Run(source, func(t *testing.T) {
					requireThirdCandidateConsentSurvivesLaterAsk(t, false, source, form.command)
				})
			}
		})
	}
}
