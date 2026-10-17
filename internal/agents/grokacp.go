package agents

// This is an inactive, offline-qualified Grok Build binding. It deliberately
// has no TurnAgent registration or CLI/UI activation. Native auth, tool policy,
// containment and live operation remain separate qualification gates.
import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/grokbin"
)

func grokACPAdmission(opts ChatOpts, resume string) error {
	info, dirErr := os.Stat(opts.WorkingDir)
	if !filepath.IsAbs(opts.WorkingDir) || dirErr != nil || !info.IsDir() {
		return fmt.Errorf("Grok Build requires an explicit existing absolute working directory")
	}
	if resume != "" || opts.ResumeID != "" || opts.Fork {
		return fmt.Errorf("Grok Build resume and subsequent turns are not qualified; refusing to replace the requested session with a fresh one")
	}
	if opts.Incognito || (opts.PrivacyMode != "" && opts.PrivacyMode != "standard") {
		return fmt.Errorf("Grok Build private retention is not qualified; this adapter supports standard privacy only")
	}
	if (opts.Mode != "" && opts.Mode != "default") || opts.Autonomy != AutonomyStandard || opts.AllowElevated || opts.AllowOverride {
		return fmt.Errorf("Grok Build permission overrides are not qualified")
	}
	if opts.Model != "" || opts.Effort != "" {
		return fmt.Errorf("Grok Build model and effort selection are not qualified")
	}
	if opts.codexSteers != nil {
		return fmt.Errorf("Grok Build active steering is not qualified")
	}
	if opts.Unattended || os.Getenv("COMMANDEM_AGENT_RUN") == "1" || !opts.InteractiveApproval || opts.approvalDecisions == nil {
		return fmt.Errorf("Grok Build requires a watching approval client; unattended operation is not qualified")
	}
	return nil
}

func grokACPCommand(ctx context.Context, opts ChatOpts) (*exec.Cmd, func(), error) {
	bin := grokbin.Path()
	if bin == "" {
		return nil, func() {}, fmt.Errorf("%s", grokbin.NotFoundMsg)
	}
	env, err := grokbin.EnvAt(bin, opts.AgentHome)
	if err != nil {
		return nil, func() {}, err
	}
	cmd := exec.CommandContext(ctx, bin, "agent", "--no-leader", "stdio")
	cmd.Env = env
	cmd.Dir = opts.WorkingDir
	return cmd, func() {}, nil
}

type grokACPFailure struct{ stage string }

func (e *grokACPFailure) Error() string {
	return "Grok Build ACP " + e.stage + " failed; raw provider diagnostics suppressed"
}

func grokInitializeAdmission(result json.RawMessage) error {
	var initialized struct {
		AuthMethods []struct {
			ID string `json:"id"`
		} `json:"authMethods"`
	}
	if json.Unmarshal(result, &initialized) != nil {
		return &grokACPFailure{stage: "initialize"}
	}
	for _, method := range initialized.AuthMethods {
		if method.ID == "grok.com" {
			return nil
		}
	}
	return &grokACPFailure{stage: "initialize: supported grok.com authentication not advertised"}
}

func runGrokApprovalTurn(ctx context.Context, opts ChatOpts, resume, prompt string, emit func(ChatEvent)) (string, error) {
	if err := grokACPAdmission(opts, resume); err != nil {
		return resume, err
	}
	sid, err := runACPApprovalTurn(ctx, acpConfig{provider: "grok", display: "Grok Build", buildCommand: grokACPCommand, validateInitialize: grokInitializeAdmission, mapRequestError: func(method, message string) error { return &grokACPFailure{stage: method} }}, opts, "", prompt, emit)
	if err == nil {
		return sid, nil
	}
	// The generic engine appends stderr during deferred teardown, so sanitize
	// AFTER it has returned, including prompt and transport errors. Never echo
	// arbitrary child diagnostics or depend on a secret-pattern heuristic.
	if errors.Is(err, context.Canceled) {
		return sid, fmt.Errorf("Grok Build process cancelled; graceful protocol acknowledgement unverified: %w", context.Canceled)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return sid, fmt.Errorf("Grok Build process deadline exceeded; graceful protocol acknowledgement unverified: %w", context.DeadlineExceeded)
	}
	var failure *grokACPFailure
	if errors.As(err, &failure) {
		return sid, &grokACPFailure{stage: failure.stage}
	}
	return sid, &grokACPFailure{stage: "transport or lifecycle"}
}
