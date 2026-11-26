package squadron

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/gitro"
	"github.com/CommandemAI/commandem/internal/safegit"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/verifier"
)

// GateHead is a clean commit on the expected run branch when its shell gate
// starts. It records completion-gate evidence, with no claim about the base.
type GateHead struct {
	branch, head, commonDir string
}

// CaptureGateHead reads a clean committed candidate without refreshing its
// index. Include ignored files because a shell gate can read them too.
func CaptureGateHead(ctx context.Context, dir, branch string) (GateHead, error) {
	read := func(args ...string) (string, error) {
		cmd := safegit.Command(ctx, dir, args...)
		gitro.Apply(cmd)
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	current, err := read("symbolic-ref", "-q", "HEAD")
	if err != nil || current != "refs/heads/"+branch {
		return GateHead{}, errors.New("the gate checkout is not on the recorded run branch")
	}
	head, err := read("rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return GateHead{}, fmt.Errorf("resolve gate HEAD: %w", err)
	}
	status, err := read("status", "--porcelain=v1", "--untracked-files=all", "--ignored=matching", "--ignore-submodules=none")
	if err != nil {
		return GateHead{}, fmt.Errorf("read gate checkout status: %w", err)
	}
	if status != "" {
		return GateHead{}, errors.New("the gate checkout has files outside its recorded commit")
	}
	commonDir, err := read("rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return GateHead{}, fmt.Errorf("resolve gate checkout repository: %w", err)
	}
	return GateHead{branch: branch, head: head, commonDir: commonDir}, nil
}

// GateRegression is the latest behavioral rejection of the gate that passed
// at LastPassHead, at a different committed head of the same member.
type GateRegression struct {
	Head     string    `json:"head"`
	DiffStat string    `json:"diff_stat"`
	At       time.Time `json:"at"`
}

// RecordGateHead persists a passing or behaviorally failing shell gate after
// confirming the checkout stayed pinned. A cancel, startup failure, or
// infrastructure exit is not a check failure.
func (st *Store) RecordGateHead(ctx context.Context, squadronID, memberID, runID, dir, repo, command string, before GateHead, gateErr error, at time.Time) error {
	passed := gateErr == nil
	if ctx.Err() != nil || (!passed && !behavioralGateFailure(gateErr)) {
		return nil
	}
	if before.head == "" || command == "" || runID == "" {
		return errors.New("the gate did not start with a bound commit, command, and run")
	}
	after, err := CaptureGateHead(ctx, dir, before.branch)
	if err != nil {
		return err
	}
	if before != after {
		return errors.New("the gate checkout moved during verification")
	}
	// The pass ref belongs to the controller in the shared repository. Use
	// the worktree's recorded parent for this write. The agent's sandbox
	// permits writes only to its own ref namespace.
	commonDir, err := safegit.Output(ctx, repo, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || strings.TrimSpace(commonDir) != after.commonDir {
		return errors.New("the recorded repository no longer matches the gate checkout")
	}

	revision := (verifier.Check{Command: command}).Revision()
	ref := "refs/commandem/pass/" + squadronID + "/" + memberID
	return st.Update(squadronID, func(s *Squadron) error {
		member := s.Member(memberID)
		if s.Closed() || member == nil || member.RunID != runID || !member.Live() {
			return errors.New("the recorded squadron member is no longer bound to the run")
		}
		if passed {
			if _, err := safegit.Output(ctx, repo, "update-ref", "--no-deref", ref, after.head); err != nil {
				return fmt.Errorf("write passing ref %s: %w", ref, err)
			}
			member.LastPassHead, member.LastPassGateRevision, member.GateRegression = after.head, revision, nil
			return nil
		}
		if member.LastPassHead == "" || member.LastPassGateRevision != revision || after.head == member.LastPassHead {
			return ErrSkipWrite
		}
		pass, err := safegit.Output(ctx, dir, "rev-parse", "--verify", ref+"^{commit}")
		if err != nil || strings.TrimSpace(pass) != member.LastPassHead {
			return errors.New("the last passing ref no longer matches the squadron member record")
		}
		if r := member.GateRegression; r != nil && r.Head == after.head {
			return ErrSkipWrite
		}
		diff, err := safegit.Output(ctx, dir, "diff", "--no-ext-diff", "--no-textconv", "--stat=80,50,12", member.LastPassHead, after.head, "--")
		if err != nil {
			return fmt.Errorf("read last-pass diffstat: %w", err)
		}
		member.GateRegression = &GateRegression{Head: after.head, DiffStat: secrets.Apply(strings.TrimSpace(diff)), At: at.UTC()}
		return nil
	})
}

func behavioralGateFailure(err error) bool {
	var status *exec.ExitError
	if !errors.As(err, &status) {
		return false
	}
	code := status.ExitCode()
	return code > 0 && code < 128 && verifier.InfraForExit(code) == ""
}
