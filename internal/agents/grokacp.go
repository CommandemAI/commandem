package agents

// EXPERIMENTAL Grok Build (xAI) binding, Mission m-0dbd288f /
// the agent portability design note (internal). This file wires the offline-qualified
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
// budgeted live canary (the agent portability design note (internal) Mission 756) runs.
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

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/grokbin"
	"github.com/CommandemAI/commandem/internal/squadron"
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
	if opts.AllowElevated || opts.AllowOverride {
		return fmt.Errorf("Grok Build permission overrides are not qualified")
	}
	if grokWatchedMode(opts) == "" {
		return fmt.Errorf("Grok Build supports Ask and watched Custom auto; native modes that can bypass the ACP approval gate are unavailable")
	}
	if opts.Effort != "" {
		return fmt.Errorf("Grok Build explicit effort is unavailable until this ACP route verifies the provider setting; use default effort")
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

// Grok's native automatic modes may resolve tools before requesting ACP
// permission. Keep the native mode unchanged and select only dispositions
// enforced by Commandem's watched gate.
func grokWatchedMode(opts ChatOpts) string {
	switch {
	case (opts.Mode == "" || opts.Mode == "default") && opts.Autonomy == AutonomyStandard:
		return "Ask"
	case codexFullAuto(opts):
		return "Custom auto"
	default:
		return ""
	}
}

func grokACPCommand(ctx context.Context, opts ChatOpts) (*exec.Cmd, func(), error) {
	// Live lanes select the named coordination profile: write access to the
	// eight coordination stores only (announce, acks, named notes, squadrons,
	// slots, workbench reservations, slot leases, roadmap locks), never posture or the rest of the support directory. Proven on
	// the real grok binary with an offline fake API (2026-12-06): under
	// "workspace" both an ack write and a posture write fail; under the named
	// profile the ack write succeeds and the posture write still fails. With
	// no coordination store present, fall back to the workspace profile.
	//
	// A lane in a linked worktree (a workbench) also gets its own git
	// metadata directory and the minimum shared git paths so it can commit
	// (see linkedWorktreeGitRoots), under a per-bench profile name.
	roots := grokCoordinationRoots()
	if len(roots) > 0 {
		// The workbench pool root (~/Code/worktrees), where `workbench take`
		// creates checkouts. The profile replaces the plain workspace roots,
		// so name it here. A workbench's .git is a file there; the shared git
		// hooks and config live in the common git dir, which stays ungranted
		// (see linkedWorktreeGitRoots: only objects and the lane's own refs).
		if pool := grokWorktreePoolRoot(); pool != "" {
			roots = append(roots, pool)
		}
		git := linkedWorktreeGitRoots(opts.WorkingDir)
		if len(git) > 0 {
			roots = append(roots, git...)
			return grokACPCommandNamed(ctx, opts, roots, grokBenchProfile(git))
		}
		return grokACPCommandWithProfile(ctx, opts, roots)
	}
	return grokACPCommandWithProfile(ctx, opts, nil)
}

// grokCoordinationStores names the eight support subdirectories a Grok lane may
// write. Five are the mailbox, squadron and build-slot stores. The last two let
// the lane run `workbench take` and `workbench land` itself (roadmap_locks is
// the eighth, for the roadmap writer's lock): take writes the
// per-project reservation file and its .lck lock under workbench-reservations,
// and take, land and release write slot leases under workbenches (wblease).
// Not granted: projects (the registry, written only when a workbench is
// created or removed), workbench-env.json (a file in the support root, used
// only when a project has a [workbench] section), policy and the root itself.
func grokCoordinationStores() []string {
	return []string{
		announce.Dir(), announce.AckDir(), announce.NamedDir(), squadron.DefaultDir(), buildslot.Dir(),
		support.Path("workbench-reservations"), support.Path("workbenches"),
		// The roadmap writer's per-manifest lock files (Grok trial check 6:
		// `workbench take` also writes the roadmap). Only this directory, not
		// the registry or the support root.
		support.Path("roadmap_locks"),
	}
}

// grokCoordinationRoots lists the existing, canonical coordination stores.
func grokCoordinationRoots() []string {
	var out []string
	for _, root := range grokCoordinationStores() {
		// Create the store first so the set is always all seven: a store made
		// after the first spawn would change the profile, and prepareGrokSandbox
		// refuses a conflicting profile, which would block every later start.
		if root != "" {
			_ = os.MkdirAll(root, 0o700)
		}
		if dir := grokWorkspaceDirectory(root); dir != "" && grokCoordinationRoot(dir) {
			out = append(out, dir)
		}
	}
	return out
}

func grokACPCommandWithProfile(ctx context.Context, opts ChatOpts, approvedWriteRoots []string) (*exec.Cmd, func(), error) {
	return grokACPCommandNamed(ctx, opts, approvedWriteRoots, grokSandboxProfile)
}

func grokACPCommandNamed(ctx context.Context, opts ChatOpts, approvedWriteRoots []string, namedProfile string) (*exec.Cmd, func(), error) {
	bin := grokbin.Path()
	if bin == "" {
		return nil, func() {}, fmt.Errorf("%s", grokbin.NotFoundMsg)
	}
	env, err := grokbin.EnvAt(bin, opts.AgentHome)
	if err != nil {
		return nil, func() {}, err
	}
	dirs := grokWorkspaceDirectories()
	profile := "workspace"
	if approvedWriteRoots != nil {
		state := grokWorkspaceDirectory(support.Dir())
		for _, dir := range approvedWriteRoots {
			if dir == "" || grokWorkspaceDirectory(dir) != dir || (state != "" && (dir == state || strings.HasPrefix(state, dir+string(filepath.Separator)))) {
				return nil, func() {}, fmt.Errorf("Grok Build sandbox roots must be canonical directories and exclude the support directory and its parents")
			}
		}
		for _, dir := range approvedWriteRoots {
			if state != "" && strings.HasPrefix(dir, state+string(filepath.Separator)) && !grokCoordinationRoot(dir) {
				return nil, func() {}, fmt.Errorf("Grok Build sandbox root is not an approved coordination directory")
			}
		}
		dirs = approvedWriteRoots
		if err := prepareGrokSandboxProfile(opts.AgentHome, namedProfile, dirs); err != nil {
			return nil, func() {}, err
		}
		profile = namedProfile
	}
	args := []string{"--sandbox", profile}
	for _, dir := range dirs {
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

// grokCoordinationRoot limits grants under application support to the exact
// directories the coordination verbs use. Resolve the parent independently so
// a symlink in the support root does not turn an unrelated path into a grant.
func grokCoordinationRoot(path string) bool {
	for _, root := range grokCoordinationStores() {
		parent := grokWorkspaceDirectory(filepath.Dir(root))
		if parent != "" && path == filepath.Join(parent, filepath.Base(root)) {
			return true
		}
	}
	return false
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
	if pool := grokWorktreePoolRoot(); pool != "" && pool != stateDir {
		dirs = append(dirs, pool)
	}
	return dirs
}

// grokWorktreePoolRoot is the canonical ~/Code/worktrees directory, created
// first so the profile is the same on every spawn (a root added after the
// first start would change the profile). A redirected (symlinked) directory
// yields "" so the target is never granted.
func grokWorktreePoolRoot() string {
	home, _ := os.UserHomeDir()
	resolvedHome := grokWorkspaceDirectory(home)
	if resolvedHome == "" {
		return ""
	}
	worktrees := filepath.Join(resolvedHome, "Code", workbenchlane.DirName)
	_ = os.MkdirAll(worktrees, 0o755)
	if grokWorkspaceDirectory(worktrees) == worktrees {
		return worktrees
	}
	return ""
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
	scope := "Additional context directories: "
	if strings.HasPrefix(args[2], grokSandboxProfile) {
		scope = "Additional writable roots: "
	}
	if strings.HasPrefix(args[2], grokSandboxProfile+"-") && !strings.Contains(extras, string(filepath.Separator)+"refs"+string(filepath.Separator)+"heads"+string(filepath.Separator)) {
		extras += ". This worktree's branch has no namespace (or HEAD is detached), so git commits are not allowed; check out a namespaced branch such as agent/<name> and restart"
	}
	return "Grok Build requested the " + args[2] + " sandbox profile. " + scope + extras +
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
		{"Grok Build sandbox", "sandbox_config"},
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

func grokACPConfig(opts ChatOpts, emit func(ChatEvent)) acpConfig {
	return acpConfig{
		provider: "grok", display: "Grok Build", confineWrites: true,
		buildCommand: grokACPCommand, validateInitialize: grokInitializeAdmission, requireLoadCapability: true,
		mapRequestError: grokRequestError,
		onSpawn: func(cmd *exec.Cmd) {
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Mode: " + grokWatchedMode(opts) + ". ACP approval gate enabled. " + grokWorkspaceNotice(cmd.Args)})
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
	sid, err := runACPApprovalTurn(ctx, grokACPConfig(opts, emit), opts, resume, prompt, emit)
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
