// Package operationintegrate mechanizes the stacked-batch integration
// process from the operation runner design note (internal) section 7, scoped to ONE
// project's slice of ONE operation stage (a stage can span several
// projects; merging several projects' results into one Stage.Integration
// record is cmd/commandem/op_integrate.go's job, the package's only real
// caller). This is the "integrator" of Mission 850 task t-b7732e5f.
//
// The owner's gate-honesty safety condition (the operation runner design note (internal),
// (owner request) item 2) runs FIRST, per lane, before anything
// is stacked: the lane's own verify command must FAIL against the project's
// current, UNMODIFIED trunk (non-vacuous -- the project's own fan-out
// operating policy already names the failure mode this closes: "`go build &&
// go test` passes on the UNCHANGED repo") and PASS against the lane's own
// branch (honest -- the lane's "I'm done" claim is backed by its own gate).
// Evidence is recorded for EVERY candidate regardless of outcome
// (operation.LaneVerdict), because `op status`/`op report` must be able to
// show per-lane gate verdicts even when the batch as a whole does not land.
//
// Honest simplifications versus the full design, recorded rather than
// silently dropped: no single-rerun-of-a-flaky-leaf handling (section 7.2
// step 5) -- a failing stack suite blocks the whole batch outright; and
// stacking uses a sequential `git merge --no-ff` rather than literal
// cherry-pick/rebase, which gets the same "one full-suite run over the
// stack, a conflict stops stacking, everything before it still lands"
// behavior with simpler, more robust conflict handling (a multi-commit lane
// branch merges cleanly; a rebase would need per-commit conflict recovery
// this package does not attempt). Both are named in the design doc's P3
// task record as deferred nice-to-haves, not forgotten.
package operationintegrate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/CommandemAI/commandem/internal/safegit"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/verifier"
	"github.com/CommandemAI/commandem/internal/worktree"
)

// MaxGateOutputBytes bounds a captured gate/suite command's output in
// evidence; operation.Bound truncates further to the record's own cap.
// The shell runner buffers before truncation; this is not an execution memory cap.
const MaxGateOutputBytes = 64 << 10

// GateRun is one invocation of a verify or suite command.
type GateRun struct {
	Command   string
	Passed    bool
	Output    string
	DurationS int
	Err       string // set when the command itself could not be started
}

// RunGateFunc executes command in dir and reports the outcome. Config.RunGate
// defaults to DefaultRunGate (a real `sh -c command`); this package's own
// tests mostly use real, cheap shell commands against real temp git repos
// (the project's "temp git repos for the integrator" testing convention)
// rather than injecting a fake, but the seam exists for a caller that wants
// determinism without a shell.
type RunGateFunc func(ctx context.Context, dir, command string) GateRun

// DefaultRunGate shells `sh -c command` in dir.
func DefaultRunGate(ctx context.Context, dir, command string) GateRun {
	start := time.Now()
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Dir = dir
	cmd.Env = cleanGitEnv()
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	g := GateRun{Command: command, Passed: err == nil, DurationS: int(time.Since(start).Seconds()), Output: boundOutput(out.String())}
	if ctx.Err() != nil {
		g.Err = ctx.Err().Error()
	} else if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			g.Err = err.Error()
		}
	}
	return g
}

func boundOutput(s string) string {
	if len(s) <= MaxGateOutputBytes {
		return s
	}
	return s[:MaxGateOutputBytes] + " [truncated]"
}

// Candidate is one finished lane ready for this project's integration pass:
// Branch is the branch the dispatch step left in repoDir, or empty for a
// clean no-change completion that still needs a gate verdict. GateContract
// carries a frozen Mission definition. Verify retains the reviewed legacy
// command contract; absent both, the lane is vacuously ineligible. Source
// resolution, readiness and operation-schema admission belong to the caller;
// this package performs no registry or live-contract lookup.
type Candidate struct {
	LaneID string
	Branch string
	// Tip is the commit recorded when the lane's run returned. When set, the
	// integrator uses it and refuses a lane whose branch ref has since moved
	// (a run, or anything else, repointing it). Empty = legacy, read the ref.
	Tip    string
	Verify string
	// GateContract is the frozen Mission definition; it takes precedence over
	// Verify without flattening authored checks into a shell command.
	GateContract *gatecontract.GateContract `json:"gate_contract,omitempty"`
	// ReviewOnly marks a repo-health fallback. Its evidence is retained but
	// it can never substitute for a Mission-specific gate.
	ReviewOnly bool `json:"review_only,omitempty"`
}

// Config bounds one IntegrateProject call.
type Config struct {
	AutoIntegrate bool
	// SuiteCommand is the project's full-suite command (its check_command).
	// Empty is not execution evidence and therefore cannot pass the suite.
	SuiteCommand string
	RunGate      RunGateFunc                // nil = DefaultRunGate
	GateRunner   gatecontract.CommandRunner // nil = gatecontract.RunControl
	Now          func() time.Time
}

func (c Config) runGate() RunGateFunc {
	if c.RunGate != nil {
		return c.RunGate
	}
	return DefaultRunGate
}

// verifierShell adapts an injected RunGate to the verifier's shell seam. nil
// means the verifier's own shell, which (unlike GateRun) preserves the exit
// code, so exit 126/127 can be told apart from a behavioural failure.
func (c Config) verifierShell() verifier.ShellRun {
	if c.RunGate == nil {
		return nil
	}
	return func(ctx context.Context, dir, command string) verifier.ShellResult {
		g := c.RunGate(ctx, dir, command)
		r := verifier.ShellResult{Output: []byte(g.Output)}
		switch {
		case g.Err != "":
			r.ExitCode = -1
			if ctx.Err() == context.DeadlineExceeded {
				r.TimedOut = true
			} else {
				r.StartErr = errors.New(g.Err)
			}
		case !g.Passed:
			r.ExitCode = 1
		}
		return r
	}
}

func (c Config) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Result is the stacked-batch integration outcome for one project's slice of
// one stage. Integration is ready to assign directly onto operation.Stage
// (or merge with another project's Result -- the caller's job).
type Result struct {
	Integration *operation.Integration
	// Landed/Skipped/Conflicted name lane ids this project's pass decided on,
	// so the caller can update each Lane.State without re-deriving it from
	// Integration's string fields.
	Landed     []string
	Conflicted []string
	Merged     bool
}

// IntegrateProject runs the full per-project pass over candidates in
// repoDir (the project's PRIMARY checkout -- never a worktree): per-lane
// gate verdicts, a stacked-batch full-suite run in a throwaway scratch
// worktree, and -- only when every gate was honest, the stack conflict-free,
// the suite passed, AND cfg.AutoIntegrate is true -- a fast-forward merge of
// the primary checkout's trunk onto the stack. It NEVER pushes and never
// forces anything; a refusal always falls back to Integration.Status
// "awaiting_review" with the evidence attached, never a silent merge.
func IntegrateProject(ctx context.Context, cfg Config, repoDir string, candidates []Candidate) (*Result, error) {
	integ := &operation.Integration{Status: "pending"}
	now := cfg.now()
	integ.StackedAt = &now

	if len(candidates) == 0 {
		integ.Status = "passed"
		integ.Notes = []string{"nothing to integrate"}
		return &Result{Integration: integ}, nil
	}

	clean, err := isClean(repoDir)
	if err != nil {
		return nil, fmt.Errorf("operationintegrate: check %s is clean: %w", repoDir, err)
	}
	if !clean {
		integ.Status = "awaiting_review"
		integ.Notes = append(integ.Notes, fmt.Sprintf("primary checkout %s has uncommitted changes; refusing to touch it (land never stashes your work)", repoDir))
		return &Result{Integration: integ}, nil
	}
	trunk, err := currentBranch(repoDir)
	if err != nil {
		return nil, fmt.Errorf("operationintegrate: resolve trunk branch in %s: %w", repoDir, err)
	}
	trunkHead, err := runGit(repoDir, "rev-parse", "HEAD")
	if err != nil {
		return nil, fmt.Errorf("operationintegrate: resolve trunk HEAD in %s: %w", repoDir, err)
	}
	trunkHead = strings.TrimSpace(trunkHead)

	ordered := orderCandidates(repoDir, trunkHead, candidates)
	for _, c := range ordered {
		integ.Order = append(integ.Order, c.LaneID)
	}

	gate := cfg.runGate()
	allEligible := true
	// Pin every lane to the commit actually evaluated. A branch ref moving
	// during a check must not cause unevaluated code to enter the stack.
	branchHeads := make([]string, len(ordered))
	for i, c := range ordered {
		if refuseTrunkDrift(integ, repoDir, trunk, trunkHead) {
			return &Result{Integration: integ}, nil
		}
		v, head := laneVerdict(ctx, cfg, repoDir, trunk, trunkHead, c)
		branchHeads[i] = head
		integ.LaneVerdicts = append(integ.LaneVerdicts, v)
		if !v.Eligible {
			allEligible = false
		}
		if refuseTrunkDrift(integ, repoDir, trunk, trunkHead) {
			return &Result{Integration: integ}, nil
		}
	}

	// Stack every candidate (honest or not -- the full-suite run is evidence
	// in its own right, never short-circuited by a bad per-lane gate) onto
	// one throwaway scratch worktree branched from trunk.
	scratch, err := worktree.Create(repoDir, "op-integrate", strconv.FormatInt(now.UnixNano(), 36))
	if scratch != nil {
		scratch.ToolOwned()
	}
	if err != nil {
		return nil, fmt.Errorf("operationintegrate: create scratch worktree: %w", err)
	}
	defer func() { _ = scratch.Discard() }()
	if err := verifyScratchBase(scratch, trunkHead); err != nil {
		integ.Status = "awaiting_review"
		integ.Notes = append(integ.Notes, err.Error())
		return &Result{Integration: integ}, nil
	}
	if refuseTrunkDrift(integ, repoDir, trunk, trunkHead) {
		return &Result{Integration: integ}, nil
	}

	var landed, conflicted []string
	stackedAny := false
	for i, c := range ordered {
		// A clean no-branch completion is still evaluated above at the pinned
		// trunk twice, but contributes no code to the stack and cannot land.
		if strings.TrimSpace(c.Branch) == "" {
			continue
		}
		head := branchHeads[i]
		if head == "" {
			integ.Notes = append(integ.Notes, fmt.Sprintf("lane %s has no pinned branch commit; stacking stopped", c.LaneID))
			for _, rest := range ordered[i:] {
				conflicted = append(conflicted, rest.LaneID)
			}
			break
		}
		if _, err := runGit(scratch.Dir, "merge-base", "--is-ancestor", head, "HEAD"); err == nil {
			integ.Notes = append(integ.Notes, fmt.Sprintf("lane %s contributes no new commits to the stack; not counted as landed", c.LaneID))
			continue
		}
		if _, err := runGit(scratch.Dir, "merge", "--no-ff", "--no-edit", head); err != nil {
			_, _ = runGit(scratch.Dir, "merge", "--abort")
			integ.Notes = append(integ.Notes, fmt.Sprintf("lane %s could not be stacked (merge conflict against %s); it and everything after it in stacking order are unlanded", c.LaneID, trunk))
			for _, rest := range ordered[i:] {
				conflicted = append(conflicted, rest.LaneID)
			}
			break
		}
		stackedAny = true
		landed = append(landed, c.LaneID)
	}

	var suiteRun *GateRun
	stackGatesPassed := true
	var stackHead string
	if stackedAny {
		// The suite must test the exact stack we assembled. A successful
		// command must not add a different commit or rebind its checkout and
		// then have that unreviewed code land under the earlier gate verdicts.
		out, err := runGit(scratch.Dir, "rev-parse", "HEAD")
		if err != nil {
			return nil, fmt.Errorf("operationintegrate: pin stack HEAD before suite: %w", err)
		}
		stackHead = strings.TrimSpace(out)
		if refuseStackDrift(integ, scratch, stackHead) {
			return &Result{Integration: integ, Conflicted: conflicted}, nil
		}
		// Independent branches can invalidate each other's Mission guarantees.
		// Re-run every frozen lane definition on the exact pinned merged stack.
		for i, candidate := range ordered {
			if !integ.LaneVerdicts[i].Eligible {
				continue
			} // already refused; no merge can use this lane
			outcome := stackLaneGate(ctx, cfg, scratch.Dir, candidate)
			passed := outcome.Passed && outcome.Err == ""
			if !passed {
				stackGatesPassed = false
			}
			integ.Notes = append(integ.Notes, fmt.Sprintf("merged stack lane %s gate passed=%t: %s %s", candidate.LaneID, passed, outcome.Output, outcome.Err))
			if refuseStackDrift(integ, scratch, stackHead) {
				return &Result{Integration: integ, Conflicted: conflicted}, nil
			}
		}
		var sr GateRun
		if strings.TrimSpace(cfg.SuiteCommand) == "" {
			// Audit finding #5 (2026-10-15): `sh -c ""` exits 0 trivially, so
			// an unconfigured/empty suite command used to make the stack
			// "pass" vacuously -- auto-merge must never happen without a REAL
			// check actually running. An empty command is therefore scored as
			// NOT passed, same as any other failing gate; it just never
			// spawns a shell at all.
			sr = GateRun{Command: cfg.SuiteCommand, Passed: false, Output: "no suite command configured; refusing to treat an empty check as a pass"}
		} else {
			sr = gate(ctx, scratch.Dir, cfg.SuiteCommand)
		}
		suiteRun = &sr
		integ.SuiteRuns = append(integ.SuiteRuns, operation.SuiteRun{
			Scope: "full", Command: cfg.SuiteCommand, Passed: sr.Passed && sr.Err == "",
			DurationS: sr.DurationS, Output: sr.Output, At: now,
		})
	}

	if stackedAny && refuseStackDrift(integ, scratch, stackHead) {
		return &Result{Integration: integ, Conflicted: conflicted}, nil
	}
	if refuseTrunkDrift(integ, repoDir, trunk, trunkHead) {
		return &Result{Integration: integ, Conflicted: conflicted}, nil
	}
	suitePassed := stackedAny && suiteRun != nil && suiteRun.Passed && suiteRun.Err == ""
	if suitePassed {
		// Preserve the observed shell pass. The canonical source guard is
		// separate evidence and can refuse merge without falsifying that exit.
		evidence, blocked := inspectStackVerifier(ctx, repoDir, trunkHead, stackHead)
		integ.SuiteRuns[len(integ.SuiteRuns)-1].VerifyGuard = evidence
		if blocked {
			integ.Status = "awaiting_review"
			integ.Notes = append(integ.Notes, stackVerifierRefusal(evidence))
			return &Result{Integration: integ, Conflicted: conflicted}, nil
		}
	}
	eligibleToMerge := allEligible && stackGatesPassed && len(conflicted) == 0 && suitePassed

	switch {
	case !stackedAny:
		integ.Status = "awaiting_review"
		if len(integ.Notes) == 0 {
			integ.Notes = append(integ.Notes, "nothing stacked cleanly; nothing landed")
		}
		return &Result{Integration: integ, Conflicted: conflicted}, nil
	case !suitePassed:
		integ.Status = "failed"
		integ.Notes = append(integ.Notes, fmt.Sprintf("the stacked full-suite run failed (%s); nothing landed", cfg.SuiteCommand))
		return &Result{Integration: integ, Conflicted: conflicted}, nil
	case !stackGatesPassed:
		integ.Status = "failed"
		integ.Notes = append(integ.Notes, "a frozen lane gate failed on the merged stack; nothing landed")
		return &Result{Integration: integ, Conflicted: conflicted}, nil
	case !allEligible:
		integ.Status = "awaiting_review"
		integ.Notes = append(integ.Notes, "the stacked suite passed, but at least one lane's own gate was vacuous or dishonest; refusing to auto-merge (owner review needed)")
		return &Result{Integration: integ, Conflicted: conflicted}, nil
	case !cfg.AutoIntegrate:
		integ.Status = "awaiting_review"
		integ.Notes = append(integ.Notes, "every gate was honest and the stacked suite passed, but AutoIntegrate is off; run `commandem op integrate` --execute to land")
		return &Result{Integration: integ, Conflicted: conflicted}, nil
	}

	if !eligibleToMerge {
		// Unreachable given the switch above; kept as a defensive floor so a
		// future edit to the conditions can never fall through to a merge.
		integ.Status = "awaiting_review"
		return &Result{Integration: integ, Conflicted: conflicted}, nil
	}

	if refuseTrunkDrift(integ, repoDir, trunk, trunkHead) {
		return &Result{Integration: integ, Conflicted: conflicted}, nil
	}
	if refuseStackDrift(integ, scratch, stackHead) {
		return &Result{Integration: integ, Conflicted: conflicted}, nil
	}
	// Use the validated object ID, never a branch ref the suite or another
	// actor could move between the final check and git merge.
	mergeOut, err := mergeFFRelay(repoDir, stackHead)
	if mergeOut != "" {
		integ.Notes = append(integ.Notes, fmt.Sprintf("merge output: %s", boundOutput(mergeOut)))
	}
	if err != nil {
		integ.Status = "awaiting_review"
		integ.Notes = append(integ.Notes, fmt.Sprintf("fast-forward merge of %s refused: %v", trunk, err))
		return &Result{Integration: integ, Conflicted: conflicted}, nil
	}

	integ.Status = "passed"
	integ.Landed = landed
	integ.Conflicted = conflicted
	integ.Notes = append(integ.Notes, fmt.Sprintf("auto-merged %d lane(s) onto %s", len(landed), trunk))
	return &Result{Integration: integ, Landed: landed, Conflicted: conflicted, Merged: true}, nil
}

// orderCandidates sorts smallest-diffstat-first (the design's conflict-
// avoidance heuristic), stable by LaneID so ordering is deterministic.
func orderCandidates(repoDir, trunk string, candidates []Candidate) []Candidate {
	out := append([]Candidate(nil), candidates...)
	size := make(map[string]int, len(out))
	for _, c := range out {
		size[c.LaneID] = diffLines(repoDir, trunk, c.Branch)
	}
	sort.SliceStable(out, func(i, j int) bool {
		si, sj := size[out[i].LaneID], size[out[j].LaneID]
		if si != sj {
			return si < sj
		}
		return out[i].LaneID < out[j].LaneID
	})
	return out
}

// diffLines returns a rough "lines changed" size for ordering purposes
// (insertions + deletions from `--shortstat`); 0 on any parse failure so a
// candidate this can't size still sorts deterministically (first, among
// ties) rather than erroring the whole batch.
func diffLines(repoDir, trunk, branch string) int {
	out, err := runGit(repoDir, "diff", "--shortstat", trunk, branch)
	if err != nil {
		return 0
	}
	total := 0
	for _, field := range strings.Fields(out) {
		n, err := strconv.Atoi(field)
		if err == nil {
			total += n
		}
	}
	return total
}

func currentBranch(repoDir string) (string, error) {
	out, err := runGit(repoDir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", err
	}
	branch := strings.TrimSpace(out)
	if branch == "" || branch == "HEAD" {
		return "", errors.New("primary checkout is in a detached HEAD state")
	}
	return branch, nil
}

func isClean(repoDir string) (bool, error) {
	out, err := runGit(repoDir, "status", "--porcelain")
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) == "", nil
}

// mergeFFRelay runs the ff-only merge of branch into dir's current HEAD with
// stdout AND stderr merged, mirroring internal/workbench.mergeFF exactly
// (audit finding #3, 2026-10-15): this merge happens in the PROJECT'S
// PRIMARY CHECKOUT, where git redirects a HOOK's own output (the post-merge
// hook's informational echoes, including the post-commit installer it
// triggers -- `make install` / `./menubar/build.sh release install`, per
// CLAUDE.md's "git redirects a hook's OWN stdout to the invoking process's
// STDERR" causal note) to the INVOKING process's stderr, not stdout. A
// stdout-only capture (what the shared runGit helper above does, and what
// this call used before this fix) silently dropped every hook line --
// including a FAILED install -- while looking like it worked, because the
// merge's own porcelain text ("Updating.../Fast-forward") is on stdout.
// Relaying it into Integration.Notes is what makes "make install FAILED"
// visible in `op status`/`op report`, not just a missable OS notification.
func mergeFFRelay(dir, branch string) (string, error) {
	cmd := safegit.CommandWithHooks(nil, dir, "merge", "--ff-only", branch)
	out, err := cmd.CombinedOutput()
	trimmed := strings.TrimSpace(string(out))
	if err != nil {
		msg := trimmed
		if msg == "" {
			msg = err.Error()
		}
		return trimmed, fmt.Errorf("git merge --ff-only %s: %s", branch, msg)
	}
	return trimmed, nil
}

func runGit(dir string, args ...string) (string, error) {
	cmd := safegit.Command(nil, dir, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// cleanGitEnv strips the repo-pointing GIT_* vars (GIT_DIR, GIT_INDEX_FILE,
// ...) a git hook sets on its own invoking process -- the exact
// internal/worktree.cleanGitEnv precedent (see its own comment), reproduced
// here because the two packages have no shared base to factor it into
// without a bigger refactor than this package needs. Every git subprocess
// this package spawns (DefaultRunGate included, since a verify/suite command
// can itself shell out to `git`) goes through this.
func cleanGitEnv() []string {
	env := os.Environ()
	out := make([]string, 0, len(env))
	for _, e := range env {
		switch {
		case strings.HasPrefix(e, "GIT_DIR="),
			strings.HasPrefix(e, "GIT_INDEX_FILE="),
			strings.HasPrefix(e, "GIT_WORK_TREE="),
			strings.HasPrefix(e, "GIT_COMMON_DIR="),
			strings.HasPrefix(e, "GIT_OBJECT_DIRECTORY="):
			continue
		}
		out = append(out, e)
	}
	return out
}
