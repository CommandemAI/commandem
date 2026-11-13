package operationintegrate

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/verifier"
	"github.com/CommandemAI/commandem/internal/worktree"
)

// Per-arm bounds for a lane's gate. The legacy shell gate had no timeout of
// its own (only the caller's context); the verifier always bounds an arm, so
// these are deliberately generous. A gate slower than this reads could_not_run.
const (
	laneArmTimeout = 15 * time.Minute
	laneWall       = 40 * time.Minute
)

// laneVerdict grades one lane with the one verifier (internal/verifier). The
// rule lives there: a lane is eligible only for outcome verified or
// passed_unapproved (no check acceptance exists yet, so today every honest
// lane reads passed_unapproved and an operation keeps merging on it, owner
// decision 2026-11-12). BaseFailed is behavioral RED, never a synonym for an
// execution failure: a missing tool, a timeout or shell exit 126/127 is
// could_not_run.
func laneVerdict(ctx context.Context, cfg Config, repoDir, trunk, trunkHead string, c Candidate) (operation.LaneVerdict, string) {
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

	check := verifier.Check{Command: c.Verify, Binding: verifier.BindingAdHoc}
	if c.GateContract != nil {
		check = verifier.Check{Contract: c.GateContract, Binding: verifier.BindingMissionRef}
	}
	rec := verifier.Verify(ctx, verifier.Request{
		Origin: "operation", RunID: c.LaneID,
		Subject: verifier.Subject{RepoDir: repoDir, BaseCommit: baseHead, WorkCommit: branchHead, TrunkRef: "refs/heads/" + trunk},
		Check:   check,
		Bounds:  verifier.Bounds{ArmTimeout: laneArmTimeout, Wall: laneWall},
	}, verifier.Deps{GateRunner: cfg.GateRunner, Shell: cfg.verifierShell()})

	var base, work verifier.ArmRecord
	for _, a := range rec.Arms {
		switch a.Label {
		case "base":
			base = a
		case "work":
			work = a
		}
	}
	v.BaseGate, v.BranchGate = base.Gate, work.Gate
	// RED means a command or test check was observed rejected and nothing
	// else (a tampered or infrastructure result is not red).
	v.BaseFailed = base.BehavioralReject && base.Observed == string(gatecontract.ResultRejected)
	v.BranchPassed = work.Observed == string(gatecontract.ResultPassed)
	v.BaseOutput, v.BranchOutput = armSummary(base), armSummary(work)
	v.Eligible = (rec.Outcome == verifier.Verified || rec.Outcome == verifier.PassedUnapproved) && !c.ReviewOnly
	v.Reason = laneReason(rec, base, c.ReviewOnly)
	v.BaseOutput = "baseline commit " + baseHead + "\n" + v.BaseOutput
	return v, branchHead
}

// armSummary is the bounded evidence text for one arm.
func armSummary(a verifier.ArmRecord) string {
	if a.Gate != nil {
		return gateSummary(*a.Gate)
	}
	return boundOutput(a.Excerpt)
}

// laneReason keeps the legacy reason prefixes (operators and tests grep them)
// and appends the verifier outcome word. An eligible lane also carries its
// outcome, so a surface can never mistake it for verified.
func laneReason(rec verifier.Record, base verifier.ArmRecord, reviewOnly bool) string {
	tag := " (verifier outcome: " + string(rec.Outcome) + ")"
	if reviewOnly {
		return "vacuous_gate: review-only repo-health fallback cannot establish Mission completion" + tag
	}
	arm := "branch"
	if base.Infra != "" || base.Observed == string(gatecontract.ResultTampered) {
		arm = "baseline"
	}
	switch rec.Outcome {
	case verifier.CouldNotRun:
		return arm + "_gate_infrastructure-error: " + rec.Reason + tag
	case verifier.Tampered:
		return arm + "_gate_tampered: " + rec.Reason + tag
	case verifier.NoCheck, verifier.NotDiscriminating:
		return "vacuous_gate: " + rec.Reason + tag
	case verifier.Failed:
		return "branch_gate_rejected: " + rec.Reason + tag
	case verifier.NeedsPerson:
		return "branch_gate_inconclusive: " + rec.Reason + tag
	}
	return string(rec.Outcome) + ": " + rec.Reason + tag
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
