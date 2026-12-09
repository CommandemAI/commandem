package agents

// These controls call the real watched RPC receiver with constructor-time
// ChatOpts and the existing owned child-thread provider. They do not claim
// that an unarmed or agent-run producer normally selects the watched bridge.
import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func observeCodexChildPolicyPosture(t *testing.T, source paritySource, posture string, wantCards int, wantDecision string) {
	t.Helper()
	root := parityFamilyPrivate(t)
	files := parityFamilyPolicy(t, root, source, parityInner)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_PARITY_ENGINE", "codex")
	t.Setenv("COMMANDEM_PARITY_COMMAND", parityInner)
	t.Setenv("COMMANDEM_PARITY_ROOT", root)
	t.Setenv("COMMANDEM_PARITY_CODEX_CHILD_THREAD", "1")
	decisions := make(chan decisionLine, 2)
	opts := ChatOpts{Project: "permissive-parity", WorkingDir: root, Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true, approvalConversation: "child-posture-conversation", approvalDecisions: decisions, approvalTimeout: 100 * time.Millisecond}
	switch posture {
	case "unattended":
		opts.Unattended, opts.approvalDecisions = true, nil
	case "missing_receiver":
		opts.approvalDecisions = nil
	case "unarmed":
		opts.InteractiveApproval = false
	case "agent_run":
		t.Setenv("COMMANDEM_AGENT_RUN", "1")
	case "plugin":
		t.Setenv("COMMANDEM_PLUGIN", "1")
	case "interactive_allow":
	default:
		t.Fatalf("CHILD_POSTURE_INVALID: unknown posture %q", posture)
	}
	if !codexFullAuto(opts) {
		t.Fatal("CHILD_POSTURE_INVALID: Full was not delivered")
	}
	producerEnabled := CodexApprovalEnabled(opts)
	if posture == "unattended" && !codexWatchedTransport(opts) {
		t.Fatal("CHILD_POSTURE_INVALID: unattended Full left the watched transport (deny rules would not run)")
	}
	if (posture == "unarmed" || posture == "agent_run" || posture == "unattended") == producerEnabled {
		t.Fatalf("CHILD_POSTURE_INVALID: unexpected producer projection for %s: %v", posture, producerEnabled)
	}
	wrapper, witness := filepath.Join(os.Getenv("HOME"), "child-posture-codex"), filepath.Join(os.Getenv("HOME"), "child-posture-argv")
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	body := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + quote(witness) + "\nexec " + quote(exe) + " -test.run=^TestPermissiveFamilyPolicyProviderChild$\n"
	if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", wrapper)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cards := 0
	var events []ChatEvent
	sid, runErr := runCodexApprovalTurn(ctx, opts, "", "owned", func(e ChatEvent) {
		events = append(events, e)
		if e.Event == "confirm" {
			cards++
			if posture == "interactive_allow" {
				if e.ConfirmID == "" || e.Tool != "Bash" || !strings.Contains(e.ToolInput, parityInner) {
					t.Error("CHILD_POSTURE_INVALID: incomplete actual approval card")
				}
				decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "allow", Reason: "owned child posture approval"}
			}
		}
	})
	if runErr != nil || sid != "parity-thread" {
		t.Fatalf("CHILD_POSTURE_INVALID: actual owned protocol failed: sid=%q err=%v", sid, runErr)
	}
	raw, readErr := os.ReadFile(witness)
	if readErr != nil || string(raw) != "app-server\n--listen\nstdio://\n" {
		t.Fatalf("CHILD_POSTURE_INVALID: actual argv missing: %q err=%v", raw, readErr)
	}
	var transcript strings.Builder
	for _, e := range events {
		transcript.WriteString(e.Text)
		transcript.WriteByte('\n')
	}
	text := transcript.String()
	for _, proof := range []string{"APPROVAL_THREAD=parity-child-thread", "APPROVAL_TURN=parity-child-turn", "APPROVAL_ITEM=parity-child-item", "PARITY_DECISION=" + wantDecision + " COMMAND=" + parityInner} {
		if !strings.Contains(text, proof) {
			t.Errorf("CHILD_POLICY_POSTURE_REPLY_WRONG: source=%s posture=%s missing=%q transcript=%s", source.name, posture, proof, text)
		}
	}
	if cards != wantCards {
		t.Errorf("CHILD_POLICY_POSTURE_CARD_WRONG: source=%s posture=%s got=%d want=%d", source.name, posture, cards, wantCards)
	}
	if source.verdict == "ask" && posture != "interactive_allow" && (!strings.Contains(text, "Sub-agent policy Ask") || !strings.Contains(text, "make release") || !strings.Contains(text, "interactive owner approval")) {
		t.Errorf("CHILD_POLICY_POSTURE_REFUSAL_UNNAMED: source=%s posture=%s transcript=%s", source.name, posture, text)
	}
	receipt, marshalErr := json.Marshal(map[string]any{"source": source.name, "posture": posture, "producer_enabled": producerEnabled, "cards": cards, "transcript": text})
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	t.Logf("CHILD_POSTURE_ACTUAL_RPC_JSON %s", receipt)
	parityUntouched(t, files)
}

func TestCodexChildPolicyAskRequiresLiveOwner(t *testing.T) {
	for _, source := range paritySources[:2] {
		t.Run(source.name, func(t *testing.T) {
			for _, posture := range []string{"unattended", "missing_receiver", "unarmed", "agent_run", "plugin"} {
				t.Run(posture, func(t *testing.T) {
					observeCodexChildPolicyPosture(t, source, posture, 0, "decline")
				})
			}
		})
	}
}

func TestCodexChildPolicyAskDeliversActualOwnerAllow(t *testing.T) {
	for _, source := range paritySources[:2] {
		t.Run(source.name, func(t *testing.T) {
			observeCodexChildPolicyPosture(t, source, "interactive_allow", 1, "accept")
		})
	}
}

func TestCodexChildUnruledUnattendedFullStillAllows(t *testing.T) {
	observeCodexChildPolicyPosture(t, paritySources[4], "unattended", 0, "accept")
}
