package operationintegrate

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/worktree"
)

// laneVerdict evaluates only frozen definitions against two isolated checkouts.
// BaseFailed is behavioral RED, never a synonym for an execution failure.
func laneVerdict(ctx context.Context, cfg Config, repoDir, trunkHead string, c Candidate) (operation.LaneVerdict, string) {
	v := operation.LaneVerdict{LaneID: c.LaneID, Verify: c.Verify}
	branchHead := trunkHead
	if strings.TrimSpace(c.Branch) != "" {
		if _, err := runGit(repoDir, "check-ref-format", "--branch", c.Branch); err != nil {
			v.Reason = "branch_gate_infrastructure-error: invalid lane branch: " + err.Error()
			return v, ""
		}
		out, err := runGit(repoDir, "rev-parse", "--verify", "refs/heads/"+c.Branch+"^{commit}")
		if err != nil {
			v.Reason = "branch_gate_infrastructure-error: cannot pin lane branch: " + err.Error()
			return v, ""
		}
		branchHead = strings.TrimSpace(out)
		if tip := strings.TrimSpace(c.Tip); tip != "" && tip != branchHead {
			v.Reason = "branch_gate_infrastructure-error: lane branch " + c.Branch + " moved after its run returned (recorded " + tip + ", now " + branchHead + "); refusing to integrate a ref the run could have repointed"
			return v, ""
		}
	}
	if c.GateContract == nil && strings.TrimSpace(c.Verify) == "" {
		v.Reason = "vacuous_gate: no Mission contract or explicit verify command; repo health is not completion evidence"
		return v, branchHead
	}
	// Compare a lane with its actual ancestry, not with unrelated changes
	// committed to trunk after dispatch. Otherwise trunk regressions supply RED.
	baseHead, err := runGit(repoDir, "merge-base", trunkHead, branchHead)
	if err != nil {
		v.Reason = "baseline_gate_infrastructure-error: cannot resolve lane base: " + err.Error()
		return v, branchHead
	}
	baseHead = strings.TrimSpace(baseHead)
	diff, err := runGit(repoDir, "diff", "--name-only", baseHead, branchHead, "--")
	if err != nil {
		v.Reason = "branch_gate_infrastructure-error: cannot inspect committed lane diff: " + err.Error()
		return v, branchHead
	}
	changed := strings.TrimSpace(diff) != ""
	base, err := gateScratch(repoDir, trunkHead, baseHead, "base")
	if err != nil {
		v.Reason = "baseline_gate_infrastructure-error: " + err.Error()
		return v, branchHead
	}
	defer func() { _ = base.Discard() }()
	branch, err := gateScratch(repoDir, trunkHead, branchHead, "branch")
	if err != nil {
		v.Reason = "branch_gate_infrastructure-error: " + err.Error()
		return v, branchHead
	}
	defer func() { _ = branch.Discard() }()

	if c.GateContract != nil {
		baseline := gatecontract.Evaluate(ctx, *c.GateContract, base.Dir, c.LaneID+":base", false, cfg.GateRunner)
		completed := gatecontract.Evaluate(ctx, *c.GateContract, branch.Dir, c.LaneID+":branch", changed, cfg.GateRunner)
		v.BaseGate, v.BranchGate = &baseline, &completed
		v.BaseFailed = behavioralRed(*c.GateContract, baseline)
		v.BranchPassed = completed.Status == gatecontract.ResultPassed
		v.BaseOutput, v.BranchOutput = gateSummary(baseline), gateSummary(completed)
		switch {
		case c.ReviewOnly:
			v.Reason = "vacuous_gate: review-only repo-health fallback cannot establish Mission completion"
		case baseline.Status == gatecontract.ResultPassed || baseline.Status == gatecontract.ResultVacuous:
			v.Reason = "vacuous_gate: Mission checks already pass on unchanged lane base"
		case !v.BaseFailed:
			v.Reason = "baseline_gate_" + string(baseline.Status) + ": behavioral RED was not established"
		case !v.BranchPassed:
			v.Reason = "branch_gate_" + string(completed.Status) + ": Mission completion was not established"
		case !changed:
			v.Reason = "vacuous_gate: lane has no committed diff against its pinned base"
		default:
			v.Eligible = true
		}
	} else {
		// Explicit legacy shell commands keep their existing shell/environment
		// contract. Only the location and infrastructure-error classification
		// change: neither side is permitted to execute in the primary checkout.
		run := cfg.runGate()
		baseline := run(ctx, base.Dir, c.Verify)
		completed := run(ctx, branch.Dir, c.Verify)
		v.BaseFailed = !baseline.Passed && baseline.Err == ""
		v.BranchPassed = completed.Passed && completed.Err == ""
		v.BaseOutput, v.BranchOutput = baseline.Output, completed.Output
		switch {
		case c.ReviewOnly:
			v.Reason = "vacuous_gate: review-only repo-health fallback cannot establish Mission completion"
		case baseline.Err != "":
			v.Reason = "baseline_gate_infrastructure-error: " + baseline.Err
		case completed.Err != "":
			v.Reason = "branch_gate_infrastructure-error: " + completed.Err
		case !v.BaseFailed:
			v.Reason = "vacuous_gate: the verify command already passes on unchanged lane base"
		case !v.BranchPassed:
			v.Reason = "dishonest gate: the verify command still fails on the lane's own branch"
		case !changed:
			v.Reason = "vacuous_gate: lane has no committed diff against its pinned base"
		default:
			v.Eligible = true
		}
	}
	// A gate that commits in its own checkout changed what was evaluated.
	// Keep its typed result as evidence, but never merge on that evidence.
	if err := checkoutStillPinned(base.Dir, baseHead); err != nil {
		v.Eligible = false
		v.Reason = "baseline_gate_infrastructure-error: " + err.Error()
	}
	if err := checkoutStillPinned(branch.Dir, branchHead); err != nil {
		v.Eligible = false
		v.Reason = "branch_gate_infrastructure-error: " + err.Error()
	}
	v.BaseOutput = "baseline commit " + baseHead + "\n" + v.BaseOutput
	return v, branchHead
}

func gateScratch(repoDir, trunkHead, targetHead, label string) (*worktree.Worktree, error) {
	w, err := worktree.Create(repoDir, "op-gate-"+label, fmt.Sprint(time.Now().UnixNano()))
	if w != nil {
		w.ToolOwned()
	}
	if err != nil {
		return nil, err
	}
	if err := verifyScratchBase(w, trunkHead); err != nil {
		_ = w.Discard()
		return nil, err
	}
	// Detach at the exact evaluated commit; never check out, update, reset or
	// delete the candidate's own branch. Discard still owns only w.Branch.
	if _, err := runGit(w.Dir, "checkout", "--detach", targetHead); err != nil {
		_ = w.Discard()
		return nil, err
	}
	if err := checkoutStillPinned(w.Dir, targetHead); err != nil {
		_ = w.Discard()
		return nil, err
	}
	return w, nil
}

func verifyScratchBase(w *worktree.Worktree, trunkHead string) error {
	if w.Base() != trunkHead {
		return fmt.Errorf("trunk advanced before scratch creation; re-run integration")
	}
	// Create resolves HEAD and adds the checkout in separate git calls. Check
	// the actual checkout too, so an intervening move cannot bypass Base().
	return checkoutStillPinned(w.Dir, trunkHead)
}

func checkoutStillPinned(dir, head string) error {
	actual, err := runGit(dir, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if strings.TrimSpace(actual) != head {
		return fmt.Errorf("checkout HEAD moved from its pinned revision; re-run integration")
	}
	return nil
}

func refuseTrunkDrift(integ *operation.Integration, repoDir, trunk, trunkHead string) bool {
	ref, err := runGit(repoDir, "rev-parse", "refs/heads/"+trunk)
	if err == nil && strings.TrimSpace(ref) != trunkHead {
		err = fmt.Errorf("trunk %s advanced past the pinned base", trunk)
	}
	if err == nil {
		err = checkoutStillPinned(repoDir, trunkHead)
	}
	if err == nil {
		var branch string
		branch, err = currentBranch(repoDir)
		if err == nil && branch != trunk {
			err = fmt.Errorf("primary checkout switched from trunk %s", trunk)
		}
	}
	if err == nil {
		var clean bool
		clean, err = isClean(repoDir)
		if err == nil && !clean {
			err = fmt.Errorf("primary checkout acquired uncommitted changes")
		}
	}
	if err == nil {
		return false
	}
	integ.Status = "awaiting_review"
	integ.Notes = append(integ.Notes, "pinned trunk changed; refusing integration: "+err.Error()+" (re-run to restack)")
	return true
}

func gateSummary(result gatecontract.GateResult) string {
	parts := []string{fmt.Sprintf("contract %s revision %s: %s", result.ContractID, result.ContractRevision, result.Status)}
	for _, claim := range result.Claims {
		for _, check := range claim.Checks {
			if check.Detail != "" {
				parts = append(parts, claim.ClaimID+"/"+check.CheckID+": "+check.Detail)
			}
		}
	}
	return boundOutput(strings.Join(parts, "\n"))
}

// refuseStackDrift protects the suite boundary without forbidding ordinary
// untracked build outputs. The tested commit, checkout/ref binding and tracked
// source/index must stay unchanged; generated untracked files are removed with
// the owned scratch checkout. This guard is the stacked suite boundary, not a
// replacement for an authored gate's own mutation policy.
func refuseStackDrift(integ *operation.Integration, scratch *worktree.Worktree, stackHead string) bool {
	err := checkoutStillPinned(scratch.Dir, stackHead)
	if err == nil {
		var ref string
		ref, err = runGit(scratch.Repo, "rev-parse", "refs/heads/"+scratch.Branch)
		if err == nil && strings.TrimSpace(ref) != stackHead {
			err = fmt.Errorf("stack branch moved from the tested commit")
		}
	}
	if err == nil {
		var branch string
		branch, err = currentBranch(scratch.Dir)
		if err == nil && branch != scratch.Branch {
			err = fmt.Errorf("stack checkout switched from its pinned branch")
		}
	}
	if err == nil {
		var status string
		status, err = runGit(scratch.Dir, "status", "--porcelain", "--untracked-files=no")
		if err == nil && strings.TrimSpace(status) != "" {
			err = fmt.Errorf("stacked suite changed tracked source or index outside the pinned commit")
		}
	}
	if err == nil {
		return false
	}
	integ.Status = "awaiting_review"
	integ.Notes = append(integ.Notes, "stacked suite changed the pinned stack checkout; refusing to merge: "+err.Error()+" (re-run to restack and recheck)")
	return true
}

// stackLaneGate evaluates the same frozen Mission definition without trying
// to establish RED again: the merged stack must retain every branch's GREEN.
func stackLaneGate(ctx context.Context, cfg Config, dir string, c Candidate) GateRun {
	if c.GateContract != nil {
		started := time.Now()
		result := gatecontract.Evaluate(ctx, *c.GateContract, dir, c.LaneID+":stack", true, cfg.GateRunner)
		return GateRun{Passed: result.Status == gatecontract.ResultPassed, Output: gateSummary(result), DurationS: int(time.Since(started).Seconds())}
	}
	if strings.TrimSpace(c.Verify) == "" {
		return GateRun{Output: "no frozen lane gate"}
	}
	return cfg.runGate()(ctx, dir, c.Verify)
}

// A changed-file requirement can reject every unchanged baseline by design.
// Only an observed command, test, or artifact rejection establishes behavior.
func behavioralRed(contract gatecontract.GateContract, result gatecontract.GateResult) bool {
	if result.Status != gatecontract.ResultRejected {
		return false
	}
	kinds := map[string]gatecontract.CheckKind{}
	for _, claim := range contract.Claims {
		for _, check := range claim.Checks {
			kinds[claim.ID+"/"+check.ID] = check.Kind
		}
	}
	for _, claim := range result.Claims {
		for _, check := range claim.Checks {
			kind := kinds[claim.ClaimID+"/"+check.CheckID]
			if check.Status == gatecontract.ResultRejected && (kind == gatecontract.CheckCommand || kind == gatecontract.CheckTest || kind == gatecontract.CheckArtifact) {
				return true
			}
		}
	}
	return false
}
