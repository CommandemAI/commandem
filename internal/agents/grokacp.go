package agents

// EXPERIMENTAL Grok Build (xAI) binding, Mission m-0dbd288f /
// docs/design-agent-portability.md. This file wires the offline-qualified
// adapter (prior comments on the Mission, plus
// orchestration/evidence/new-agents-grok-meta-20261028/ASSESSMENT.md) into
// LookupTurnAgent so `chat --agent grok --approve` and `open --agent grok`
// can reach it. Default and Full both require a watching client. The latter
// permits classified local commands through the ACP gate. Fork, effort, and
// active steering are refused before a process is spawned. A real native
// live-permission round trip (allow one tool call, deny another, confirm the
// filesystem effect both ways against a signed-in Grok session) has NOT been
// run; every claim here is bounded by the fake-ACP-peer fixture
// (grokacp_test.go) and a credential-free `initialize`-only probe, not a
// live session. Treat "Grok Build" as experimental until that separately
// budgeted live canary (docs/design-agent-portability.md Mission 756) runs.
import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/grokbin"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workbenchlane"
	"github.com/CommandemAI/commandem/internal/worktree"
)

var grokModelID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$`)

func grokACPAdmission(opts ChatOpts) error {
	info, dirErr := os.Stat(opts.WorkingDir)
	if !filepath.IsAbs(opts.WorkingDir) || dirErr != nil || !info.IsDir() {
		return fmt.Errorf("Grok Build requires an explicit existing absolute working directory")
	}
	if opts.Fork || opts.ResumeID == ResumeLatest {
		return fmt.Errorf("Grok Build can resume an explicit saved session, but cannot fork or choose the latest session")
	}
	if opts.Incognito || (opts.PrivacyMode != "" && opts.PrivacyMode != "standard") {
		return fmt.Errorf("Grok Build private retention is not qualified; this adapter supports standard privacy only")
	}
	standard := (opts.Mode == "" || opts.Mode == "default") && opts.Autonomy == AutonomyStandard
	if (!standard && !codexFullAuto(opts)) || opts.AllowElevated || opts.AllowOverride {
		return fmt.Errorf("Grok Build permission overrides are not qualified")
	}
	if opts.Effort != "" {
		return fmt.Errorf("Grok Build effort selection is not qualified")
	}
	if opts.Model != "" && !grokModelID.MatchString(opts.Model) {
		return fmt.Errorf("Grok Build model id has an unsupported shape")
	}
	if opts.codexSteers != nil {
		return fmt.Errorf("Grok Build active steering is not qualified")
	}
	if opts.Unattended || os.Getenv("COMMANDEM_AGENT_RUN") == "1" || !opts.InteractiveApproval {
		return fmt.Errorf("Grok Build requires a watching approval client; unattended operation is not qualified")
	}
	return nil
}

// grokSandboxProfile is Grok's own, OS-kernel-enforced (Landlock/Seatbelt)
// confinement, per the binary's bundled 18-sandbox.md (re-verified against
// the installed 1.0.62 help output 2026-10-29: `--sandbox <PROFILE>` is a
// TOP-LEVEL flag, confirmed to compose with `agent ... stdio`; the agent
// options `--no-leader` are parsed only AFTER `agent`). "workspace" is the
// vendor's own recommended everyday-development profile: read anywhere,
// write confined to the working dir, GROK_HOME, and temp dirs. Grok's
// default with no --sandbox at all is "off" (unrestricted), so passing
// nothing here would be the one thing this adapter must never do: grant
// full filesystem access by default. This is Grok's OWN mechanism (not
// another provider's sandbox/egress proxy imported wholesale, per Mission
// m-0dbd288f task t-e9b9e0a8) layered under the live ACP approval gate,
// which remains the primary guardrail -- per-platform caveat the doc states
// itself: child-process network blocking under this profile is Linux-only
// (seccomp); on macOS it is a no-op, so the approval gate is what actually
// stops a network-capable tool call there. A built-in profile Grok cannot
// apply (unsupported kernel, missing entitlements) WARNS and continues
// unconfined rather than refusing to start -- an honest limit of the
// vendor's own fallback behavior, not something this adapter can detect.
const grokSandboxProfile = "workspace"

func grokACPCommand(ctx context.Context, opts ChatOpts) (*exec.Cmd, func(), error) {
	bin := grokbin.Path()
	if bin == "" {
		return nil, func() {}, fmt.Errorf("%s", grokbin.NotFoundMsg)
	}
	env, err := grokbin.EnvAt(bin, opts.AgentHome)
	if err != nil {
		return nil, func() {}, err
	}
	args := []string{"--sandbox", grokSandboxProfile}
	for _, dir := range grokWorkspaceDirectories() {
		args = append(args, "--add-dir", dir)
	}
	args = append(args, "agent", "--no-leader")
	if opts.Model != "" {
		args = append(args, "--model", opts.Model)
	}
	cmd := exec.CommandContext(ctx, bin, append(args, "stdio")...)
	cmd.Env = env
	cmd.Dir = opts.WorkingDir
	worktree.MarkConfined(opts.WorkingDir)
	applyRunID(cmd, ctx)
	return cmd, func() {}, nil
}

// Additional roots are limited to existing application support and the fixed
// workbench location. Keep the native project's CWD and ACP write gate intact.
func grokWorkspaceDirectories() []string {
	home, _ := os.UserHomeDir()
	resolvedHome := grokWorkspaceDirectory(home)
	stateDir := grokWorkspaceDirectory(support.Dir())
	var dirs []string
	switch stateDir {
	case "", resolvedHome, "/tmp", "/private/tmp", "/var/tmp", "/private/var/tmp":
	default:
		dirs = append(dirs, stateDir)
	}
	if resolvedHome != "" {
		worktrees := filepath.Join(resolvedHome, "Code", workbenchlane.DirName)
		// A redirected workbench directory must not add the target root.
		if worktrees != stateDir && grokWorkspaceDirectory(worktrees) == worktrees {
			dirs = append(dirs, worktrees)
		}
	}
	return dirs
}

func grokWorkspaceDirectory(path string) string {
	if !filepath.IsAbs(path) {
		return ""
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil || filepath.Dir(real) == real {
		return ""
	}
	info, err := os.Stat(real)
	if err != nil || !info.IsDir() {
		return ""
	}
	return real
}

func grokWorkspaceNotice(args []string) string {
	var dirs []string
	for i := 1; i+1 < len(args) && args[i] != "agent"; i += 2 {
		if args[i] == "--add-dir" {
			dirs = append(dirs, fmt.Sprintf("%q", args[i+1]))
		}
	}
	extras := "none"
	if len(dirs) != 0 {
		extras = strings.Join(dirs, ", ")
	}
	return "Grok Build requested the workspace sandbox. Additional directories: " + extras +
		". Commandem tool approvals and project write checks still apply. Native sandbox enforcement is unverified."
}

type grokACPFailure struct{ stage, cause string }

func (e *grokACPFailure) Error() string {
	text := "Grok Build ACP " + e.stage + " failed; raw provider diagnostics suppressed"
	if e.cause != "" {
		text += " (cause: " + e.cause + ")"
	}
	return text
}

// grokFailureFrom wraps an engine error for display without echoing any of
// it. The only thing carried over is a token from a closed set that names
// Commandem's OWN failure category (matched on the engine's fixed phrases),
// so a field report says why the turn ended without exposing provider text.
func grokFailureFrom(err error) *grokACPFailure {
	text := err.Error()
	cause := "unclassified"
	for _, c := range []struct{ phrase, token string }{
		{"event limit exceeded", "event_limit"},
		{"belongs to a different session", "different_session"},
		{"disconnected", "disconnected"},
		{"timed out", "timeout"},
		{"malformed", "malformed_result"},
		{"pending approval limit", "approval_limit"},
		{"shared permissions", "shared_permissions"},
		{"offered no supported allow option", "no_allow_option"},
		{"refusing to start a turn", "unsafe_directory"},
	} {
		if strings.Contains(text, c.phrase) {
			cause = c.token
			break
		}
	}
	return &grokACPFailure{stage: "transport or lifecycle", cause: cause}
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

const grokSignInRequired = "Grok Build is not logged in"

func grokRequestError(method, message string) error {
	failure := &grokACPFailure{stage: method}
	if IsAuthFailure(message) || chatUnauthorized.MatchString(strings.TrimSpace(message)) {
		failure.cause = "not logged in"
		return nativeProviderFailure(failure, grokSignInRequired)
	}
	var quota *QuotaExhaustedError
	if errors.As(ClassifyQuotaError("grok", "", errors.New(message)), &quota) {
		// Preserve the typed window/reset, never the provider's text. This
		// adapter keeps display diagnostics content-free.
		quota.Detail = "Grok Build usage limit reached; raw provider diagnostics suppressed"
		return quota
	}
	return failure
}

func grokACPConfig(emit func(ChatEvent)) acpConfig {
	return acpConfig{
		provider: "grok", display: "Grok Build", confineWrites: true,
		buildCommand: grokACPCommand, validateInitialize: grokInitializeAdmission, requireLoadCapability: true,
		mapRequestError: grokRequestError,
		onSpawn: func(cmd *exec.Cmd) {
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: grokWorkspaceNotice(cmd.Args)})
		},
		promptError: func(message string) error { return grokRequestError("session/prompt", message) },
	}
}

func runGrokApprovalTurn(ctx context.Context, opts ChatOpts, resume, prompt string, emit func(ChatEvent)) (string, error) {
	if err := grokACPAdmission(opts); err != nil {
		return resume, err
	}
	if opts.approvalDecisions == nil {
		return resume, fmt.Errorf("Grok Build requires a watching approval client")
	}
	if resume == "" {
		resume = opts.ResumeID
	}
	sid, err := runACPApprovalTurn(ctx, grokACPConfig(emit), opts, resume, prompt, emit)
	if err == nil {
		return sid, nil
	}
	if errors.Is(err, errACPImagePromptUnsupported) {
		// Only return Commandem's fixed refusal. The proxy needs its
		// identity to restore the unsent seed and report blocked_send.
		return sid, errACPImagePromptUnsupported
	}
	// A missing binary never spawns a process at all -- buildCommand returns
	// before there is any child to produce a diagnostic, so this is the
	// static, secret-free grokbin.NotFoundMsg string, not provider output.
	// Pass it through verbatim: the generic sanitization below exists for
	// diagnostics a live/spawned child could have tainted, which this is
	// not, and the earlier blanket "transport or lifecycle" wrap made the
	// single most common failure (grok not installed) indistinguishable
	// from an actual live ACP protocol error.
	if err.Error() == grokbin.NotFoundMsg {
		return sid, err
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
	var quota *QuotaExhaustedError
	if errors.As(err, &quota) {
		safe := *quota
		safe.Account = opts.Account
		return sid, &safe
	}
	var failure *grokACPFailure
	if errors.As(err, &failure) {
		if failure.cause == "not logged in" {
			return sid, nativeProviderFailure(failure, grokSignInRequired)
		}
		return sid, failure
	}
	return sid, grokFailureFrom(err)
}

// grokTurnAgent is the TurnAgent binding LookupTurnAgent returns for
// "grok". Like acpCustomAgent (acpcustom.go), Grok has no separate plain
// resume-per-turn transport: it always speaks ACP, so
// runAgentTurnPreflighted intercepts it unconditionally before Command would
// ever run (grokACPAdmission decides admissibility, not this type). Command
// and MapEvent exist only to satisfy the TurnAgent interface; reaching them
// is an internal wiring bug, not a user error, so they fail loudly.
type grokTurnAgent struct{}

func (grokTurnAgent) Name() string { return "grok" }

func (grokTurnAgent) Command(ctx context.Context, workingDir, _, _, _, _, _ string) *exec.Cmd {
	msg := "grok: internal error -- Grok Build has no plain transport and runAgentTurnPreflighted should have intercepted this turn before Command was called; please report this"
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", "echo "+shellQuote(msg)+" >&2; exit 1")
	cmd.Dir = workingDir
	return cmd
}

func (grokTurnAgent) MapEvent([]byte, time.Time) ([]ChatEvent, string) { return nil, "" }

// GrokApprovalEnabled predicts, before any turn is attempted, whether a Grok
// turn would reach the live ACP approval channel -- used only to decide the
// chat hello event's advertised "approvals" capability. It mirrors
// GeminiApprovalEnabled's shape deliberately: this runs at hello time,
// BEFORE the per-turn loop decides whether to allocate a decisions channel
// at all (ChatViaAgent's "if interactive { decisions = make(...);
// turnOpts.approvalDecisions = decisions }"), so checking
// opts.approvalDecisions here would read the always-nil top-level value and
// never predict anything (that field is turn-scoped, set only after this
// predicate already said yes). It deliberately does not re-check
// resume/model/effort/steering, which are per-turn and fail that turn
// outright via grokACPAdmission rather than silently running without
// approvals.
func GrokApprovalEnabled(opts ChatOpts) bool {
	return opts.InteractiveApproval && !opts.Unattended && os.Getenv("COMMANDEM_AGENT_RUN") != "1"
}
