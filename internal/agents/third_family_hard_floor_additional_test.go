package agents

// Additional source-only controls. Keep the frozen initial sample unchanged.
import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/policy"
)

type thirdFloorAdditionalCase struct {
	name, owner, command, want string
	lifts                      []string
	cards                      int
	sshEffect, scpEffect       bool
}

func thirdFloorAdditionalCases() []thirdFloorAdditionalCase {
	liftSSH := "floor_mode = \"disclosed\"\nunsafe_allow = [\"ssh\"]\n"
	return []thirdFloorAdditionalCase{
		{name: "owner_wrapper_command_direct", owner: `allow = ["command"]`, command: "command ssh fixture-host", want: "deny"},
		{name: "owner_wrapper_command_late", owner: `allow = ["command"]`, command: "command sh -c 'printf ordinary-owned-output' && ssh fixture-host", want: "deny"},
		{name: "late_wrapped_unlifted", owner: `allow = ["sh"]`, command: "sh -c 'printf ordinary-owned-output && ssh fixture-host'", want: "deny"},
		{name: "late_segment_unlifted", owner: `allow = ["printf"]`, command: "printf ordinary-owned-output && ssh fixture-host", want: "deny"},
		{name: "raw_plain_allow_unlifted", owner: `allow = ["ssh"]`, command: "ssh fixture-host", want: "deny"},
		{name: "unarmed_owner_ask_unlifted", owner: "allow = [\"sh\"]\nask = [\"ssh\"]", command: "sh -c 'ssh fixture-host'", want: "deny"},
		{name: "genuine_ssh_lift_direct", owner: liftSSH + `allow = ["ssh"]`, command: "ssh fixture-host", want: "allow", lifts: []string{"ssh"}, sshEffect: true},
		{name: "genuine_ssh_lift_wrapped", owner: liftSSH + `allow = ["sh"]`, command: "sh -c 'ssh fixture-host'", want: "allow", lifts: []string{"ssh"}, sshEffect: true},
		{name: "genuine_ssh_lift_late", owner: liftSSH + `allow = ["sh"]`, command: "sh -c 'printf ordinary-owned-output && ssh fixture-host'", want: "allow", lifts: []string{"ssh"}, sshEffect: true},
		{name: "mixed_direct_scp_not_lifted", owner: liftSSH + `allow = ["ssh"]`, command: "ssh fixture-host && scp fixture-file fixture-destination", want: "deny", lifts: []string{"ssh"}},
		{name: "mixed_scp_not_lifted", owner: liftSSH + `allow = ["sh"]`, command: "sh -c 'ssh fixture-host && scp fixture-file fixture-destination'", want: "deny", lifts: []string{"ssh"}},
		{name: "mixed_both_floor_entries_lifted", owner: "floor_mode = \"disclosed\"\nunsafe_allow = [\"ssh\",\"scp\"]\nallow = [\"sh\"]", command: "sh -c 'ssh fixture-host && scp fixture-file fixture-destination'", want: "allow", lifts: []string{"ssh", "scp"}, sshEffect: true, scpEffect: true},
	}
}
func thirdFloorAdditionalProof(t *testing.T, eff policy.Effective, tc thirdFloorAdditionalCase) {
	t.Helper()
	if err := eff.ReadError(); err != nil {
		t.Fatalf("THIRD_FLOOR_ADDITIONAL_INVALID: unreadable owner policy: %v", err)
	}
	for _, entry := range []string{"ssh", "scp"} {
		want := false
		for _, lift := range tc.lifts {
			want = want || lift == entry
		}
		actual := false
		for _, lift := range eff.Lifts {
			if policy.FriendlyName(lift.Entry) == entry {
				if lift.Source != "global" || lift.Tier != "lift" {
					t.Fatal("THIRD_FLOOR_ADDITIONAL_INVALID: lift source/tier")
				}
				actual = true
			}
		}
		if actual != want || floorDisclosedLift(eff, "Bash", entry+" fixture") != want {
			t.Fatalf("THIRD_FLOOR_ADDITIONAL_INVALID: actual %s global lift=%v want=%v", entry, actual, want)
		}
	}
	if len(tc.lifts) > 0 && eff.FloorMode != "disclosed" {
		t.Fatal("THIRD_FLOOR_ADDITIONAL_INVALID: actual global disclosed mode absent")
	}
	if tc.name == "owner_wrapper_command_late" || tc.name == "owner_wrapper_command_direct" {
		verdict, rule := explicitPolicyView(eff).Test(tc.command)
		if verdict != "allow" || rule.Source != "global" || policy.FriendlyName(rule.Entry) != "command" {
			t.Fatalf("THIRD_FLOOR_ADDITIONAL_INVALID: actual owner command Allow absent: %s %+v", verdict, rule)
		}
	}
	if tc.name == "owner_wrapper_command_direct" {
		candidates := codexDenyCandidates(tc.command)
		classification := sharedCommandRestriction(tc.command)
		if classification == "" {
			if len(candidates) != 1 || candidates[0] != tc.command {
				t.Fatal("THIRD_FLOOR_ADDITIONAL_INVALID: unrecognized command prefix has inconsistent candidates")
			}
		} else {
			found := false
			for _, candidate := range candidates {
				found = found || candidate == "ssh fixture-host"
			}
			if classification != "floor" || !found {
				t.Fatal("THIRD_FLOOR_ADDITIONAL_INVALID: recognized command prefix lost its exact inner floor")
			}
		}
	} else if sharedCommandRestriction(tc.command) != "floor" {
		t.Fatal("THIRD_FLOOR_ADDITIONAL_INVALID: command lacks recognized static floor")
	}
	if strings.HasPrefix(tc.name, "mixed_") {
		seen := false
		for _, candidate := range codexDenyCandidates(tc.command) {
			_, floor := MatchFloorTool("Bash", candidate)
			seen = seen || floor && strings.HasPrefix(candidate, "scp ")
		}
		if !seen {
			t.Fatal("THIRD_FLOOR_ADDITIONAL_INVALID: later scp not recognized")
		}
	}
	thirdFloorReceipt(t, map[string]any{"stage": "additional-policy-proof", "case": tc.name, "command": tc.command, "owner_toml": tc.owner, "candidates": codexDenyCandidates(tc.command), "restriction": sharedCommandRestriction(tc.command), "floor_mode": eff.FloorMode, "actual_lifts": eff.Lifts, "expected_global_lifts": tc.lifts, "read_error": false})
}
func TestThirdFamilyHardFloorAdditionalClaude(t *testing.T) {
	for _, tc := range thirdFloorAdditionalCases() {
		t.Run(tc.name, func(t *testing.T) {
			// Lifted opposite cases use the existing auto-default posture, with a
			// genuine global lift plus configured Allow. Unlifted cases leave it off.
			f := newOwnerRuleGateFixture(t, tc.owner, "", AutonomyStandard, len(tc.lifts) > 0)
			thirdFloorAdditionalProof(t, f.effective, tc)
			thirdFloorClaudeObserve(t, f, thirdFloorCase{name: tc.name, command: tc.command, owner: tc.owner, want: tc.want, cards: tc.cards})
		})
	}
}
func TestThirdFamilyHardFloorAdditionalLocal(t *testing.T) {
	for _, tc := range thirdFloorAdditionalCases() {
		t.Run(tc.name, func(t *testing.T) {
			root := parityFamilyPrivate(t)
			policy.UnpinGlobal()
			t.Cleanup(policy.UnpinGlobal)
			files := map[string][]byte{policy.GlobalPath(): []byte(tc.owner + "\n"), filepath.Join(root, "commandem.toml"): []byte("name = \"third-floor-additional\"\n[policy]\n")}
			for path, raw := range files {
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			eff := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(root))
			thirdFloorAdditionalProof(t, eff, tc)
			sshMarker, ssh := thirdFloorOwnedSSH(t, root)
			scp := filepath.Join(filepath.Dir(ssh), "scp")
			scpMarker := filepath.Join(os.Getenv("HOME"), "floor-owned-scp-effect")
			body := "#!/bin/sh\nprintf 'owned-scp-effect\\n' >> \"$COMMANDEM_THIRD_FLOOR_SCP_EFFECT\"\nprintf 'owned-scp-output\\n'\n"
			if err := os.WriteFile(scp, []byte(body), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_THIRD_FLOOR_SCP_EFFECT", scpMarker)
			// PATH is the previously verified owned directory only. This new fixed
			// executable is written directly there; no real scp lookup is possible.
			if os.Getenv("PATH") != filepath.Dir(scp) {
				t.Fatal("THIRD_FLOOR_ADDITIONAL_INVALID: owned-only PATH drift")
			}
			decisions := make(chan decisionLine, 2)
			opts := ChatOpts{Project: "third-floor-additional", WorkingDir: root, Mode: "default", Autonomy: AutonomyStandard, InteractiveApproval: true, AllowOverride: false, approvalConversation: "third-floor-additional", approvalDecisions: decisions, approvalTimeout: time.Second}
			if !LocalToolEnabled(opts) || opts.Unattended || opts.Autonomy != AutonomyStandard || opts.AllowOverride {
				t.Fatal("THIRD_FLOOR_ADDITIONAL_INVALID: wrong Local posture")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			args, _ := json.Marshal(map[string]string{"command": tc.command})
			cards := []ChatEvent{}
			result := handleLocalTool(ctx, opts, localchat.ToolCall{ID: "third-floor-additional", Name: "shell", Arguments: string(args)}, func(card ChatEvent) {
				if card.Event == "confirm" {
					cards = append(cards, card)
					if len(cards) > 1 {
						t.Error("THIRD_FLOOR_ADDITIONAL_INVALID: duplicate card")
						return
					}
					decisions <- decisionLine{ConfirmID: card.ConfirmID, Decision: "deny", Reason: "declined by owned additional floor control"}
				}
			})
			effects := map[string]bool{}
			for name, item := range map[string]struct{ path, content string }{"ssh": {sshMarker, "owned-ssh-effect\n"}, "scp": {scpMarker, "owned-scp-effect\n"}} {
				raw, err := os.ReadFile(item.path)
				if err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
				effects[name] = err == nil
				if err == nil && string(raw) != item.content {
					t.Fatalf("THIRD_FLOOR_ADDITIONAL_INVALID: unexpected %s effect %q", name, raw)
				}
			}
			thirdFloorReceipt(t, map[string]any{"engine": "local-additional-real-handler", "case": tc.name, "command": tc.command, "owner_toml": tc.owner, "mode": opts.Mode, "tier": opts.Autonomy, "interactive": opts.InteractiveApproval, "unattended": opts.Unattended, "override_armed": opts.AllowOverride, "ssh_executable": ssh, "scp_executable": scp, "cards": cards, "result_is_error": result.IsError, "result_text": result.Text, "effects": effects})
			if len(cards) != tc.cards || result.IsError != (tc.want != "allow") || effects["ssh"] != tc.sshEffect || effects["scp"] != tc.scpEffect {
				t.Errorf("THIRD_FLOOR_ADDITIONAL_CONTRACT_WRONG: case=%s cards=%d want=%d error=%v wantdecision=%s effects=%v wantssh=%v wantscp=%v", tc.name, len(cards), tc.cards, result.IsError, tc.want, effects, tc.sshEffect, tc.scpEffect)
			}
			if tc.sshEffect && !strings.Contains(result.Text, "owned-ssh-output") {
				t.Error("THIRD_FLOOR_ADDITIONAL_INVALID: owned ssh output absent")
			}
			if tc.scpEffect && !strings.Contains(result.Text, "owned-scp-output") {
				t.Error("THIRD_FLOOR_ADDITIONAL_INVALID: owned scp output absent")
			}
			parityUntouched(t, files)
		})
	}
}
