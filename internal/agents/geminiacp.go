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
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/egressproxy"
	"github.com/CommandemAI/commandem/internal/geminibin"
	"github.com/CommandemAI/commandem/internal/sandbox"
)

// GeminiApprovalEnabled requires a watching client. Plan and explicit full
// auto retain their native noninteractive semantics, and an unattended run
// can never acquire a human approval channel.
func GeminiApprovalEnabled(opts ChatOpts) bool {
	return opts.InteractiveApproval && os.Getenv("COMMANDEM_AGENT_RUN") != "1" && opts.Mode != "plan" &&
		(opts.Mode != "bypassPermissions" || opts.Autonomy.isBypassTier())
}

func geminiACPArgs(opts ChatOpts) []string {
	args := []string{"--acp", "--skip-trust"}
	switch opts.Mode {
	case "plan":
		args = append(args, "--approval-mode", "plan")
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
	bin := geminibin.Path()
	if bin == "" {
		return nil, func() {}, fmt.Errorf("%s", geminibin.NotFoundMsg)
	}
	if !sandbox.Available() {
		return nil, func() {}, fmt.Errorf("Gemini ACP approvals require the macOS sandbox; refusing to run the bidirectional process unconfined")
	}
	home := opts.AgentHome
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return nil, func() {}, fmt.Errorf("Gemini ACP home: %w", err)
		}
	}
	geminiDir := filepath.Join(home, ".gemini")
	if err := os.MkdirAll(geminiDir, 0700); err != nil {
		return nil, func() {}, fmt.Errorf("Gemini ACP state directory: %w", err)
	}
	proxy, err := egressproxy.New([]string{".googleapis.com"})
	if err != nil {
		return nil, func() {}, fmt.Errorf("Gemini ACP egress proxy: %w", err)
	}
	var authOverrideDir string
	env := geminiEnvAt(opts.AgentHome)
	if GeminiKeyReady() {
		// System settings have documented highest precedence in Gemini CLI.
		// Point this process at a private, key-free override so an explicitly
		// configured API key works even when the user's interactive CLI remains
		// set to the now-unsupported oauth-personal method. HOME and the real
		// transcript archive stay unchanged, and the user settings file is never
		// rewritten or raced.
		authOverrideDir, err = os.MkdirTemp("", "commandem-gemini-settings")
		if err != nil {
			_ = proxy.Close()
			return nil, func() {}, fmt.Errorf("Gemini ACP auth override: %w", err)
		}
		authSettings := filepath.Join(authOverrideDir, "settings.json")
		if err = os.WriteFile(authSettings, []byte(`{"security":{"auth":{"selectedType":"gemini-api-key"}}}`), 0600); err != nil {
			_ = proxy.Close()
			_ = os.RemoveAll(authOverrideDir)
			return nil, func() {}, fmt.Errorf("Gemini ACP auth override: %w", err)
		}
		env = append(env, "GEMINI_CLI_SYSTEM_SETTINGS_PATH="+authSettings)
	}
	name, args, ok := sandbox.WrapConfined(bin, geminiACPArgs(opts), []string{opts.WorkingDir, geminiDir})
	if !ok {
		_ = proxy.Close()
		_ = os.RemoveAll(authOverrideDir)
		return nil, func() {}, fmt.Errorf("Gemini ACP sandbox could not be applied")
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = opts.WorkingDir
	px := "http://" + proxy.Addr()
	cmd.Env = append(env,
		"COMMANDEM_GEMINI_ACP_SANDBOX=confined",
		"HTTPS_PROXY="+px, "HTTP_PROXY="+px, "ALL_PROXY="+px,
		"https_proxy="+px, "http_proxy="+px, "all_proxy="+px,
		"NO_PROXY=", "no_proxy=")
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
	switch {
	case strings.Contains(lower, "unsupported_client") || strings.Contains(lower, "unsupported client"):
		return fmt.Errorf("Gemini authentication failed: Google rejected the consumer OAuth client. Use Antigravity for consumer access, or configure GEMINI_API_KEY/Vertex credentials for Gemini CLI (%s)", detail)
	case strings.Contains(lower, "authentication required") || strings.Contains(lower, "api key is missing"):
		return fmt.Errorf("Gemini authentication is required. Configure GEMINI_API_KEY/Vertex credentials, or use Antigravity for consumer access (%s)", detail)
	case strings.Contains(lower, "rate limit") || strings.Contains(lower, "quota"):
		return fmt.Errorf("Gemini quota is unavailable for this turn; retry after the provider limit resets (%s)", detail)
	default:
		return fmt.Errorf("Gemini ACP %s: %s", method, detail)
	}
}

// runGeminiApprovalTurn binds the generic ACP engine (acpengine.go) to the
// gemini binary. Behavior is unchanged from before the Mission 806 refactor:
// same launch, same error vocabulary, same "gemini" grant/evidence provider
// string -- only the session/permission engine itself is now shared code.
func runGeminiApprovalTurn(ctx context.Context, opts ChatOpts, resume, prompt string, emit func(ChatEvent)) (string, error) {
	return runACPApprovalTurn(ctx, acpConfig{
		provider:        "gemini",
		display:         "Gemini",
		buildCommand:    geminiACPCommand,
		mapRequestError: geminiACPRequestError,
	}, opts, resume, prompt, emit)
}
