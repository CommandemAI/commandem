package agents

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
)

// Dismissed retains a reviewed legacy plan without leaving it approvable.
const Dismissed Phase = "dismissed"

var (
	ErrPlanDiscardMissing  = errors.New("plan discard: no exact project state")
	ErrPlanDiscardPhase    = errors.New("plan discard: state is not planned")
	ErrPlanDiscardRevision = errors.New("plan discard: reviewed revision does not match")
	ErrPlanDiscardRunBound = errors.New("plan discard: state belongs to a runtime run")
	ErrPlanDiscardLock     = errors.New("plan discard: store lock unavailable")
	ErrPlanAlreadyApproved = fmt.Errorf("plan already approved: %w", ErrPlanDiscardPhase)
	ErrPlanWasDiscarded    = fmt.Errorf("plan was discarded: %w", ErrPlanDiscardPhase)
	ErrPlanClaimStale      = fmt.Errorf("stale reviewed plan revision: %w", ErrPlanDiscardRevision)
	ErrPlanClaimInvalidRun = errors.New("plan approval: invalid new execution record")
)

// PlanDiscardRevision is a data-only preview of the complete stored plan
// identity, not the incidental chat/update metadata. It does not resolve plan
// file references: callers must describe the stored body they actually reviewed.
func PlanDiscardRevision(st *State) (string, error) {
	if st == nil {
		return "", ErrPlanDiscardMissing
	}
	// Length framing binds every stored byte, including empty or unreadable
	// plan references, without UTF-8 repair or display truncation collisions.
	identity := []string{"commandem.legacy-plan-discard.v1", st.Project, st.Task, st.Plan,
		st.Agent, st.Model, st.Effort, st.CreatedAt.UTC().Format(time.RFC3339Nano), st.RunID}
	digest := sha256.New()
	for _, value := range identity {
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(len(value)))
		digest.Write(size[:])
		digest.Write([]byte(value))
	}
	return "sha256:" + hex.EncodeToString(digest.Sum(nil)), nil
}

// DiscardPlan dismisses only the exact reviewed legacy Planned revision. It
// uses the SAME permanent lock identity as Store.mutate, but fails closed:
// mutate's historical best-effort lock fallback is not suitable for this CAS.
// No nested mutate/Set call is made while holding this lock. No terminal-run
// cap or spend sidecar housekeeping is needed for this one-state transition.
func (s *Store) DiscardPlan(project, expectedRevision string) error {
	return s.discardPlan(project, expectedRevision, os.OpenFile)
}

// The per-call open seam keeps refusal controls deterministic without process-
// global test overrides or changing the public mutation contract.
func (s *Store) discardPlan(project, expectedRevision string,
	openLock func(string, int, os.FileMode) (*os.File, error)) error {
	if expectedRevision == "" {
		return ErrPlanDiscardRevision
	}
	return s.withStoredPlanLock(openLock, func() error {
		s.mu.Lock()
		defer s.mu.Unlock()
		current := s.data[project]
		if current == nil || current.Project != project {
			return ErrPlanDiscardMissing
		}
		if err := storedPlanPhase(current); err != nil {
			return err
		}
		revision, err := PlanDiscardRevision(current)
		if err != nil {
			return err
		}
		if revision != expectedRevision {
			return ErrPlanDiscardRevision
		}
		next := *current
		next.Phase = Dismissed
		next.UpdatedAt = time.Now().UTC()
		s.data[project] = &next
		return nil
	})
}

// ClaimStoredPlanForApproval records the decision and the new execution record
// in ONE strict-lock save, before a caller creates worktrees or runs providers.
// The supplied run describes this caller, not a detached or foreign process.
// The caller remains responsible for admission and later worktree/outcome facts.
func (s *Store) ClaimStoredPlanForApproval(project, expectedRevision string, run *AgentRun) (*State, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	pid := os.Getpid()
	started := ProcLstartCtx(ctx, pid)
	return s.claimStoredPlanForApproval(project, expectedRevision, run, os.OpenFile, pid, started)
}

func (s *Store) claimStoredPlanForApproval(project, expectedRevision string, run *AgentRun,
	openLock func(string, int, os.FileMode) (*os.File, error), callerPID int, callerStarted string) (*State, error) {
	if expectedRevision == "" {
		return nil, ErrPlanClaimStale
	}
	var claimed *State
	err := s.withStoredPlanLock(openLock, func() error {
		s.mu.Lock()
		defer s.mu.Unlock()
		current := s.data[project]
		if current == nil || current.Project != project {
			return ErrPlanDiscardMissing
		}
		if err := storedPlanPhase(current); err != nil {
			return err
		}
		revision, err := PlanDiscardRevision(current)
		if err != nil {
			return err
		}
		if revision != expectedRevision {
			return ErrPlanClaimStale
		}
		if run == nil || !planClaimRunID(run.RunID) || run.Project != project || s.runs[run.RunID] != nil ||
			run.Phase != Executing || run.PID != callerPID || callerPID != os.Getpid() || callerStarted == "" ||
			run.ProcStarted != callerStarted || run.EnqueuedAt.IsZero() || run.StartedAt.IsZero() || !run.EndedAt.IsZero() ||
			run.StartedAt.Before(run.EnqueuedAt) || run.Task != current.Task || run.Plan != current.Plan ||
			run.Agent != current.Agent || run.Model != current.Model || run.Effort != current.Effort {
			return ErrPlanClaimInvalidRun
		}
		if s.runs == nil {
			s.runs = make(map[string]*AgentRun)
		}
		next := *current
		next.Phase, next.RunID = Running, run.RunID
		next.UpdatedAt = time.Now().UTC()
		ownedRun := *run
		if run.PlanExecution != nil {
			execution := *run.PlanExecution
			ownedRun.PlanExecution = &execution
		}
		s.runs[run.RunID] = &ownedRun
		s.data[project] = &next
		copy := next
		copy.ChatWaitingOwners = cloneChatWaitingOwners(next.ChatWaitingOwners)
		claimed = &copy
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

func storedPlanPhase(current *State) error {
	if current.Phase == Dismissed {
		return ErrPlanWasDiscarded
	}
	if current.Phase == Running || current.Phase == Executing || current.Phase == Executed || current.Phase == Done {
		return ErrPlanAlreadyApproved
	}
	if current.Phase != Planned {
		return ErrPlanDiscardPhase
	}
	if current.RunID != "" {
		return ErrPlanDiscardRunBound
	}
	return nil
}

func planClaimRunID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for _, c := range id {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '.' || c == '_' {
			continue
		}
		return false
	}
	return true
}

// Shared kernel only: same permanent sentinel, no best-effort fallback,
// authoritative existing-file reload, one save, no caps/pruning or execution.
func (s *Store) withStoredPlanLock(openLock func(string, int, os.FileMode) (*os.File, error), change func() error) error {
	if s == nil || s.path == "" {
		return ErrPlanDiscardLock
	}
	lockPath := s.path + ".lck"
	before, err := os.Lstat(lockPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return ErrPlanDiscardLock
	}
	if err == nil && !before.Mode().IsRegular() {
		return ErrPlanDiscardLock
	}
	lock, err := openLock(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return ErrPlanDiscardLock
	}
	defer lock.Close()
	opened, err := lock.Stat()
	if err != nil || !opened.Mode().IsRegular() || (before != nil && !os.SameFile(before, opened)) {
		return ErrPlanDiscardLock
	}
	currentLock, err := os.Lstat(lockPath)
	if err != nil || !currentLock.Mode().IsRegular() || !os.SameFile(opened, currentLock) {
		return ErrPlanDiscardLock
	}
	if err := filelock.Lock(lock); err != nil {
		return ErrPlanDiscardLock
	}
	defer filelock.Unlock(lock)
	// Refuse a replaced/symlinked sentinel rather than lock the wrong inode.
	currentLock, err = os.Lstat(lockPath)
	if err != nil || !currentLock.Mode().IsRegular() || !os.SameFile(opened, currentLock) {
		return ErrPlanDiscardLock
	}
	beforeData, err := os.Lstat(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return ErrPlanDiscardMissing
	}
	if err != nil || !beforeData.Mode().IsRegular() {
		return ErrPlanDiscardLock
	}
	if err := s.reloadFromDisk(); err != nil {
		return err // Includes the existing newer-schema write ceiling.
	}
	afterData, err := os.Lstat(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return ErrPlanDiscardMissing
	}
	if err != nil || !afterData.Mode().IsRegular() || !os.SameFile(beforeData, afterData) {
		return ErrPlanDiscardLock
	}
	if err := change(); err != nil {
		return err
	}
	if err := s.save(); err != nil {
		// Persistence may have committed before reporting a durability error.
		// Restore memory from disk; never claim a rolled-back or successful CAS.
		return errors.Join(err, s.reloadFromDisk())
	}
	return nil
}
