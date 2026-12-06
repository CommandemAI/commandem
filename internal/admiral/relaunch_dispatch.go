package admiral

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/squadron"
)

// claimRelaunchWork persists an assignment before staging its note. The caller
// must supply verified idle inventory. The transport must revalidate the live
// target and deduplicate staging by the supplied key.
func claimRelaunchWork(store *squadron.Store, boardID, launchID string, idle []rules.AdmIdleLane, now time.Time, stage func(string, squadron.Member, squadron.PlannedTask) error) error {
	if stage == nil || launchID == "" {
		return errors.New("relaunch dispatch requires a launch identity and transport")
	}
	for _, lane := range idle {
		if lane.Key == "" || lane.Agent == "" || lane.IdleSince.IsZero() || lane.Parked(now) {
			continue
		}
		target, task, err := pendingRelaunchClaim(store, boardID, launchID, lane, now)
		if err != nil {
			return err
		}
		if task == nil {
			continue
		}
		key := fmt.Sprintf("relaunch-%x", sha256.Sum256([]byte(fmt.Sprintf("%s/%s/%d", boardID, task.Ref, task.Attempts))))
		if err := stage(key, target, *task); err != nil {
			return fmt.Errorf("task %s attempt %d remains assigned to %s after staging failed: %w", task.Ref, task.Attempts, target.ID, err)
		}
		if err := store.Update(boardID, func(board *squadron.Squadron) error {
			member := board.Member(target.ID)
			if member == nil || !sameRelaunchDelivery(*member, launchID, *task) {
				return squadron.ErrSkipWrite
			}
			member.RelaunchDelivery.Staged = true
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func pendingRelaunchClaim(store *squadron.Store, boardID, launchID string, lane rules.AdmIdleLane, now time.Time) (squadron.Member, *squadron.PlannedTask, error) {
	var target squadron.Member
	var candidate *squadron.PlannedTask
	err := store.Update(boardID, func(board *squadron.Squadron) error {
		if board.Closed() || board.Project != lane.Project || board.Queue == nil || !board.Queue.Enabled || board.Queue.PausedAt != nil {
			return squadron.ErrSkipWrite
		}
		for _, member := range board.Members {
			if !member.Live() || member.InProcess || member.StopRequestedAt != nil || member.Status != squadron.StatusRunning ||
				member.ChatAddress != lane.Key || member.SessionID == "" || member.Agent != lane.Agent {
				continue
			}
			delivery := member.RelaunchDelivery
			for _, task := range board.PlannedTasks {
				if task.State == squadron.TaskClaimed && task.ClaimedBy == member.ID {
					if delivery != nil && !delivery.Staged && sameRelaunchDelivery(member, launchID, task) {
						target, candidate = member, &task
					}
					return squadron.ErrSkipWrite
				}
			}
			if delivery != nil && delivery.LaunchID == launchID {
				return squadron.ErrSkipWrite
			}
			out, err := board.ClaimNext(member.ID, now, squadron.ClaimConstraints{})
			if err != nil || out.Next == nil {
				return err
			}
			memberState := board.Member(member.ID)
			memberState.RelaunchDelivery = &squadron.RelaunchDelivery{
				LaunchID: launchID, TaskRef: out.Next.Ref, Attempt: out.Next.Attempts,
				ChatAddress: member.ChatAddress, SessionID: member.SessionID,
			}
			target, candidate = *memberState, out.Next
			return nil
		}
		return squadron.ErrSkipWrite
	})
	return target, candidate, err
}

func sameRelaunchDelivery(target squadron.Member, launchID string, task squadron.PlannedTask) bool {
	delivery := target.RelaunchDelivery
	return delivery != nil && delivery.LaunchID == launchID && delivery.TaskRef == task.Ref &&
		delivery.Attempt == task.Attempts && delivery.ChatAddress == target.ChatAddress && delivery.SessionID == target.SessionID
}
