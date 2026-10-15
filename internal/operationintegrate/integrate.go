// Package operationintegrate mechanizes the stacked-batch integration
// process from docs/design-operation-runner.md section 7, scoped to ONE
// project's slice of ONE operation stage (a stage can span several
// projects; merging several projects' results into one Stage.Integration
// record is cmd/commandem/op_integrate.go's job, the package's only real
// caller). This is the "integrator" of Mission 850 task t-b7732e5f.
//
// The owner's gate-honesty safety condition (docs/design-operation-runner.md,
// "Owner decisions, resolved" item 2) runs FIRST, per lane, before anything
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
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Scarcrux/commandem/internal/operation"
	"github.com/Scarcrux/commandem/internal/worktree"
)

// MaxGateOutputBytes bounds a captured gate/suite command's output in
// memory; operation.Bound truncates further to the record's own cap.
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
	if err != nil {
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
// Branch is the branch the dispatch step left in repoDir; Verify is the
// lane's own gate command, already resolved by the caller (operationintegrate
// does no registry I/O -- "" means the caller explicitly wants no per-lane
// gate check, treated as vacuously ineligible per the owner's safety
// condition, never silently skipped).
type Candidate struct {
	LaneID string
	Branch string
	Verify string
}

// Config bounds one IntegrateProject call.
type Config struct {
	AutoIntegrate bool
	// SuiteCommand is the project's full-suite command (its check_command).
	// Empty is honored, same as the rest of the project's check-command
	// convention: nothing to run, so the stack suite trivially "passes".
	SuiteCommand string
	RunGate      RunGateFunc // nil = DefaultRunGate
	Now          func() time.Time
}

func (c Config) runGate() RunGateFunc {
	if c.RunGate != nil {
		return c.RunGate
	}
	return DefaultRunGate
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

	ordered := orderCandidates(repoDir, trunk, candidates)
	for _, c := range ordered {
		integ.Order = append(integ.Order, c.LaneID)
	}

	gate := cfg.runGate()
	allEligible := true
	for _, c := range ordered {
		v := laneVerdict(ctx, gate, repoDir, trunk, c)
		integ.LaneVerdicts = append(integ.LaneVerdicts, v)
		if !v.Eligible {
			allEligible = false
		}
	}

	// Stack every candidate (honest or not -- the full-suite run is evidence
	// in its own right, never short-circuited by a bad per-lane gate) onto
	// one throwaway scratch worktree branched from trunk.
	scratch, err := worktree.Create(repoDir, "op-integrate", strconv.FormatInt(now.UnixNano(), 36))
	if err != nil {
		return nil, fmt.Errorf("operationintegrate: create scratch worktree: %w", err)
	}
	defer func() { _ = scratch.Discard() }()

	var landed, conflicted []string
	stackedAny := false
	for i, c := range ordered {
		if _, err := runGit(scratch.Dir, "merge", "--no-ff", "--no-edit", c.Branch); err != nil {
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
	if stackedAny {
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
			Scope: "full", Command: cfg.SuiteCommand, Passed: sr.Passed,
			DurationS: sr.DurationS, Output: sr.Output, At: now,
		})
	}

	suitePassed := stackedAny && suiteRun != nil && suiteRun.Passed
	eligibleToMerge := allEligible && len(conflicted) == 0 && suitePassed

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

	// Refuse a trunk that moved since the scratch worktree branched (someone
	// else landed in the meantime): never force, never rebase-on-merge here.
	live, err := runGit(repoDir, "rev-parse", trunk)
	if err != nil {
		return nil, fmt.Errorf("operationintegrate: re-resolve trunk: %w", err)
	}
	if strings.TrimSpace(live) != trunkHead {
		integ.Status = "awaiting_review"
		integ.Notes = append(integ.Notes, fmt.Sprintf("trunk %s advanced past this batch's base since stacking started; refusing a non-fast-forward merge (re-run to restack)", trunk))
		return &Result{Integration: integ, Conflicted: conflicted}, nil
	}
	mergeOut, err := mergeFFRelay(repoDir, scratch.Branch)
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

// laneVerdict runs c's own verify command against trunk's unmodified HEAD
// (must FAIL) and against c.Branch in an isolated resumed worktree (must
// PASS), recording full evidence either way.
func laneVerdict(ctx context.Context, gate RunGateFunc, repoDir, trunk string, c Candidate) operation.LaneVerdict {
	v := operation.LaneVerdict{LaneID: c.LaneID, Verify: c.Verify}
	if strings.TrimSpace(c.Verify) == "" {
		v.Reason = "no verify command resolved for this lane; treated as vacuous (never auto-merged without evidence)"
		return v
	}
	base := gate(ctx, repoDir, c.Verify)
	v.BaseFailed = !base.Passed
	v.BaseOutput = base.Output

	branchResult, berr := runGateOnBranch(ctx, gate, repoDir, c.Branch, c.Verify)
	if berr != nil {
		v.Reason = fmt.Sprintf("could not check out %s to evaluate its gate: %v", c.Branch, berr)
		return v
	}
	v.BranchPassed = branchResult.Passed
	v.BranchOutput = branchResult.Output

	switch {
	case !v.BaseFailed:
		v.Reason = "vacuous gate: the verify command already passes on the unchanged trunk"
	case !v.BranchPassed:
		v.Reason = "dishonest gate: the verify command still fails on the lane's own branch"
	default:
		v.Eligible = true
	}
	return v
}

func runGateOnBranch(ctx context.Context, gate RunGateFunc, repoDir, branch, command string) (GateRun, error) {
	w, err := worktree.Resume(repoDir, branch)
	if err != nil {
		return GateRun{}, err
	}
	defer func() { _ = w.Remove() }() // keep the branch; only the scratch checkout is throwaway
	return gate(ctx, w.Dir, command), nil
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
	cmd := exec.Command("git", "-C", dir, "merge", "--ff-only", branch)
	cmd.Env = cleanGitEnv()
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
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = cleanGitEnv()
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
