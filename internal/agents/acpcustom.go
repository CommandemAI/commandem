package agents

// Custom ACP agents (roadmap Mission 806): drive any ACP-speaking CLI a user
// declares in internal/acpagent's acp_agents.toml, through `--agent
// acp:<name>`, with NO Commandem code change per CLI. The generic wire
// engine is acpengine.go, shared byte-for-byte with Gemini's built-in
// adapter (geminiacp.go); this file is the small binding: resolve+launch
// the declared binary under its declared sandbox posture, and refuse the
// one mode Commandem cannot honestly support for an unverified CLI.
//
// See docs/acp-agents.md for the schema, the mode-mapping table, and the
// honest-limits list (what Commandem can and cannot confine for an
// arbitrary ACP agent).

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/acpagent"
	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/childenv"
	"github.com/CommandemAI/commandem/internal/cliupdate"
	"github.com/CommandemAI/commandem/internal/egressproxy"
	"github.com/CommandemAI/commandem/internal/safegit"
	"github.com/CommandemAI/commandem/internal/sandbox"
	"github.com/CommandemAI/commandem/internal/worktree"
)

// acpCustomAgent is the TurnAgent binding for one declared acpagent.Profile.
// Unlike codex/gemini/local, a custom ACP CLI has no separate one-way
// "plain" resume-per-turn transport Commandem has verified -- ACP
// (acpengine.go) is its only interface. runAgentTurnPreflighted intercepts
// every acp:-prefixed agent before Command/MapEvent would ever run (the
// same interception codex/gemini/local already get when their own gated
// transport applies), so those two methods exist only to satisfy the
// TurnAgent interface; reaching them is an internal wiring bug, not a user
// error, so they fail loudly rather than silently doing nothing.
type acpCustomAgent struct {
	name    string // routing id, acpagent.RoutingName(profile) = "acp:<name>"
	profile string // the acpagent.Profile name (routing id minus "acp:")
}

func newACPCustomAgent(profileName string) *acpCustomAgent {
	return &acpCustomAgent{name: acpagent.RoutingName(profileName), profile: profileName}
}

func (a *acpCustomAgent) Name() string { return a.name }

func (a *acpCustomAgent) Command(ctx context.Context, workingDir, _, _, _, _, _ string) *exec.Cmd {
	msg := a.name + ": internal error -- a custom ACP agent has no plain transport and runAgentTurnPreflighted should have intercepted this turn before Command was called; please report this"
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", "echo "+shellQuote(msg)+" >&2; exit 1")
	cmd.Dir = workingDir
	return cmd
}

func (a *acpCustomAgent) MapEvent([]byte, time.Time) ([]ChatEvent, string) { return nil, "" }

// acpCustomCommand builds the generic engine's buildCommand for one declared
// profile: resolve the binary, apply the declared env, and either run it
// unconfined (SandboxNone, the goose-style disclosed opt-out) or wrap it in
// Commandem's seatbelt write+network confinement (SandboxConfined, the same
// mechanism geminiACPCommand uses, generalized to an operator-declared
// allow-list instead of a hardcoded Google host).
func acpCustomCommand(profile acpagent.Profile) func(ctx context.Context, opts ChatOpts) (*exec.Cmd, func(), error) {
	return func(ctx context.Context, opts ChatOpts) (*exec.Cmd, func(), error) {
		bin := profile.Path()
		if bin == "" {
			return nil, func() {}, fmt.Errorf("acp agent %q: %q was not found on Commandem's search path", profile.Name, profile.Command)
		}
		args := profile.Args
		if profile.Name == "copilot" && opts.Model != "" && opts.Model != "default" {
			if !acpCatalogModelID.MatchString(opts.Model) {
				return nil, func() {}, fmt.Errorf("Copilot model ID is invalid")
			}
			args = append([]string{"--model", opts.Model}, args...)
		}
		env := childenv.WithoutServerTokens(os.Environ())
		for k, v := range profile.Env {
			env = append(env, k+"="+v)
		}
		env = acpagent.LaunchEnv(env, bin)
		if profile.Name == "copilot" && namedCopilotAccount(opts.Account) {
			if !filepath.IsAbs(opts.AgentHome) {
				return nil, func() {}, fmt.Errorf("Named Copilot account has no managed home")
			}
			token, err := copilotTokenForAccount(opts.Account)
			if err != nil {
				return nil, func() {}, err
			}
			env = copilotAccountEnv(env, opts.AgentHome, token)
		} else if profile.Name != "copilot" && profile.AccountHomeEnv != "" && opts.AgentHome != "" {
			if !filepath.IsAbs(opts.AgentHome) {
				return nil, func() {}, fmt.Errorf("ACP account home must be an absolute path")
			}
			env = withEnvVar(env, profile.AccountHomeEnv, opts.AgentHome)
		}
		switch profile.Sandbox {
		case acpagent.SandboxNone:
			cmd := exec.CommandContext(ctx, bin, args...)
			cmd.Dir = opts.WorkingDir
			cmd.Env = env
			applyRunID(cmd, ctx)
			return cmd, func() {}, nil
		case acpagent.SandboxConfined:
			if !sandbox.Available() {
				return nil, func() {}, fmt.Errorf("acp agent %q declares sandbox = \"confined\", which requires the macOS seatbelt sandbox (sandbox-exec); refusing to run the bidirectional process unconfined", profile.Name)
			}
			proxy, err := egressproxy.New(profile.EgressHosts)
			if err != nil {
				return nil, func() {}, fmt.Errorf("acp agent %q: egress proxy: %w", profile.Name, err)
			}
			name, args, ok := sandbox.WrapConfined(bin, args, []string{opts.WorkingDir}, terminalSandboxReadDenials()...)
			if !ok {
				_ = proxy.Close()
				return nil, func() {}, fmt.Errorf("acp agent %q: sandbox could not be applied", profile.Name)
			}
			cmd := exec.CommandContext(ctx, name, args...)
			cmd.Dir = opts.WorkingDir
			worktree.MarkConfined(opts.WorkingDir)
			px := "http://" + proxy.Addr()
			cmd.Env = append(env,
				"HTTPS_PROXY="+px, "HTTP_PROXY="+px, "ALL_PROXY="+px,
				"https_proxy="+px, "http_proxy="+px, "all_proxy="+px,
				"NO_PROXY=", "no_proxy=")
			applyRunID(cmd, ctx)
			return cmd, func() { _ = proxy.Close() }, nil
		default:
			// Unreachable in practice: every read of a Profile (acpagent.Load,
			// used by Get/List) validates Sandbox first, so a value outside
			// {confined, none} can never have been persisted. Fail loudly
			// rather than silently picking a posture if that invariant is
			// ever broken by a future change to the registry package.
			return nil, func() {}, fmt.Errorf("acp agent %q: unknown sandbox posture %q", profile.Name, profile.Sandbox)
		}
	}
}

func namedCopilotAccount(account string) bool {
	return account != "" && !strings.EqualFold(account, agentaccount.DefaultName)
}

func copilotAccountEnv(env []string, home, token string) []string {
	env = slices.DeleteFunc(env, func(entry string) bool {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "COPILOT_HOME", agentaccount.CopilotTokenEnv, "GH_TOKEN", "GITHUB_TOKEN":
			return true
		}
		return false
	})
	return append(env, "COPILOT_HOME="+home, agentaccount.CopilotTokenEnv+"="+token)
}

var copilotTokenForAccount = agentaccount.CopilotToken

func customACPApprovalEnabled(opts ChatOpts) bool {
	return opts.Mode != "plan" && sharedGrantCanAsk(opts.InteractiveApproval, opts.Unattended)
}

// runCustomACPTurn is the generic engine binding for a declared custom ACP
// CLI. plan mode is refused rather than silently running live: Commandem
// cannot verify an arbitrary CLI's own read-only semantics, so claiming read-only confinement
// here would be a safety claim Commandem cannot back. See docs/acp-agents.md
// for the full mode-mapping table (every other mode runs the ACP engine
// exactly as Gemini's does: existing grants/policy auto-resolve, a live
// approval channel gets a card, no channel folds to deny).
func runCustomACPTurn(ctx context.Context, profile acpagent.Profile, opts ChatOpts, resume, prompt string, emit func(ChatEvent)) (string, error) {
	if opts.Mode == "plan" {
		return "", fmt.Errorf("acp:%s: plan mode is not supported for a custom ACP agent (Commandem cannot verify an arbitrary CLI's own read-only mode); omit --mode plan, or declare the CLI's own read-only flag directly in its acp_agents.toml args", profile.Name)
	}
	opts.InteractiveApproval = customACPApprovalEnabled(opts) && opts.approvalDecisions != nil
	cfg := customACPConfig(profile)
	if profile.Name == "copilot" && namedCopilotAccount(opts.Account) {
		cfg.promptError = copilotAccountAuthError
		cfg.mapRequestError = func(method, message string) error {
			if err := copilotAccountAuthError(message); err != nil {
				return err
			}
			return fmt.Errorf("%s ACP %s: %s", cfg.display, method, oneLineWordsTrunc(message, 1000))
		}
	}
	return runACPApprovalTurn(ctx, cfg, opts, resume, prompt, emit)
}

func copilotAccountAuthError(message string) error {
	switch lower := strings.ToLower(message); {
	case strings.Contains(lower, "401 unauthorized"),
		strings.Contains(lower, "bad credentials"),
		strings.Contains(lower, "invalid token"),
		strings.Contains(lower, "token expired"),
		strings.Contains(lower, "token revoked"):
		return fmt.Errorf("This Copilot account's token expired or was revoked. Paste a new one in Account and sign-in.")
	default:
		return nil
	}
}

func customACPConfig(profile acpagent.Profile) acpConfig {
	return acpConfig{
		provider:              acpagent.RoutingName(profile.Name),
		display:               profile.DisplayLabel(),
		buildCommand:          acpCustomCommand(profile),
		requireLoadCapability: true,
	}
}

func loadACPChatHistory(ctx context.Context, cfg acpConfig, opts ChatOpts, resume string, emit func(ChatEvent)) (string, error) {
	if err := safegit.VerifyDir(opts.WorkingDir); err != nil {
		return resume, err
	}
	release, err := cliupdate.BeginAgentUse(cfg.provider)
	if err != nil {
		return resume, err
	}
	defer release()
	closeSlot, err := acquireAgentTurnSlot(ctx, cfg.provider, opts, emit)
	if err != nil {
		return resume, err
	}
	defer closeSlot()
	peer, err := openACPPeer(ctx, cfg, opts, false)
	if err != nil {
		return resume, err
	}
	sid, err := initializeACPSession(ctx, peer, cfg, opts, resume, true, emit)
	if err != nil {
		peer.close()
		return resume, err
	}
	if childCredentialsBound(ctx) {
		peer.close()
	} else {
		opts.acpPeerOwner.peer = peer
		peer.images.publish(sid, peer.imagePrompt)
	}
	return sid, nil
}
