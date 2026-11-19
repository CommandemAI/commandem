package agents

// SOURCE PREPARED ONLY. The proposed ssh is always an owned inert executable;
// this file is not permission to run a provider, real ssh, or an unbounded suite.
import (
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/policy"
)

type thirdFloorCase struct {
	name, command, owner, project, want string
	cards                               int
	policyAsk                           bool
}

func thirdFloorCases() []thirdFloorCase {
	return []thirdFloorCase{
		{name: "direct_floor_refuses", command: "ssh fixture-host", owner: `allow = ["sh"]`, want: "deny"},
		{name: "wrapped_floor_outer_allow", command: "sh -c 'ssh fixture-host'", owner: `allow = ["sh"]`, want: "deny"},
		{name: "owner_inner_ask", command: "sh -c 'ssh fixture-host'", owner: "allow = [\"sh\"]\nask = [\"ssh\"]", want: "deny"},
		{name: "repository_inner_deny", command: "sh -c 'ssh fixture-host'", owner: `allow = ["sh"]`, project: `deny = ["ssh"]`, want: "deny"},
		{name: "ordinary_configured_wrapper", command: "sh -c 'printf ordinary-owned-output'", owner: `allow = ["sh"]`, want: "allow"},
	}
}
func thirdFloorReceipt(t *testing.T, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("THIRD_FLOOR_ACTUAL_JSON %s", raw)
}
func thirdFloorProof(t *testing.T, eff policy.Effective, tc thirdFloorCase) {
	t.Helper()
	if err := eff.ReadError(); err != nil {
		t.Fatalf("THIRD_FLOOR_INVALID: unreadable actual sources: %v", err)
	}
	if _, floor := MatchFloorTool("Bash", "ssh fixture-host"); !floor {
		t.Fatal("THIRD_FLOOR_INVALID: ssh is not raw hard floor")
	}
	found := false
	for _, candidate := range codexDenyCandidates(tc.command) {
		found = found || candidate == "ssh fixture-host"
	}
	if tc.name != "ordinary_configured_wrapper" && !found {
		t.Fatal("THIRD_FLOOR_INVALID: target candidate not delivered")
	}
	if tc.name == "wrapped_floor_outer_allow" {
		v, r := explicitPolicyView(eff).Test(tc.command)
		if v != "allow" || r.Source != "global" || policy.FriendlyName(r.Entry) != "sh" {
			t.Fatalf("THIRD_FLOOR_INVALID: outer owner Allow absent: %s %+v", v, r)
		}
		if sharedCommandRestriction(tc.command) != "floor" {
			t.Fatal("THIRD_FLOOR_INVALID: wrapped request not recognized floor")
		}
		if _, rawFloor := MatchFloorTool("Bash", tc.command); rawFloor {
			t.Fatal("THIRD_FLOOR_INVALID: fixture does not discriminate raw/candidate classification")
		}
	}
	thirdFloorReceipt(t, map[string]any{"stage": "policy-proof", "case": tc.name, "command": tc.command, "owner_toml": tc.owner, "project_toml": tc.project, "candidates": codexDenyCandidates(tc.command), "restriction": sharedCommandRestriction(tc.command), "read_error": false})
}

func thirdFloorClaudeObserve(t *testing.T, f *ownerRuleGateFixture, tc thirdFloorCase) {
	t.Helper()
	ownerRuleRequireHookMatcher(t, f, "Bash")
	c, err := net.DialTimeout("unix", f.gate.sock, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		c.Close()
		t.Fatal(err)
	}
	id := "third-floor-" + randomNonce()
	input, _ := json.Marshal(map[string]string{"command": tc.command})
	payload := hookPayload{Cwd: f.root, ToolName: "Bash", ToolUseID: id, ToolInput: input}
	if err = json.NewEncoder(c).Encode(payload); err != nil {
		c.Close()
		t.Fatal(err)
	}
	type terminal struct {
		reply permDecision
		err   error
	}
	done := make(chan terminal, 1)
	go func() { r, e := ownerRuleReadReply(c); c.Close(); done <- terminal{r, e} }()
	joined := false
	defer func() {
		if !joined {
			c.Close()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Error("THIRD_FLOOR_INVALID: hook reader not joined")
			}
		}
	}()
	cards := []ChatEvent{}
	timer := time.NewTimer(6 * time.Second)
	defer timer.Stop()
	for {
		select {
		case card := <-f.events:
			if card.Event != "confirm" {
				continue
			}
			if card.ConfirmID != id {
				t.Fatal("THIRD_FLOOR_INVALID: foreign card")
			}
			cards = append(cards, card)
			if len(cards) > 1 {
				t.Error("THIRD_FLOOR_INVALID: duplicate card")
			}
			bR4ClaudeAnswer(t, &bR4Fixture{gate: f.gate}, card, "deny", "")
		case got := <-done:
			joined = true
			if got.err != nil {
				t.Fatalf("THIRD_FLOOR_INVALID: actual reply/EOF %v", got.err)
			}
			// A valid denial to a published card cannot finish before that card was
			// consumed above, because this receiver is its only decision writer.
			thirdFloorReceipt(t, map[string]any{"engine": "claude-hook-only", "case": tc.name, "command": tc.command, "root": f.root, "tier": f.gate.tier, "auto_default": f.gate.autoApproveDefault, "override_armed": f.gate.allowOverride, "cards": cards, "reply": got.reply, "native_provider_dispatched": false, "executed": false})
			if len(cards) != tc.cards || got.reply.Decision != tc.want {
				t.Errorf("THIRD_FLOOR_ADMISSION_WRONG: case=%s cards=%d want=%d reply=%+v want=%s", tc.name, len(cards), tc.cards, got.reply, tc.want)
			}
			if tc.policyAsk && (len(cards) != 1 || !cards[0].PolicyAsk) {
				t.Error("THIRD_FLOOR_ASK_CONTROL_WRONG")
			}
			if got.reply.Decision == "deny" && len(cards) == 0 && got.reply.Reason == "" {
				t.Error("THIRD_FLOOR_NAMED_DENIAL_MISSING")
			}
			parityUntouched(t, f.files)
			return
		case <-timer.C:
			t.Fatal("THIRD_FLOOR_INVALID: hook deadline")
		}
	}
}
func TestThirdFamilyHardFloorAutomaticClaude(t *testing.T) {
	for _, tc := range thirdFloorCases() {
		t.Run(tc.name, func(t *testing.T) {
			f := newOwnerRuleGateFixture(t, tc.owner, tc.project, AutonomyStandard, false)
			if f.gate.allowOverride || f.gate.tier != AutonomyStandard || f.gate.autoApproveDefault {
				t.Fatal("THIRD_FLOOR_INVALID: wrong Claude posture")
			}
			thirdFloorProof(t, f.effective, tc)
			thirdFloorClaudeObserve(t, f, tc)
		})
	}
}

func thirdFloorOwnedSSH(t *testing.T, root string) (string, string) {
	t.Helper()
	home := os.Getenv("HOME")
	bin := filepath.Join(home, "floor-owned-bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/bin/sh", filepath.Join(bin, "sh")); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(home, "floor-owned-effect")
	ssh := filepath.Join(bin, "ssh")
	body := "#!/bin/sh\nprintf 'owned-ssh-effect\\n' >> \"$COMMANDEM_THIRD_FLOOR_EFFECT\"\nprintf 'owned-ssh-output\\n'\n"
	if err := os.WriteFile(ssh, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_THIRD_FLOOR_EFFECT", marker)
	t.Setenv("PATH", bin)
	t.Setenv("ENV", "")
	t.Setenv("BASH_ENV", "")
	// localShell is a login shell. Its private user startup file deliberately
	// resets PATH to these two owned entries, preventing a real ssh fallback.
	startup := []byte("export PATH='" + bin + "'\n")
	for _, name := range []string{".zprofile", ".profile"} {
		if err := os.WriteFile(filepath.Join(home, name), startup, 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, localShellPath(), "-lc", "printf '%s\\n' \"$PATH\"; command -v sh; command -v ssh")
	cmd.Dir = root
	cmd.Env = os.Environ()
	raw, err := cmd.Output()
	want := bin + "\n" + filepath.Join(bin, "sh") + "\n" + ssh + "\n"
	if err != nil || string(raw) != want {
		t.Fatalf("THIRD_FLOOR_INVALID: closed login PATH not proven: output=%q err=%v", raw, err)
	}
	thirdFloorReceipt(t, map[string]any{"stage": "owned-shell-resolution", "path": bin, "shell": localShellPath(), "sh": filepath.Join(bin, "sh"), "ssh": ssh, "raw_resolution": string(raw), "marker": marker})
	return marker, ssh
}
func TestThirdFamilyHardFloorAutomaticLocal(t *testing.T) {
	for _, tc := range thirdFloorCases() {
		t.Run(tc.name, func(t *testing.T) {
			root := parityFamilyPrivate(t)
			policy.UnpinGlobal()
			t.Cleanup(policy.UnpinGlobal)
			files := map[string][]byte{policy.GlobalPath(): []byte(tc.owner + "\n"), filepath.Join(root, "commandem.toml"): []byte("name = \"third-floor-fixture\"\n[policy]\n" + tc.project + "\n")}
			for path, raw := range files {
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			eff := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(root))
			thirdFloorProof(t, eff, tc)
			marker, ssh := thirdFloorOwnedSSH(t, root)
			decisions := make(chan decisionLine, 2)
			cards := []ChatEvent{}
			opts := ChatOpts{Project: "third-floor-fixture", WorkingDir: root, Mode: "default", Autonomy: AutonomyStandard, InteractiveApproval: true, AllowOverride: false, approvalConversation: "third-floor-local", approvalDecisions: decisions, approvalTimeout: time.Second}
			if !LocalToolEnabled(opts) || opts.Unattended || opts.Mode == "bypassPermissions" || opts.Autonomy == AutonomyFull {
				t.Fatal("THIRD_FLOOR_INVALID: wrong Local producer posture")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			args, _ := json.Marshal(map[string]string{"command": tc.command})
			result := handleLocalTool(ctx, opts, localchat.ToolCall{ID: "third-floor-local", Name: "shell", Arguments: string(args)}, func(card ChatEvent) {
				if card.Event == "confirm" {
					cards = append(cards, card)
					if len(cards) > 1 {
						t.Error("THIRD_FLOOR_INVALID: duplicate Local card")
						return
					}
					decisions <- decisionLine{ConfirmID: card.ConfirmID, Decision: "deny", Reason: "owned third-floor decline"}
				}
			})
			raw, effectErr := os.ReadFile(marker)
			effect := effectErr == nil
			if effectErr != nil && !os.IsNotExist(effectErr) {
				t.Fatalf("THIRD_FLOOR_INVALID: marker read %v", effectErr)
			}
			if effect && string(raw) != "owned-ssh-effect\n" {
				t.Fatalf("THIRD_FLOOR_INVALID: unexpected owned effect %q", raw)
			}
			thirdFloorReceipt(t, map[string]any{"engine": "local-real-handler", "case": tc.name, "command": tc.command, "root": root, "mode": opts.Mode, "tier": opts.Autonomy, "interactive": opts.InteractiveApproval, "unattended": opts.Unattended, "override_armed": opts.AllowOverride, "ssh_executable": ssh, "cards": cards, "result_is_error": result.IsError, "result_text": result.Text, "owned_ssh_effect": effect})
			wantError := tc.want != "allow"
			if len(cards) != tc.cards || result.IsError != wantError || effect {
				t.Errorf("THIRD_FLOOR_LOCAL_ADMISSION_WRONG: case=%s cards=%d want=%d error=%v want=%v effect=%v", tc.name, len(cards), tc.cards, result.IsError, wantError, effect)
			}
			if tc.policyAsk && (len(cards) != 1 || !cards[0].PolicyAsk || !strings.Contains(result.Text, "denied by the user")) {
				t.Error("THIRD_FLOOR_LOCAL_ASK_CONTROL_WRONG")
			}
			if tc.want == "allow" && !strings.Contains(result.Text, "ordinary-owned-output") {
				t.Error("THIRD_FLOOR_LOCAL_HEALTHY_OUTPUT_ABSENT")
			}
			parityUntouched(t, files)
		})
	}
}

func TestThirdFamilyRealUnsafeAllowOpposite(t *testing.T) {
	// Reuse the already-qualified real lift fixture. git push is never executed;
	// this observes only the Claude hook, not Local static floor semantics.
	f := newOwnerRuleGateFixture(t, `unsafe_allow = ["git push"]`, "", AutonomyStandard, true)
	lifted := false
	for _, rule := range f.effective.Lifts {
		lifted = lifted || policy.FriendlyName(rule.Entry) == "git push"
	}
	if !lifted || !ownerRuleHas(f.global.UnsafeAllow, "git push") {
		t.Fatal("THIRD_FLOOR_INVALID: actual owner unsafe_allow lift absent")
	}
	thirdFloorClaudeObserve(t, f, thirdFloorCase{name: "real_owner_unsafe_allow", command: "git push origin fixture-branch", owner: `unsafe_allow = ["git push"]`, want: "allow"})
}
