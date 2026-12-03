package agents

// Watched Gemini turns use the Agent Client Protocol (ACP) instead of the
// one-way stream-json process. Gemini CLI 0.59 made --acp stable and, unlike
// headless -p, ACP keeps stdin available for session/request_permission
// responses. That lets Gemini use the same confirmation cards and
// provider-independent grants as Claude and Codex.
//
// The generic wire engine (session lifecycle, tool-call/permission framing,
// the shared grant/policy gate) now lives in acpengine.go, shared with any
// user-declared custom ACP agent (acpcustom.go, roadmap Mission 806). This
// file keeps only what is genuinely Gemini-specific: the gate deciding when
// ACP is used at all, launch-arg/sandbox/auth wiring for the `gemini`
// binary, and Gemini's own error-message vocabulary.

import (
	"context"
	"errors"
	"fmt"
	"github.com/CommandemAI/commandem/internal/worktree"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/egressproxy"
	"github.com/CommandemAI/commandem/internal/geminibin"
	"github.com/CommandemAI/commandem/internal/sandbox"
)

// GeminiApprovalEnabled requires a watching client. Plan is unavailable.
// Unattended runs and legacy native bypass never use this approval channel.
func GeminiApprovalEnabled(opts ChatOpts) bool {
	return opts.InteractiveApproval && os.Getenv("COMMANDEM_AGENT_RUN") != "1" && opts.Mode != "plan" &&
		(opts.Mode != "bypassPermissions" || opts.Autonomy.isBypassTier())
}

func geminiACPArgs(opts ChatOpts) []string {
	args := []string{"--acp", "--skip-trust"}
	switch opts.Mode {
	case "acceptEdits", "bypassPermissions":
		// Commandem's guarded bypass tier and accept-edits posture both let
		// Gemini apply edits while sending shell/outward requests to the ACP
		// client. Full auto never enters this function.
		args = append(args, "--approval-mode", "auto_edit")
	default:
		args = append(args, "--approval-mode", "default")
	}
	if opts.Model != "" && opts.Model != "default" {
		args = append(args, "--model", opts.Model)
	}
	return args
}

// Gemini's own -s wrapper reads stdin to EOF before re-execing inside
// sandbox-exec. ACP deliberately keeps stdin open, so `gemini --acp -s` never
// reaches initialize (verified against 0.59 with a 60-second probe). Wrap ACP
// directly instead: the Commandem profile confines writes to the workspace and
// Gemini's provider-owned state, and forces all egress through a proxy that
// permits only Google API hosts. This preserves the prior structural floor
// without depending on the vendor's one-shot stdin wrapper.
func geminiACPCommand(ctx context.Context, opts ChatOpts) (*exec.Cmd, func(), error) {
	if opts.Mode == "plan" {
		return nil, func() {}, ErrGeminiPlanUnavailable
	}
	bin := geminibin.Path()
	if bin == "" {
		return nil, func() {}, fmt.Errorf("%s", geminibin.NotFoundMsg)
	}
	if !sandbox.Available() {
		return nil, func() {}, fmt.Errorf("Gemini CLI ACP approvals require the macOS sandbox; refusing to run the bidirectional process unconfined")
	}
	home := opts.AgentHome
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return nil, func() {}, fmt.Errorf("Gemini CLI ACP home: %w", err)
		}
	}
	geminiDir := filepath.Join(home, ".gemini")
	if err := os.MkdirAll(geminiDir, 0700); err != nil {
		return nil, func() {}, fmt.Errorf("Gemini CLI ACP state directory: %w", err)
	}
	proxy, err := egressproxy.New([]string{".googleapis.com"})
	if err != nil {
		return nil, func() {}, fmt.Errorf("Gemini CLI ACP egress proxy: %w", err)
	}
	var authOverrideDir string
	var persona PersonaDelivery
	env := geminiEnvAt(opts.AgentHome)
	writable := []string{opts.WorkingDir, geminiDir}
	if GeminiKeyReady() {
		// Select the API-key route through a throwaway GEMINI_CLI_HOME holding
		// a settings copy with only the auth type forced (geminikeyhome.go).
		// The previous system-settings override is rejected by Gemini CLI 0.66
		// unless root-owned. The user's settings are only read; sessions still
		// land in the real archive through symlinks.
		persona = PersonaDeliveryFor("gemini", personaRouteFor("gemini", opts, ""), opts.Persona)
		authOverrideDir, _, err = geminiKeyAuthHomeWith(opts.AgentHome, persona.OverlayFiles)
		if err != nil {
			_ = proxy.Close()
			return nil, func() {}, err
		}
		env = withEnvVar(env, "GEMINI_CLI_HOME", authOverrideDir)
		writable = append(writable, authOverrideDir)
	}
	launch := geminiACPArgs(opts)
	if authOverrideDir != "" {
		launch = append(launch, persona.ResolveArgs(authOverrideDir)...)
	}
	name, args, ok := sandbox.WrapConfined(bin, launch, writable, terminalSandboxReadDenials()...)
	if !ok {
		_ = proxy.Close()
		_ = os.RemoveAll(authOverrideDir)
		return nil, func() {}, fmt.Errorf("Gemini CLI ACP sandbox could not be applied")
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = opts.WorkingDir
	worktree.MarkConfined(opts.WorkingDir)
	px := "http://" + proxy.Addr()
	cmd.Env = append(env,
		"COMMANDEM_GEMINI_ACP_SANDBOX=confined",
		"HTTPS_PROXY="+px, "HTTP_PROXY="+px, "ALL_PROXY="+px,
		"https_proxy="+px, "http_proxy="+px, "all_proxy="+px,
		"NO_PROXY=", "no_proxy=")
	applyRunID(cmd, ctx)
	return cmd, func() {
		_ = proxy.Close()
		if authOverrideDir != "" {
			_ = os.RemoveAll(authOverrideDir)
		}
	}, nil
}

func geminiACPRequestError(method, message string) (err error) {
	// This mapper is called only for a matched native JSON-RPC error response.
	defer func() { err = nativeProviderFailure(err, message) }()
	detail := oneLineTrunc(message, 1000)
	lower := strings.ToLower(detail)
	if retired := geminiRetiredModelError(detail); retired != nil {
		return retired
	}
	switch {
	case GeminiMessageIsIneligible(detail):
		// Server-side rejection of the consumer Google sign-in (same wording
		// as the headless path). Commandem sends protocolVersion 1 and a
		// clientInfo that the CLI accepts at initialize; neither is the
		// cause, and upgrading the CLI does not lift it.
		if GeminiKeyReady() {
			return fmt.Errorf("Gemini CLI rejected the consumer Google sign-in even though an API key is set, so the key route was not used for this turn. This is not a Commandem or CLI-version problem; check that the key is valid and run `commandem model --agent gemini --check-account --json` (%s)", detail)
		}
		return fmt.Errorf("Gemini CLI rejected the consumer Google sign-in: Google no longer supports it for Gemini CLI. This is not a Commandem or CLI-version problem; set GEMINI_API_KEY (Commandem then selects the key route), or use Antigravity for consumer access (%s)", detail)
	case strings.Contains(lower, "unsupported_client") || strings.Contains(lower, "unsupported client"):
		return fmt.Errorf("Gemini CLI authentication failed: Google rejected the consumer OAuth client. Use Antigravity for consumer access, or configure GEMINI_API_KEY/Vertex credentials for Gemini CLI (%s)", detail)
	case strings.Contains(lower, "authentication required") || strings.Contains(lower, "api key is missing"):
		return fmt.Errorf("Gemini CLI authentication is required. Configure GEMINI_API_KEY/Vertex credentials, or use Antigravity for consumer access (%s)", detail)
	case strings.Contains(lower, "rate limit") || strings.Contains(lower, "quota"):
		return fmt.Errorf("Gemini CLI quota is unavailable for this turn; retry after the provider limit resets (%s)", detail)
	default:
		return fmt.Errorf("Gemini CLI ACP %s: %s", method, detail)
	}
}

// runGeminiApprovalTurn binds the generic ACP engine (acpengine.go) to the
// gemini binary. Behavior is unchanged from before the Mission 806 refactor:
// same launch, same error vocabulary, same "gemini" grant/evidence provider
// string -- only the session/permission engine itself is now shared code.
func runGeminiApprovalTurn(ctx context.Context, opts ChatOpts, resume, prompt string, emit func(ChatEvent)) (string, error) {
	sid, err := runACPApprovalTurn(ctx, acpConfig{
		provider:             "gemini",
		display:              "Gemini CLI",
		buildCommand:         geminiACPCommand,
		mapRequestError:      geminiACPRequestError,
		firstResponseTimeout: geminiFirstResponseTimeout,
		noResponse:           geminiNoResponseError,
		cleanStderr:          geminiCleanStderr,
		stderrFailing:        geminiStderrFailing,
		promptError:          func(m string) error { return geminiRetiredModelError(m) },
	}, opts, resume, prompt, emit)
	if errors.Is(err, errACPImagePromptUnsupported) {
		return sid, errACPImagePromptUnsupported
	}
	if err == nil {
		ClearGeminiIneligibleObservation()
	}
	return sid, finishGeminiQuotaTurn(opts.Account, err)
}
